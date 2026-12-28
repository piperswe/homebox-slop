// Package attachmentcatalog defines public attachment categories independently of storage.
package attachmentcatalog

import "slices"

type Category struct {
	ID      string `json:"id"`
	Group   string `json:"group"`
	Label   string `json:"label"`
	Heading string `json:"heading"`
}

var Groups = []string{"general", "purchase", "technical", "software", "maintenance", "media"}

var categories = []Category{
	{"attachment", "general", "Attachment", "Attachments"},
	{"photo", "general", "Photo", "Photos"},
	{"video", "general", "Video", "Videos"},
	{"warranty", "purchase", "Warranty", "Warranty"},
	{"receipt", "purchase", "Receipt", "Receipts"},
	{"provenance", "purchase", "Provenance / ownership", "Provenance / ownership"},
	{"order_confirmation", "purchase", "Order confirmation", "Order confirmations"},
	{"invoice", "purchase", "Invoice", "Invoices"},
	{"shipping_delivery", "purchase", "Shipping and delivery", "Shipping and delivery"},
	{"appraisal_valuation", "purchase", "Appraisal and valuation", "Appraisals and valuations"},
	{"insurance", "purchase", "Insurance", "Insurance"},
	{"registration_licensing", "purchase", "Registration and licensing", "Registration and licensing"},
	{"sale_disposal", "purchase", "Sale and disposal", "Sales and disposals"},
	{"manual", "technical", "Manual", "Manuals"},
	{"technical_reference", "technical", "Technical reference / datasheet", "Technical references"},
	{"service_manual", "technical", "Service manual", "Service manuals"},
	{"safety_regulatory", "technical", "Safety / regulatory", "Safety / regulatory"},
	{"datasheet", "technical", "Datasheet", "Datasheets"},
	{"schematic", "technical", "Schematic", "Schematics"},
	{"mechanical_drawing", "technical", "Mechanical drawing", "Mechanical drawings"},
	{"model_3d", "technical", "3D model", "3D models"},
	{"pcb_design", "technical", "PCB design", "PCB designs"},
	{"bill_of_materials", "technical", "Bill of materials", "Bills of materials"},
	{"parts_catalog", "technical", "Parts catalog", "Parts catalogs"},
	{"installation_instructions", "technical", "Installation instructions", "Installation instructions"},
	{"compatibility_reference", "technical", "Compatibility reference", "Compatibility references"},
	{"configuration", "software", "Configuration", "Configuration"},
	{"firmware", "software", "Firmware", "Firmware"},
	{"driver", "software", "Driver", "Drivers"},
	{"software", "software", "Software", "Software"},
	{"source_code", "software", "Source code", "Source code"},
	{"backup", "software", "Backup", "Backups"},
	{"release_notes", "software", "Release notes", "Release notes"},
	{"recovery_media", "software", "Recovery media", "Recovery media"},
	{"service_history", "maintenance", "Service history", "Service history"},
	{"inspection_report", "maintenance", "Inspection report", "Inspection reports"},
	{"calibration", "maintenance", "Calibration", "Calibration"},
	{"test_results", "maintenance", "Test results", "Test results"},
	{"diagnostic_data", "maintenance", "Diagnostic data", "Diagnostic data"},
	{"repair_documentation", "maintenance", "Repair documentation", "Repair documentation"},
	{"condition_evidence", "maintenance", "Condition evidence", "Condition evidence"},
	{"maintenance_schedule", "maintenance", "Maintenance schedule", "Maintenance schedules"},
	{"audio", "media", "Audio", "Audio"},
	{"screenshot", "media", "Screenshot", "Screenshots"},
	{"product_literature", "media", "Product literature", "Product literature"},
	{"packaging", "media", "Packaging", "Packaging"},
	{"identification", "media", "Identification", "Identification"},
	{"correspondence", "media", "Correspondence", "Correspondence"},
	{"research_notes", "media", "Research and notes", "Research and notes"},
	{"map_route", "media", "Map and route", "Maps and routes"},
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
