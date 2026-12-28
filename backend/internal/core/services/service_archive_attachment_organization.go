package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

var attachmentOrganizationColumns = []string{"custom_category_id", "filename", "legacy_filename", "title_is_default", "sha256", "size",
	"revision", "description", "document_date", "date_kind", "version", "metadata_version", "metadata"}

func validArchiveAttachmentRevision(value any) bool {
	revision, err := strconv.ParseInt(fmt.Sprint(value), 10, 64)
	return err == nil && revision >= 1
}

//nolint:gocyclo // Validate the archive schema and its related records before any blob staging.
func validateAttachmentOrganizationArchive(spool string, manifest Manifest, rows []map[string]any) error {
	categories := make(map[string]bool)
	categoryNames := make(map[string]bool)
	byID := make(map[string]map[string]any, len(rows))
	current := manifest.SchemaVersion >= attachmentOrganizationArchiveVersion
	if current {
		err := forEachRestoreRow(spool, "attachment_categories", nil, func(row map[string]any) error {
			id, err := normalizeImportUUID(row["id"])
			if err != nil || categories[id] || row["group_id"] != manifest.GroupID.String() || !validArchiveAttachmentRevision(row["revision"]) {
				return fmt.Errorf("invalid attachment category scope or ID")
			}
			name, nameOK := row["name"].(string)
			catalogGroup, groupOK := row["catalog_group"].(string)
			key, err := attachmentcatalog.NameKey(name, catalogGroup)
			if !nameOK || !groupOK || err != nil || key != row["name_key"] || categoryNames[key] {
				return fmt.Errorf("invalid or duplicate attachment category name")
			}
			categories[id], categoryNames[key] = true, true
			return nil
		})
		if err != nil {
			return err
		}
	}
	for _, row := range rows {
		id, _ := normalizeImportUUID(row["id"])
		byID[id] = row
		typ, _ := row["type"].(string)
		mime, _ := row["mime_type"].(string)
		if !current {
			for _, field := range attachmentOrganizationColumns {
				if _, exists := row[field]; exists {
					return fmt.Errorf("attachment field %s requires archive version %d", field, attachmentOrganizationArchiveVersion)
				}
			}
			switch typ {
			case "photo", "manual", "warranty", "attachment", "receipt", string(attachment.TypeThumbnail), "technical_reference", "service_manual",
				"safety_regulatory", "provenance", "configuration", "service_history", "video":
			default:
				return fmt.Errorf("attachment category %q requires a newer archive version", typ)
			}
			if typ != string(attachment.TypeThumbnail) && !repo.IsExternalAttachment(mime) {
				if title, ok := row["title"].(string); ok {
					if name, err := attachmentcatalog.Filename(title); err == nil {
						row["legacy_filename"] = name
					}
				}
			}
			continue
		}
		if !validArchiveAttachmentRevision(row["revision"]) {
			return fmt.Errorf("invalid archive attachment revision")
		}
		if _, ok := attachmentcatalog.Get(typ); !ok && typ != string(attachment.TypeThumbnail) {
			return fmt.Errorf("invalid attachment category %q", typ)
		}
		if custom := row["custom_category_id"]; custom != nil {
			customID, err := normalizeImportUUID(custom)
			if err != nil || typ != "attachment" || !categories[customID] {
				return fmt.Errorf("invalid attachment custom category relationship")
			}
		}
		for _, key := range []string{"filename", "legacy_filename"} {
			if value := row[key]; value != nil {
				if repo.IsExternalAttachment(mime) {
					return fmt.Errorf("external attachment cannot have a filename")
				}
				raw, ok := value.(string)
				name, err := attachmentcatalog.Filename(raw)
				if key == "legacy_filename" && ok {
					if err != nil {
						delete(row, key)
					} else {
						row[key] = name
					}
					continue
				}
				if !ok || err != nil || name != raw {
					return fmt.Errorf("invalid archive filename")
				}
			}
		}
		for _, field := range []string{"description", "document_date", "date_kind", "version", "metadata", "title"} {
			if value, exists := row[field]; exists {
				if _, ok := value.(string); !ok {
					return fmt.Errorf("invalid archive attachment %s", field)
				}
			}
		}
		text := func(field string) string { value, _ := row[field].(string); return value }
		if err := attachmentcatalog.ValidateCommon(text("description"), text("document_date"), text("date_kind"), text("version")); err != nil {
			return err
		}
		if version := row["metadata_version"]; version != nil && fmt.Sprint(version) != "1" {
			return fmt.Errorf("unsupported attachment metadata version")
		}
		if repo.IsExternalAttachment(mime) && strings.TrimSpace(text("title")) == "" {
			return fmt.Errorf("external attachment requires a title")
		}
		fields := map[string]any{}
		if _, exists := row["metadata"]; exists {
			raw := text("metadata")
			if err := json.Unmarshal([]byte(raw), &fields); err != nil || fields == nil {
				return fmt.Errorf("invalid archive attachment metadata")
			}
		}
		canonical, err := attachmentcatalog.ValidateMetadata(fields)
		if err != nil {
			return err
		}
		row["metadata"] = canonical
		delete(row, "sha256")
		delete(row, "size")
	}
	if !current {
		return nil
	}
	seen := make(map[string]map[string]bool)
	return forEachRestoreRow(spool, "attachment_targets", nil, func(row map[string]any) error {
		id, err := normalizeImportUUID(row["attachment_id"])
		if err != nil || byID[id] == nil || byID[id]["type"] == string(attachment.TypeThumbnail) {
			return fmt.Errorf("invalid compatibility target parent")
		}
		var target attachmentcatalog.Target
		if err := json.Unmarshal([]byte(fmt.Sprint(row["detail"])), &target); err != nil {
			return err
		}
		target, key, err := target.Normalize()
		if err != nil || key != row["target_key"] || target.Platform != row["platform"] || target.OS != row["os"] ||
			target.Architecture != row["architecture"] || attachmentcatalog.Normalize(target.OSVersion) != row["os_version"] {
			return fmt.Errorf("invalid archive compatibility target")
		}
		if seen[id] == nil {
			seen[id] = make(map[string]bool)
		}
		if len(seen[id]) >= 64 || seen[id][key] {
			return fmt.Errorf("duplicate or excessive archive compatibility targets")
		}
		seen[id][key] = true
		return nil
	})
}

func pruneRestoredAttachmentPreferences(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	query := rebindPlaceholders("SELECT id, favorites, hidden FROM attachment_preferences WHERE group_id = ?", dialect)
	rows, err := tx.QueryContext(ctx, query, gid.String())
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	type preference struct{ id, favorites, hidden string }
	var updates []preference
	for rows.Next() {
		var p preference
		if err := rows.Scan(&p.id, &p.favorites, &p.hidden); err != nil {
			return err
		}
		before := p
		for _, raw := range []*string{&p.favorites, &p.hidden} {
			var values []string
			if err := json.Unmarshal([]byte(*raw), &values); err != nil {
				return err
			}
			kept := make([]string, 0, len(values))
			for _, value := range values {
				if _, ok := attachmentcatalog.Get(strings.TrimSpace(value)); ok {
					kept = append(kept, value)
				}
			}
			encoded, _ := json.Marshal(kept)
			*raw = string(encoded)
		}
		if before != p {
			updates = append(updates, p)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, p := range updates {
		query := rebindPlaceholders("UPDATE attachment_preferences SET favorites = ?, hidden = ?, revision = revision + 1 WHERE id = ?", dialect)
		if _, err := tx.ExecContext(ctx, query, p.favorites, p.hidden, p.id); err != nil {
			return err
		}
	}
	return nil
}
