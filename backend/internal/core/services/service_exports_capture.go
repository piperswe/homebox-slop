package services

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const captureArchiveVersion = 13

var captureArchiveTables = []tableSpec{
	{
		name:         capturesource.Table,
		firstVersion: captureArchiveVersion,
		scope:        garageExportGroupScope,
		pkCol:        capturesource.FieldID,
		groupCols:    []string{capturesource.FieldGroupID},
		fkCols: map[string]string{
			capturesource.FieldEntityID: entitiesTable, capturesource.FieldAttachmentID: attachmentsTable,
			capturesource.FieldDocumentID:     documentTable,
			capturesource.FieldServiceVisitID: servicevisit.Table, capturesource.FieldHistoricalEventID: historicalevent.Table, capturesource.FieldUsageReadingID: usagereading.Table,
		},
	},
}

func validateRestoredCapture(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	q := rebindPlaceholders(`SELECT count(*) FROM capture_sources s
		JOIN entities e ON e.id = s.entity_id
		LEFT JOIN attachments a ON a.id = s.attachment_id
		LEFT JOIN entities owner ON owner.id = a.entity_attachments
		LEFT JOIN garage_documents d ON d.id = s.document_id
		LEFT JOIN usage_readings r ON r.id = s.usage_reading_id
		LEFT JOIN usage_meters m ON m.id = r.meter_id
		LEFT JOIN service_visits v ON v.id = s.service_visit_id
		LEFT JOIN historical_events h ON h.id = s.historical_event_id
		WHERE s.group_id = ? AND (
			e.group_entities <> s.group_id OR
			(s.item_disposition AND (s.task <> 'csv' OR NOT EXISTS (
				SELECT 1 FROM vehicle_profiles vp WHERE vp.entity_id = e.id))) OR
			(a.id IS NOT NULL AND (owner.id IS NULL OR owner.group_entities <> s.group_id OR a.type = 'thumbnail')) OR
			(d.id IS NOT NULL AND (d.entity_id <> e.id OR s.attachment_id IS NULL OR d.attachment_id <> s.attachment_id)) OR
			(m.id IS NOT NULL AND m.entity_id <> e.id) OR
			(v.id IS NOT NULL AND (v.entity_id <> e.id OR v.group_id <> s.group_id)) OR
			(h.id IS NOT NULL AND (h.entity_id <> e.id OR h.group_id <> s.group_id)))`, dialect)
	var bad int
	if err := tx.QueryRowContext(ctx, q, gid).Scan(&bad); err != nil {
		return err
	}
	if bad > 0 {
		return errors.New("capture provenance points outside the owning item")
	}
	return nil
}
