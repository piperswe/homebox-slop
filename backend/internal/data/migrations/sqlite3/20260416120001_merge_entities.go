package sqlite3

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	"github.com/pressly/goose/v3"
)

//nolint:gochecknoinits
func init() {
	goose.AddMigrationNoTxContext(Up20260402120001, Down20260402120001)
}

// Goose records a no-transaction migration's version after the callback returns.
// A durable completion marker bridges that gap; a later migration removes it.
const mergeCompletionTable = "_homebox_20260416120001_completed"

func Up20260402120001(ctx context.Context, db *sql.DB) (retErr error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("pin merge connection: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, conn.Close()) }()

	var originalFK int
	if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&originalFK); err != nil {
		return fmt.Errorf("read FK state: %w", err)
	}
	// PRAGMA foreign_keys is connection-local and cannot change in a transaction.
	// Even cancellation must not return a connection with disabled constraints.
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := mergeSetFK(cleanupCtx, conn, originalFK); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("restore FK state: %w", err))
			// Mark the underlying connection unusable rather than leaking it to the pool.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	if err := mergeSetFK(ctx, conn, 0); err != nil {
		return fmt.Errorf("disable FK: %w", err)
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin entity merge: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var marker, partial int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, mergeCompletionTable).Scan(&marker); err != nil {
		return err
	}
	if marker != 0 {
		// Only this hardened callback creates the marker, in the same tx as the
		// successful merge. Never infer completion from a partially migrated schema.
		var complete, oldTables, newTables int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+mergeCompletionTable+` WHERE version=20260416120001`).Scan(&complete); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('items','locations','item_fields','tag_items','item_templates')`).Scan(&oldTables); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('entities','entity_types','entity_fields','tag_entities','entity_templates','template_fields','maintenance_entries','attachments')`).Scan(&newTables); err != nil {
			return err
		}
		if complete != 1 || oldTables != 0 || newTables != 8 {
			return fmt.Errorf("inconsistent entity merge completion marker; restore the pre-upgrade backup")
		}
		if err := mergeCheckForeignKeys(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('entities','entity_types','entity_fields','tag_entities','entity_templates')`).Scan(&partial); err != nil {
		return err
	}
	if partial != 0 {
		return fmt.Errorf("existing partial entity merge; restore the pre-upgrade backup")
	}
	var collision bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM items JOIN locations ON items.id=locations.id)`).Scan(&collision); err != nil {
		return fmt.Errorf("check entity ID collision: %w", err)
	}
	if collision {
		return fmt.Errorf("cannot merge items and locations with overlapping IDs; restore or repair the legacy database before retrying")
	}

	if err := mergeCheckForeignKeys(ctx, tx); err != nil {
		return err
	}
	if err := mergeCreateEntityTypes(ctx, tx); err != nil {
		return err
	}
	if err := mergeCreateEntitiesTable(ctx, tx); err != nil {
		return err
	}
	if err := mergeMigrateData(ctx, tx); err != nil {
		return err
	}
	if err := mergeRecreateDependentTables(ctx, tx); err != nil {
		return err
	}
	if err := mergeRecreateIndexes(ctx, tx); err != nil {
		return err
	}
	if err := mergeCheckForeignKeys(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE `+mergeCompletionTable+` (version INTEGER PRIMARY KEY CHECK(version=20260416120001)); INSERT INTO `+mergeCompletionTable+` VALUES (20260416120001)`); err != nil {
		return fmt.Errorf("record entity merge completion: %w", err)
	}
	return tx.Commit()
}

func mergeSetFK(ctx context.Context, conn *sql.Conn, value int) error {
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA foreign_keys=%d", value)); err != nil {
		return err
	}
	var got int
	if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&got); err != nil {
		return err
	}
	if got != value {
		return fmt.Errorf("foreign_keys=%d, wanted %d", got, value)
	}
	return nil
}

func mergeCheckForeignKeys(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("check merged foreign keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		var table, parent string
		var rowid sql.NullInt64
		var fk int
		if err := rows.Scan(&table, &rowid, &parent, &fk); err != nil {
			return err
		}
		return fmt.Errorf("merged foreign key violation in table %s referencing %s (constraint %d)", table, parent, fk)
	}
	return rows.Err()
}

func Down20260402120001(_ context.Context, _ *sql.DB) error {
	return nil
}

func mergeCreateEntityTypes(ctx context.Context, db *sql.Tx) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS entity_types (
			id               uuid     not null primary key,
			created_at       datetime not null,
			updated_at       datetime not null,
			name             text     not null,
			description      text,
			is_location      bool     default false not null,
			icon             text,
			group_entity_types uuid   not null
				constraint entity_types_groups_entity_types
					references groups
					on delete cascade
		);
	`); err != nil {
		return fmt.Errorf("create entity_types: %w", err)
	}

	uuidExpr := "lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)),2) || '-' || substr('89ab', abs(random()) % 4 + 1, 1) || substr(hex(randomblob(2)),2) || '-' || hex(randomblob(6)))"

	seedSQL := `INSERT INTO entity_types (id, created_at, updated_at, name, description, is_location, group_entity_types)
		SELECT ` + uuidExpr + `, datetime('now'), datetime('now'), $1, '', $2, g.id FROM groups g;`

	if _, err := db.ExecContext(ctx, seedSQL, "global.location", true); err != nil {
		return fmt.Errorf("seed Location type: %w", err)
	}
	if _, err := db.ExecContext(ctx, seedSQL, "global.item", false); err != nil {
		return fmt.Errorf("seed Item type: %w", err)
	}

	return nil
}

