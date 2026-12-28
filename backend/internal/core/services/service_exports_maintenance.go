package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovider"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
)

const serviceArchiveVersion = 5

const (
	serviceProviderTable  = "garage_providers"
	serviceRoleTable      = "equipment_roles"
	serviceOperationTable = "service_operation_revisions"
	serviceInvoiceTable   = "service_invoices"
	serviceVisitTable     = "service_visits"
	historicalEventTable  = "historical_events"
	visitsScope           = "SELECT id FROM service_visits WHERE group_id = ?"
	historyScope          = "SELECT id FROM historical_events WHERE group_id = ?"
	invoicesScope         = "SELECT id FROM service_invoices WHERE group_id = ?"
)

func serviceArchiveTable(name, scope string, groupOwned, priced bool, relations map[string]string) tableSpec {
	t := tableSpec{name: name, firstVersion: serviceArchiveVersion, scope: scope, pkCol: "id", fkCols: relations}
	if groupOwned {
		t.groupCols = []string{garageprovider.FieldGroupID}
	}
	if priced {
		t.currencyFK = "price_currency"
	}
	return t
}

var serviceArchiveTables = []tableSpec{
	serviceArchiveTable(serviceProviderTable, "group_id = ?", true, false, nil),
	serviceArchiveTable(serviceRoleTable, "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)", false, false,
		map[string]string{maintenanceentry.FieldEntityID: entitiesTable}),
	serviceArchiveTable(serviceOperationTable, "group_id = ?", true, false, nil),
	serviceArchiveTable(serviceInvoiceTable, "group_id = ?", true, true, map[string]string{"provider_id": serviceProviderTable}),
	serviceArchiveTable(serviceVisitTable, "group_id = ?", true, true, map[string]string{
		maintenanceentry.FieldEntityID: entitiesTable, "entry_id": maintenanceArchiveTable, "provider_id": serviceProviderTable, "reading_id": "usage_readings",
	}),
	serviceArchiveTable(historicalEventTable, "group_id = ?", true, true, map[string]string{
		maintenanceentry.FieldEntityID: entitiesTable, "reconciled_visit_id": serviceVisitTable, "provider_id": serviceProviderTable,
	}),
	serviceArchiveTable("invoice_allocations", "invoice_id IN ("+invoicesScope+")", false, false, map[string]string{
		"invoice_id": serviceInvoiceTable, "visit_id": serviceVisitTable,
	}),
	serviceLineArchiveTable(partsServiceLinesTable, "visit_id IN ("+visitsScope+") OR historical_event_id IN ("+historyScope+")", false, false,
		map[string]string{"visit_id": serviceVisitTable, "historical_event_id": historicalEventTable,
			"role_id": serviceRoleTable, "custom_revision_id": serviceOperationTable}),
	serviceArchiveTable("service_evidences", "visit_id IN ("+visitsScope+") OR historical_event_id IN ("+historyScope+") OR invoice_id IN ("+invoicesScope+")",
		false, false, map[string]string{"visit_id": serviceVisitTable, "historical_event_id": historicalEventTable,
			"invoice_id": serviceInvoiceTable, "attachment_id": attachmentsTable}),
}

const serviceDetailsArchiveVersion = 17

func serviceLineArchiveTable(name, scope string, groupOwned, priced bool, relations map[string]string) tableSpec {
	table := serviceArchiveTable(name, scope, groupOwned, priced, relations)
	table.deferCols = map[string]string{"related_line_id": partsServiceLinesTable}
	return table
}

var serviceDetailsArchiveTables = []tableSpec{
	{name: "service_invoice_details", firstVersion: serviceDetailsArchiveVersion, pkCol: "id",
		scope: "invoice_id IN (" + invoicesScope + ")", fkCols: map[string]string{"invoice_id": serviceInvoiceTable}},
	{name: "service_packages", firstVersion: serviceDetailsArchiveVersion, pkCol: "id",
		scope: "group_id = ?", groupCols: []string{garageprovider.FieldGroupID}},
}
