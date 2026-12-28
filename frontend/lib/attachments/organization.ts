export type AttachmentCategory = { id: string; group: string; label: string; heading: string };

export type CustomAttachmentCategory = {
  id: string;
  name: string;
  group: string;
  archived: boolean;
  revision: number;
};

export type AttachmentCatalog = {
  canManage: boolean;
  builtins: AttachmentCategory[];
  custom: CustomAttachmentCategory[];
  groups: string[];
  profiles: { id: string; fields: Record<string, string> }[];
  platforms: string[];
  operatingSystems: string[];
  architectures: string[];
  dateKinds: string[];
};

export type AttachmentPreferences = { favorites: string[]; hidden: string[]; revision: number };
export type AttachmentSuggestion = { category: string; reason: string; evidence: string; confidence: string };
export type AttachmentTarget = {
  platform?: string;
  platformOther?: string;
  os?: string;
  osOther?: string;
  osVersion?: string;
  architecture?: string;
  architectureOther?: string;
  deviceModel?: string;
  hardwareRevision?: string;
  deviceIds?: string[];
};

export type AttachmentEdit = {
  expectedRevision?: number;
  title?: string | null;
  type?: string;
  customCategoryId?: string | null;
  primary?: boolean;
  description?: string | null;
  date?: string | null;
  dateKind?: string | null;
  version?: string | null;
  metadata?: Record<string, string | number | null> | null;
  targets?: AttachmentTarget[] | null;
};

export type AttachmentDetails = Omit<AttachmentEdit, "title" | "description" | "date" | "dateKind" | "version"> & {
  title: string;
  description: string;
  date: string;
  dateKind: string;
  version: string;
  id: string;
  revision: number;
  filename: string | null;
  legacyFilename: string | null;
  titleIsDefault: boolean;
};

export type AttachmentUploadOutcome = {
  attachmentId: string;
  sha256: string;
  deduplicated: boolean;
  differences?: string[];
  originalFilenameUnknown?: boolean;
};

export const attachmentFilename = (attachment: {
  filename?: string | null;
  legacyFilename?: string | null;
  title?: string;
}) => attachment.filename ?? attachment.legacyFilename ?? attachment.title;

