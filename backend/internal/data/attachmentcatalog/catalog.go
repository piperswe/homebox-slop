// Package attachmentcatalog defines public attachment categories independently of storage.
package attachmentcatalog

import "slices"

type Category struct {
	ID      string `json:"id"`
	Group   string `json:"group"`
	Label   string `json:"label"`
	Heading string `json:"heading"`
}

const (
	groupGeneral     = "general"
	groupPurchase    = "purchase"
	groupTechnical   = "technical"
	groupSoftware    = "software"
	groupMaintenance = "maintenance"
	groupMedia       = "media"
	valueOther       = "other"
)

var Groups = []string{groupGeneral, groupPurchase, groupTechnical, groupSoftware, groupMaintenance, groupMedia}

var categories = []Category{
	{"attachment", groupGeneral, "Attachment", "Attachments"},
	{"photo", groupGeneral, "Photo", "Photos"},
	{"video", groupGeneral, "Video", "Videos"},
	{"warranty", groupPurchase, "Warranty", "Warranty"},
	{"receipt", groupPurchase, "Receipt", "Receipts"},
	{"provenance", groupPurchase, "Provenance / ownership", "Provenance / ownership"},
	{"order_confirmation", groupPurchase, "Order confirmation", "Order confirmations"},
	{"invoice", groupPurchase, "Invoice", "Invoices"},
	{"shipping_delivery", groupPurchase, "Shipping and delivery", "Shipping and delivery"},
	{"appraisal_valuation", groupPurchase, "Appraisal and valuation", "Appraisals and valuations"},
	{"insurance", groupPurchase, "Insurance", "Insurance"},
	{"registration_licensing", groupPurchase, "Registration and licensing", "Registration and licensing"},
	{"sale_disposal", groupPurchase, "Sale and disposal", "Sales and disposals"},
	{"manual", groupTechnical, "Manual", "Manuals"},
	{"technical_reference", groupTechnical, "Technical reference / datasheet", "Technical references"},
	{"service_manual", groupTechnical, "Service manual", "Service manuals"},
	{"safety_regulatory", groupTechnical, "Safety / regulatory", "Safety / regulatory"},
	{"datasheet", groupTechnical, "Datasheet", "Datasheets"},
	{"schematic", groupTechnical, "Schematic", "Schematics"},
	{"mechanical_drawing", groupTechnical, "Mechanical drawing", "Mechanical drawings"},
	{"model_3d", groupTechnical, "3D model", "3D models"},
	{"pcb_design", groupTechnical, "PCB design", "PCB designs"},
	{"bill_of_materials", groupTechnical, "Bill of materials", "Bills of materials"},
	{"parts_catalog", groupTechnical, "Parts catalog", "Parts catalogs"},
	{"installation_instructions", groupTechnical, "Installation instructions", "Installation instructions"},
	{"compatibility_reference", groupTechnical, "Compatibility reference", "Compatibility references"},
	{"configuration", groupSoftware, "Configuration", "Configuration"},
	{"firmware", groupSoftware, "Firmware", "Firmware"},
	{"driver", groupSoftware, "Driver", "Drivers"},
	{groupSoftware, groupSoftware, "Software", "Software"},
	{"source_code", groupSoftware, "Source code", "Source code"},
	{"backup", groupSoftware, "Backup", "Backups"},
	{"release_notes", groupSoftware, "Release notes", "Release notes"},
	{"recovery_media", groupSoftware, "Recovery media", "Recovery media"},
	{"service_history", groupMaintenance, "Service history", "Service history"},
	{"inspection_report", groupMaintenance, "Inspection report", "Inspection reports"},
	{"calibration", groupMaintenance, "Calibration", "Calibration"},
	{"test_results", groupMaintenance, "Test results", "Test results"},
	{"diagnostic_data", groupMaintenance, "Diagnostic data", "Diagnostic data"},
	{"repair_documentation", groupMaintenance, "Repair documentation", "Repair documentation"},
	{"condition_evidence", groupMaintenance, "Condition evidence", "Condition evidence"},
	{"maintenance_schedule", groupMaintenance, "Maintenance schedule", "Maintenance schedules"},
	{"audio", groupMedia, "Audio", "Audio"},
	{"screenshot", groupMedia, "Screenshot", "Screenshots"},
	{"product_literature", groupMedia, "Product literature", "Product literature"},
	{"packaging", groupMedia, "Packaging", "Packaging"},
	{"identification", groupMedia, "Identification", "Identification"},
	{"correspondence", groupMedia, "Correspondence", "Correspondence"},
	{"research_notes", groupMedia, "Research and notes", "Research and notes"},
	{"map_route", groupMedia, "Map and route", "Maps and routes"},
}

func List() []Category { return slices.Clone(categories) }

func Get(id string) (Category, bool) {
	pos := slices.IndexFunc(categories, func(category Category) bool { return category.ID == id })
	if pos < 0 {
		return Category{}, false
	}
	return categories[pos], true
}

// StorageValues includes the private thumbnail row type.
func StorageValues() []string {
	values := make([]string, 0, len(categories)+1)
	for _, category := range categories {
		values = append(values, category.ID)
	}
	return append(values, "thumbnail")
}
