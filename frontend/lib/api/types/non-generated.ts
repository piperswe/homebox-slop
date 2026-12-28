export enum AttachmentTypes {
  Photo = "photo",
  Manual = "manual",
  Warranty = "warranty",
  Attachment = "attachment",
  Receipt = "receipt",
  TechnicalReference = "technical_reference",
  ServiceManual = "service_manual",
  SafetyRegulatory = "safety_regulatory",
  Provenance = "provenance",
  Configuration = "configuration",
  ServiceHistory = "service_history",
  Video = "video",
  OrderConfirmation = "order_confirmation",
  Invoice = "invoice",
  ShippingDelivery = "shipping_delivery",
  AppraisalValuation = "appraisal_valuation",
  Insurance = "insurance",
  RegistrationLicensing = "registration_licensing",
  SaleDisposal = "sale_disposal",
  Datasheet = "datasheet",
  Schematic = "schematic",
  MechanicalDrawing = "mechanical_drawing",
  Model3d = "model_3d",
  PcbDesign = "pcb_design",
  BillOfMaterials = "bill_of_materials",
  PartsCatalog = "parts_catalog",
  InstallationInstructions = "installation_instructions",
  CompatibilityReference = "compatibility_reference",
  Firmware = "firmware",
  Driver = "driver",
  Software = "software",
  SourceCode = "source_code",
  Backup = "backup",
  ReleaseNotes = "release_notes",
  RecoveryMedia = "recovery_media",
  InspectionReport = "inspection_report",
  Calibration = "calibration",
  TestResults = "test_results",
  DiagnosticData = "diagnostic_data",
  RepairDocumentation = "repair_documentation",
  ConditionEvidence = "condition_evidence",
  MaintenanceSchedule = "maintenance_schedule",
  Audio = "audio",
  Screenshot = "screenshot",
  ProductLiterature = "product_literature",
  Packaging = "packaging",
  Identification = "identification",
  Correspondence = "correspondence",
  ResearchNotes = "research_notes",
  MapRoute = "map_route",
}

export type Result<T> = {
  item: T;
};

export interface PaginationResult<T> {
  items: T[];
  page: number;
  pageSize: number;
  total: number;
}