func mergeCreateEntitiesTable(ctx context.Context, db *sql.Tx) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TEMP TABLE _location_mapping AS
		SELECT id, location_items FROM items WHERE location_items IS NOT NULL AND item_children IS NULL;
	`); err != nil {
		return fmt.Errorf("save location mapping: %w", err)
	}

	if _, err := db.ExecContext(ctx, `
		CREATE TABLE entities (
			id                          uuid                  not null primary key,
			created_at                  datetime              not null,
			updated_at                  datetime              not null,
			name                        text                  not null,
			description                 text,
			import_ref                  text,
			notes                       text,
			quantity                    real    default 1     not null,
			insured                     bool    default false not null,
			archived                    bool    default false not null,
			asset_id                    bigint  default 0     not null,
			sync_child_entity_locations bool    default false not null,
			serial_number               text,
			model_number                text,
			manufacturer                text,
			lifetime_warranty           bool    default false not null,
			warranty_expires            datetime,
			warranty_details            text,
			purchase_time               datetime,
			purchase_from               text,
			purchase_price              real    default 0     not null,
			sold_time                   datetime,
			sold_to                     text,
			sold_price                  real    default 0     not null,
			sold_notes                  text,
			group_entities              uuid                  not null
				constraint entities_groups_entities
					references groups
					on delete cascade,
			entity_type_entities        uuid                  not null
				constraint entities_entity_types_entities
					references entity_types
					on delete restrict,
			entity_children             uuid
				constraint entities_entities_children
					references entities
					on delete set null
		);
	`); err != nil {
		return fmt.Errorf("create entities table: %w", err)
	}

	return nil
}

func mergeMigrateData(ctx context.Context, db *sql.Tx) error {
	// Insert items
	if _, err := db.ExecContext(ctx, `
		INSERT INTO entities (
			id, created_at, updated_at, name, description,
			import_ref, notes, quantity, insured, archived, asset_id,
			sync_child_entity_locations,
			serial_number, model_number, manufacturer,
			lifetime_warranty, warranty_expires, warranty_details,
			purchase_time, purchase_from, purchase_price,
			sold_time, sold_to, sold_price, sold_notes,
			group_entities, entity_type_entities, entity_children
		)
		SELECT
			i.id, i.created_at, i.updated_at, i.name, i.description,
			i.import_ref, i.notes, i.quantity, i.insured, i.archived, i.asset_id,
			i.sync_child_items_locations,
			i.serial_number, i.model_number, i.manufacturer,
			i.lifetime_warranty, i.warranty_expires, i.warranty_details,
			i.purchase_time, i.purchase_from, i.purchase_price,
			i.sold_time, i.sold_to, i.sold_price, i.sold_notes,
			i.group_items, et.id, i.item_children
		FROM items i
		JOIN entity_types et ON et.group_entity_types = i.group_items AND et.name = 'global.item';
	`); err != nil {
		return fmt.Errorf("insert items as entities: %w", err)
	}

	// Insert locations
	if _, err := db.ExecContext(ctx, `
		INSERT INTO entities (
			id, created_at, updated_at, name, description,
			quantity, insured, archived, asset_id, purchase_price, sold_price,
			sync_child_entity_locations, lifetime_warranty,
			group_entities, entity_type_entities, entity_children
		)
		SELECT
			l.id, l.created_at, l.updated_at, l.name, l.description,
			1, 0, 0, 0, 0, 0, 0, 0,
			l.group_locations, et.id, l.location_children
		FROM locations l
		JOIN entity_types et ON et.group_entity_types = l.group_locations AND et.name = 'global.location';
	`); err != nil {
		return fmt.Errorf("insert locations as entities: %w", err)
	}

	// Reparent items under their former location
	if _, err := db.ExecContext(ctx, `
		UPDATE entities SET entity_children = (
			SELECT location_items FROM _location_mapping WHERE _location_mapping.id = entities.id
		)
		WHERE EXISTS (SELECT 1 FROM _location_mapping WHERE _location_mapping.id = entities.id);
	`); err != nil {
		return fmt.Errorf("reparent items: %w", err)
	}

	// The historical target schema has no independent location column yet.
	// Keep explicit child-location evidence durably in this same transaction;
	// migration 30 consumes it after the location override column exists.
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE _homebox_legacy_location_evidence (
			entity_id uuid PRIMARY KEY NOT NULL,
			parent_id uuid NOT NULL,
			location_id uuid NOT NULL,
			group_id uuid NOT NULL,
			created_at datetime NOT NULL,
			updated_at datetime NOT NULL
		);
		INSERT INTO _homebox_legacy_location_evidence (entity_id,parent_id,location_id,group_id,created_at,updated_at)
		SELECT i.id,i.item_children,i.location_items,i.group_items,i.created_at,i.updated_at
		FROM items i
		JOIN items p ON p.id=i.item_children AND p.group_items=i.group_items
		JOIN locations l ON l.id=i.location_items AND l.group_locations=i.group_items
		WHERE i.id<>p.id;
	`); err != nil {
		return fmt.Errorf("preserve legacy child locations: %w", err)
	}

	// Drop old tables
	for _, table := range []string{"_location_mapping", "items", "locations"} {
		if _, err := db.ExecContext(ctx, fmt.Sprintf(`DROP TABLE %s;`, table)); err != nil {
			return fmt.Errorf("drop %s: %w", table, err)
		}
	}

	return nil
}

