package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovenance"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
)

const ownershipArchiveVersion = 11

const (
	documentTable      = "garage_documents"
	provenanceTable    = "garage_provenances"
	renewalTermTable   = "garage_renewal_terms"
	coverageTermTable  = "garage_coverage_terms"
	ownershipItemScope = "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)"
)

var ownershipArchiveTables = []tableSpec{
	{name: documentTable, scope: ownershipItemScope, firstVersion: ownershipArchiveVersion, pkCol: "id",
		fkCols: map[string]string{garagecoverageterm.FieldEntityID: entitiesTable, "attachment_id": attachmentsTable}},
	{name: provenanceTable, scope: ownershipItemScope, firstVersion: ownershipArchiveVersion, pkCol: "id",
		fkCols: map[string]string{garagecoverageterm.FieldEntityID: entitiesTable, garageprovenance.FieldPartID: entitiesTable}},
	{name: renewalTermTable, scope: ownershipItemScope, firstVersion: ownershipArchiveVersion, pkCol: "id",
		fkCols: map[string]string{garagecoverageterm.FieldEntityID: entitiesTable}, deferCols: map[string]string{"previous_id": renewalTermTable}},
	{name: "garage_plate_periods", scope: ownershipItemScope, firstVersion: ownershipArchiveVersion, pkCol: "id",
		fkCols: map[string]string{garagecoverageterm.FieldEntityID: entitiesTable}},
	{name: coverageTermTable, scope: ownershipItemScope, firstVersion: ownershipArchiveVersion, pkCol: "id",
		fkCols:    map[string]string{garagecoverageterm.FieldEntityID: entitiesTable, garagecoverageterm.FieldMeterID: usagemeter.Table, garagecoverageterm.FieldBaselineReadingID: usageReadingsArchiveTable, garagecoverageterm.FieldWheelSourceID: garagewheelitem.Table},
		deferCols: map[string]string{"previous_id": coverageTermTable}},
	{name: "garage_document_evidences", scope: "document_id IN (SELECT id FROM garage_documents WHERE " + ownershipItemScope + ")",
		firstVersion: ownershipArchiveVersion, pkCol: "id", fkCols: map[string]string{
			"document_id": documentTable, "provenance_id": provenanceTable, "renewal_id": renewalTermTable,
			"coverage_id": coverageTermTable, "observation_id": catalogObservationTable,
		}},
}
