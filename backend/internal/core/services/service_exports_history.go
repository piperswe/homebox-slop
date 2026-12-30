package services

import "github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"

// itemHistoryArchiveVersion is the first archive version that carries item
// history, and the entities' ai_description and product_barcode columns.
const itemHistoryArchiveVersion = 25

const itemHistoryTable = itemhistory.Table

// item_histories comes after entities, entity_fields, tags and attachments,
// because a row points at one of them through ref_id. actor_user_id is
// omitted as garage_corrections.actor_id is: archives carry no user IDs, and
// actor_label keeps the name. run_id and attempt_id are omitted because runs
// are not in the archive.
var itemHistoryArchiveTables = []tableSpec{{
	name:         itemHistoryTable,
	firstVersion: itemHistoryArchiveVersion,
	scope:        "group_id = ?",
	pkCol:        "id",
	groupCols:    []string{itemhistory.FieldGroupID},
	fkCols:       map[string]string{itemhistory.FieldEntityID: entitiesTable},
	omitColumns:  []string{itemhistory.FieldActorUserID, itemhistory.FieldRunID, itemhistory.FieldAttemptID},
}}

// itemHistoryRefTable names the archive table a history row's ref_id points
// into, by the row's kind. A kind with no entry has no reference to keep.
func itemHistoryRefTable(kind string) string {
	switch kind {
	case "custom_field":
		return "entity_fields"
	case "tag_added", "tag_removed":
		return "tags"
	case "attachment_added", "attachment_removed":
		return attachmentsTable
	case "moved", "merged":
		return entitiesTable
	default:
		return ""
	}
}

// remapItemHistoryRef points ref_id at the restored copy of the row it named.
// ref_id is not a foreign key, and the row it named may be gone (a removed
// tag, a deleted custom field), so a reference with no restored row becomes
// NULL. It never keeps an ID from the archive.
func remapItemHistoryRef(table string, row map[string]any, ids archiveRowIDs) {
	const col = itemhistory.FieldRefID
	raw, ok := row[col]
	if table != itemHistoryTable || !ok {
		return
	}
	row[col] = nil
	if raw == nil {
		return
	}
	kind, _ := row[itemhistory.FieldKind].(string)
	target := itemHistoryRefTable(kind)
	if target == "" {
		return
	}
	old, err := normalizeImportUUID(raw)
	if err != nil {
		return
	}
	if restored, found := ids[target][old]; found {
		row[col] = restored
	}
}