export const builtinAttachmentCategories = [
  {
    id: "attachment",
    group: "general",
    label: "Attachment",
    heading: "Attachments",
  },
  {
    id: "photo",
    group: "general",
    label: "Photo",
    heading: "Photos",
  },
  {
    id: "video",
    group: "general",
    label: "Video",
    heading: "Videos",
  },
  {
    id: "warranty",
    group: "purchase",
    label: "Warranty",
    heading: "Warranty",
  },
  {
    id: "receipt",
    group: "purchase",
    label: "Receipt",
    heading: "Receipts",
  },
  {
    id: "provenance",
    group: "purchase",
    label: "Provenance / ownership",
    heading: "Provenance / ownership",
  },
  {
    id: "order_confirmation",
    group: "purchase",
    label: "Order confirmation",
    heading: "Order confirmations",
  },
  {
    id: "invoice",
    group: "purchase",
    label: "Invoice",
    heading: "Invoices",
  },
  {
    id: "shipping_delivery",
    group: "purchase",
    label: "Shipping and delivery",
    heading: "Shipping and delivery",
  },
  {
    id: "appraisal_valuation",
    group: "purchase",
    label: "Appraisal and valuation",
    heading: "Appraisals and valuations",
  },
  {
    id: "insurance",
    group: "purchase",
    label: "Insurance",
    heading: "Insurance",
  },
  {
    id: "registration_licensing",
    group: "purchase",
    label: "Registration and licensing",
    heading: "Registration and licensing",
  },
  {
    id: "sale_disposal",
    group: "purchase",
    label: "Sale and disposal",
    heading: "Sales and disposals",
  },
  {
    id: "manual",
    group: "technical",
    label: "Manual",
    heading: "Manuals",
  },
  {
    id: "technical_reference",
    group: "technical",
    label: "Technical reference / datasheet",
    heading: "Technical references",
  },
  {
    id: "service_manual",
    group: "technical",
    label: "Service manual",
    heading: "Service manuals",
  },
  {
    id: "safety_regulatory",
    group: "technical",
    label: "Safety / regulatory",
    heading: "Safety / regulatory",
  },
  {
    id: "datasheet",
    group: "technical",
    label: "Datasheet",
    heading: "Datasheets",
  },
  {
    id: "schematic",
    group: "technical",
    label: "Schematic",
    heading: "Schematics",
  },
  {
    id: "mechanical_drawing",
    group: "technical",
    label: "Mechanical drawing",
    heading: "Mechanical drawings",
  },
  {
    id: "model_3d",
    group: "technical",
    label: "3D model",
    heading: "3D models",
  },
  {
    id: "pcb_design",
    group: "technical",
    label: "PCB design",
    heading: "PCB designs",
  },
  {
    id: "bill_of_materials",
    group: "technical",
    label: "Bill of materials",
    heading: "Bills of materials",
  },
  {
    id: "parts_catalog",
    group: "technical",
    label: "Parts catalog",
    heading: "Parts catalogs",
  },
  {
    id: "installation_instructions",
    group: "technical",
    label: "Installation instructions",
    heading: "Installation instructions",
  },
  {
    id: "compatibility_reference",
    group: "technical",
    label: "Compatibility reference",
    heading: "Compatibility references",
  },
  {
    id: "configuration",
    group: "software",
    label: "Configuration",
    heading: "Configuration",
  },
  {
    id: "firmware",
    group: "software",
    label: "Firmware",
    heading: "Firmware",
  },
  {
    id: "driver",
    group: "software",
    label: "Driver",
    heading: "Drivers",
  },
  {
    id: "software",
    group: "software",
    label: "Software",
    heading: "Software",
  },
  {
    id: "source_code",
    group: "software",
    label: "Source code",
    heading: "Source code",
  },
  {
    id: "backup",
    group: "software",
    label: "Backup",
    heading: "Backups",
  },
  {
    id: "release_notes",
    group: "software",
    label: "Release notes",
    heading: "Release notes",
  },
  {
    id: "recovery_media",
    group: "software",
    label: "Recovery media",
    heading: "Recovery media",
  },
  {
    id: "service_history",
    group: "maintenance",
    label: "Service history",
    heading: "Service history",
  },
  {
    id: "inspection_report",
    group: "maintenance",
    label: "Inspection report",
    heading: "Inspection reports",
  },
  {
    id: "calibration",
    group: "maintenance",
    label: "Calibration",
    heading: "Calibration",
  },
  {
    id: "test_results",
    group: "maintenance",
    label: "Test results",
    heading: "Test results",
  },
  {
    id: "diagnostic_data",
    group: "maintenance",
    label: "Diagnostic data",
    heading: "Diagnostic data",
  },
  {
    id: "repair_documentation",
    group: "maintenance",
    label: "Repair documentation",
    heading: "Repair documentation",
  },
  {
    id: "condition_evidence",
    group: "maintenance",
    label: "Condition evidence",
    heading: "Condition evidence",
  },
  {
    id: "maintenance_schedule",
    group: "maintenance",
    label: "Maintenance schedule",
    heading: "Maintenance schedules",
  },
  {
    id: "audio",
    group: "media",
    label: "Audio",
    heading: "Audio",
  },
  {
    id: "screenshot",
    group: "media",
    label: "Screenshot",
    heading: "Screenshots",
  },
  {
    id: "product_literature",
    group: "media",
    label: "Product literature",
    heading: "Product literature",
  },
  {
    id: "packaging",
    group: "media",
    label: "Packaging",
    heading: "Packaging",
  },
  {
    id: "identification",
    group: "media",
    label: "Identification",
    heading: "Identification",
  },
  {
    id: "correspondence",
    group: "media",
    label: "Correspondence",
    heading: "Correspondence",
  },
  {
    id: "research_notes",
    group: "media",
    label: "Research and notes",
    heading: "Research and notes",
  },
  {
    id: "map_route",
    group: "media",
    label: "Map and route",
    heading: "Maps and routes",
  },
] satisfies AttachmentCategory[];

export const attachmentCategoryLabel = (
  category: { type: string; customCategoryName?: string | null },
  t: (key: string) => string
) =>
  category.customCategoryName ??
  t(`attachment_catalog.labels.${category.type === "thumbnail" ? "photo" : category.type}`);