func mergeRecreateDependentTables(ctx context.Context, db *sql.Tx) error {
	type tableRecreate struct {
		name    string
		create  string
		insert  string
		oldName string
	}

	recreates := []tableRecreate{
		{
			name: "entity_fields",
			create: `CREATE TABLE entity_fields (
				id            uuid               not null primary key,
				created_at    datetime           not null,
				updated_at    datetime           not null,
				name          text               not null,
				description   text,
				type          text               not null,
				text_value    text,
				number_value  integer,
				boolean_value bool default false not null,
				time_value    datetime           not null,
				entity_fields uuid
					constraint entity_fields_entities_fields references entities on delete cascade
			);`,
			insert:  `INSERT INTO entity_fields SELECT id, created_at, updated_at, name, description, type, text_value, number_value, boolean_value, time_value, item_fields FROM item_fields;`,
			oldName: "item_fields",
		},
		{
			name: "tag_entities",
			create: `CREATE TABLE tag_entities (
				tag_id    uuid not null constraint tag_entities_tag_id references tags on delete cascade,
				entity_id uuid not null constraint tag_entities_entity_id references entities on delete cascade,
				primary key (tag_id, entity_id)
			);`,
			insert:  `INSERT INTO tag_entities (tag_id, entity_id) SELECT tag_id, item_id FROM tag_items;`,
			oldName: "tag_items",
		},
		{
			name: "entity_templates",
			create: `CREATE TABLE entity_templates (
				id                        uuid                  not null primary key,
				created_at                datetime              not null,
				updated_at                datetime              not null,
				name                      text                  not null,
				description               text,
				notes                     text,
				default_quantity          real    default 1     not null,
				default_insured           bool    default false not null,
				default_name              text,
				default_description       text,
				default_manufacturer      text,
				default_model_number      text,
				default_lifetime_warranty bool    default false not null,
				default_warranty_details  text,
				include_warranty_fields   bool    default false not null,
				include_purchase_fields   bool    default false not null,
				include_sold_fields       bool    default false not null,
				default_tag_ids           json,
				entity_template_location  uuid constraint entity_templates_entities_location references entities on delete set null,
				group_entity_templates    uuid not null constraint entity_templates_groups_entity_templates references groups on delete cascade
			);`,
			insert: `INSERT INTO entity_templates (id, created_at, updated_at, name, description, notes,
				default_quantity, default_insured, default_name, default_description,
				default_manufacturer, default_model_number, default_lifetime_warranty, default_warranty_details,
				include_warranty_fields, include_purchase_fields, include_sold_fields,
				default_tag_ids, entity_template_location, group_entity_templates)
				SELECT id, created_at, updated_at, name, description, notes,
				default_quantity, default_insured, default_name, default_description,
				default_manufacturer, default_model_number, default_lifetime_warranty, default_warranty_details,
				include_warranty_fields, include_purchase_fields, include_sold_fields,
				default_tag_ids, item_template_location, group_item_templates FROM item_templates;`,
			oldName: "item_templates",
		},
	}

	for _, r := range recreates {
		if _, err := db.ExecContext(ctx, r.create); err != nil {
			return fmt.Errorf("create %s: %w", r.name, err)
		}
		if _, err := db.ExecContext(ctx, r.insert); err != nil {
			return fmt.Errorf("copy to %s: %w", r.name, err)
		}
		if _, err := db.ExecContext(ctx, fmt.Sprintf(`DROP TABLE %s;`, r.oldName)); err != nil {
			return fmt.Errorf("drop %s: %w", r.oldName, err)
		}
	}

	// Tables that need rename pattern (create _new, copy, drop old, rename)
	type renameRecreate struct {
		name   string
		create string
		insert string
	}

	renames := []renameRecreate{
		{
			name: "template_fields",
			create: `CREATE TABLE template_fields_new (
				id                     uuid               not null primary key,
				created_at             datetime           not null,
				updated_at             datetime           not null,
				name                   text               not null,
				description            text,
				type                   text               not null,
				text_value             text,
				number_value           integer,
				boolean_value          bool default false,
				time_value             datetime,
				entity_template_fields uuid constraint template_fields_entity_templates_fields references entity_templates on delete cascade
			);`,
			insert: `INSERT INTO template_fields_new SELECT id, created_at, updated_at, name, description, type, text_value, number_value, boolean_value, time_value, item_template_fields FROM template_fields;`,
		},
		{
			name: "maintenance_entries",
			create: `CREATE TABLE maintenance_entries_new (
				id             uuid           not null primary key,
				created_at     datetime       not null,
				updated_at     datetime       not null,
				date           datetime,
				scheduled_date datetime,
				name           text           not null,
				description    text,
				cost           real default 0 not null,
				entity_id      uuid           not null constraint maintenance_entries_entities_maintenance_entries references entities on delete cascade
			);`,
			insert: `INSERT INTO maintenance_entries_new SELECT id, created_at, updated_at, date, scheduled_date, name, description, cost, item_id FROM maintenance_entries;`,
		},
		{
			name: "attachments",
			create: `CREATE TABLE attachments_new (
				id                   uuid                                       not null primary key,
				created_at           datetime                                   not null,
				updated_at           datetime                                   not null,
				type                 text    default 'attachment'               not null,
				"primary"            bool    default false                      not null,
				path                 text                                       not null,
				title                text                                       not null,
				mime_type            text    default 'application/octet-stream' not null,
				entity_attachments   uuid constraint attachments_entities_attachments references entities on delete cascade,
				attachment_thumbnail uuid constraint attachments_attachments_thumbnail references attachments_new on delete set null
			);`,
			insert: `INSERT INTO attachments_new SELECT id, created_at, updated_at, type, "primary", path, title, mime_type, item_attachments, attachment_thumbnail FROM attachments;`,
		},
	}

	for _, r := range renames {
		if _, err := db.ExecContext(ctx, r.create); err != nil {
			return fmt.Errorf("create %s_new: %w", r.name, err)
		}
		if _, err := db.ExecContext(ctx, r.insert); err != nil {
			return fmt.Errorf("copy to %s_new: %w", r.name, err)
		}
		if _, err := db.ExecContext(ctx, fmt.Sprintf(`DROP TABLE %s;`, r.name)); err != nil {
			return fmt.Errorf("drop %s: %w", r.name, err)
		}
		if _, err := db.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s_new RENAME TO %s;`, r.name, r.name)); err != nil {
			return fmt.Errorf("rename %s: %w", r.name, err)
		}
	}

	return nil
}

func mergeRecreateIndexes(ctx context.Context, db *sql.Tx) error {
	indexes := []string{
		`CREATE INDEX IF NOT EXISTS entity_name ON entities(name);`,
		`CREATE INDEX IF NOT EXISTS entity_manufacturer ON entities(manufacturer);`,
		`CREATE INDEX IF NOT EXISTS entity_model_number ON entities(model_number);`,
		`CREATE INDEX IF NOT EXISTS entity_serial_number ON entities(serial_number);`,
		`CREATE INDEX IF NOT EXISTS entity_archived ON entities(archived);`,
		`CREATE INDEX IF NOT EXISTS entity_asset_id ON entities(asset_id);`,
		`CREATE INDEX IF NOT EXISTS idx_attachments_entity_id ON attachments(entity_attachments);`,
		`CREATE INDEX IF NOT EXISTS idx_attachments_path ON attachments(path);`,
		`CREATE INDEX IF NOT EXISTS idx_attachments_type ON attachments(type);`,
		`CREATE INDEX IF NOT EXISTS idx_attachments_thumbnail ON attachments(attachment_thumbnail);`,
	}
	for i, idx := range indexes {
		if _, err := db.ExecContext(ctx, idx); err != nil {
			return fmt.Errorf("create index %d: %w", i, err)
		}
	}
	return nil
}
