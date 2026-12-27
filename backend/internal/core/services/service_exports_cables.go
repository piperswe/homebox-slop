package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableassertion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableconfiguration"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableendpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablepath"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
)

const cableArchiveVersion = 18

// Receipts refer to local callers and are deliberately excluded.
func cableArchiveTable(name string, refs, deferred map[string]string) tableSpec {
	return tableSpec{name: name, firstVersion: cableArchiveVersion, scope: "group_id = ?", groupCols: []string{cableprofile.FieldGroupID}, pkCol: "id", fkCols: refs, deferCols: deferred}
}

var cableArchiveTables = []tableSpec{
	cableArchiveTable("cable_definitions", nil, nil),
	cableArchiveTable("cable_mating_rules", nil, nil),
	cableArchiveTable(cableprofile.Table, map[string]string{cableprofile.FieldEntityID: entitiesTable}, nil),
	cableArchiveTable(cableendpoint.Table, map[string]string{cableendpoint.FieldProfileID: cableprofile.Table, "host_id": entitiesTable, "photo_id": attachmentsTable}, nil),
	cableArchiveTable(cableconfiguration.Table, map[string]string{cableendpoint.FieldProfileID: cableprofile.Table}, nil),
	cableArchiveTable("cable_tips", map[string]string{"configuration_id": cableconfiguration.Table, "interface_id": cableendpoint.Table, "tip_id": entitiesTable}, nil),
	cableArchiveTable(cablepath.Table, map[string]string{cableendpoint.FieldProfileID: cableprofile.Table, "from_id": cableendpoint.Table, "to_id": cableendpoint.Table, "configuration_id": cableconfiguration.Table}, nil),
	cableArchiveTable("cable_channels", map[string]string{"path_id": cablepath.Table}, nil),
	cableArchiveTable("cable_converters", map[string]string{"path_id": cablepath.Table}, nil),
	cableArchiveTable("cable_runs", map[string]string{cableendpoint.FieldProfileID: cableprofile.Table, "tester_id": entitiesTable}, map[string]string{"corrects_id": "cable_runs"}),
	cableArchiveTable("cable_evidences", map[string]string{cableendpoint.FieldProfileID: cableprofile.Table, "run_id": "cable_runs", "attachment_id": attachmentsTable}, nil),
	cableArchiveTable(cableassertion.Table, map[string]string{cableendpoint.FieldProfileID: cableprofile.Table, "path_id": cablepath.Table, "endpoint_id": cableendpoint.Table, "configuration_id": cableconfiguration.Table, "channel_id": "cable_channels", "evidence_id": "cable_evidences"}, map[string]string{"supersedes_id": cableassertion.Table}),
	cableArchiveTable("cable_values", map[string]string{"assertion_id": cableassertion.Table}, nil),
	cableArchiveTable("cable_stock_movements", map[string]string{"spool_id": entitiesTable, "lead_id": entitiesTable}, map[string]string{"corrects_id": "cable_stock_movements"}),
	cableArchiveTable("cable_ports", map[string]string{cableprofile.FieldEntityID: entitiesTable}, nil),
	cableArchiveTable("cable_links", map[string]string{"endpoint_id": cableendpoint.Table, "port_id": "cable_ports", "configuration_id": cableconfiguration.Table}, nil),
}

func (mf Manifest) hasCableData() bool {
	if mf.CablesEnabled {
		return true
	}
	for _, table := range cableArchiveTables {
		if mf.Counts[table.name] > 0 {
			return true
		}
	}
	return false
}
