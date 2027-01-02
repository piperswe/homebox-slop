/* post-processed by ./scripts/process-types.go */
/* eslint-disable */
/* tslint:disable */
// @ts-nocheck
/*
 * ---------------------------------------------------------------
 * ## THIS FILE WAS GENERATED VIA SWAGGER-TYPESCRIPT-API        ##
 * ##                                                           ##
 * ## AUTHOR: acacode                                           ##
 * ## SOURCE: https://github.com/acacode/swagger-typescript-api ##
 * ---------------------------------------------------------------
 */

export enum UsergroupRole {
  DefaultRole = "user",
  RoleUser = "user",
  RoleOwner = "owner",
}

export enum TemplatefieldType {
  TypeText = "text",
  TypeNumber = "number",
  TypeBoolean = "boolean",
  TypeTime = "time",
}

export enum SpecStage {
  StageIdentify = "identify",
  StageRecord = "record",
  StageDocuments = "documents",
  StageDrivers = "drivers",
  StagePurchase = "purchase",
  StageWarranty = "warranty",
  StageValue = "value",
  StageCable = "cable",
  StageGarage = "garage",
  StageVerify = "verify",
}

export enum SpecQuestionKind {
  QuestionOverwrite = "overwrite",
  QuestionRename = "rename",
  QuestionMoveAIResearched = "move_ai_researched",
  QuestionNewTag = "new_tag",
  QuestionDuplicate = "duplicate",
  QuestionPackaging = "packaging",
  QuestionReceiptChoice = "receipt_choice",
  QuestionProfile = "profile",
  QuestionValueNote = "value_note",
}

export enum MaintenanceFilterStatus {
  MaintenanceFilterStatusScheduled = "scheduled",
  MaintenanceFilterStatusCompleted = "completed",
  MaintenanceFilterStatusBoth = "both",
}

export enum EntityPathType {
  EntityPathTypeLocation = "location",
  EntityPathTypeItem = "item",
}

export enum PasskeychallengePurpose {
  PurposeRegister = "register",
  PurposeLogin = "login",
}

export enum LabelmakerContentType {
  /** Can encode any text (URLs, names, etc.) */
  ContentTypeAny = "any",
  /** Letters, numbers, limited symbols */
  ContentTypeAlphanumeric = "alphanumeric",
  /** Digits only */
  ContentTypeNumeric = "numeric",
}

export enum LabelmakerBarcodeFormat {
  BarcodeQR = "qr",
  BarcodeCode128 = "code128",
  BarcodeCode39 = "code39",
  BarcodeDataMatrix = "datamatrix",
  BarcodeEAN13 = "ean13",
  BarcodeEAN8 = "ean8",
  BarcodeUPCA = "upca",
}

export enum GarageTransitionKind {
  Replacement = "replacement",
  Rollover = "rollover",
}

export enum GarageServicePlanBasis {
  ServicePlanManufacturer = "manufacturer",
  ServicePlanPreventive = "preventive",
  ServicePlanTrack = "track",
}

export enum GarageServiceIntervalPhase {
  ServicePhaseInitial = "initial",
  ServicePhaseSubsequent = "subsequent",
}

export enum GarageServiceDecisionKind {
  ServiceSnooze = "snooze",
  ServiceSkip = "skip",
  ServiceClear = "clear",
}

export enum GarageServiceConditionComparison {
  ServiceConditionMinimum = "at_or_below",
  ServiceConditionMaximum = "at_or_above",
  ServiceConditionIndicator = "reported_due",
}

export enum GarageScheduleState {
  ScheduleUpcoming = "upcoming",
  ScheduleDueSoon = "due_soon",
  ScheduleDue = "due",
  ScheduleOverdue = "overdue",
  ScheduleReview = "review",
  ScheduleCompleted = "completed",
  ScheduleWaiting = "waiting",
  ScheduleCancelled = "cancelled",
}

export enum GarageMeterMode {
  Counter = "counter",
  Trips = "trips",
}

export enum GarageLifecycle {
  Active = "active",
  Former = "former",
  Archived = "archived",
}

export enum GarageIssueState {
  IssueOpen = "open",
  IssueInvestigating = "investigating",
  IssueMonitoring = "monitoring",
  IssueResolved = "resolved",
  IssueReopened = "reopened",
}

export enum GarageInstallationActionKind {
  FitPart = "fit",
  RemovePart = "remove",
  TransferPart = "transfer",
  CorrectFit = "correct",
}

export enum GarageEnergyStream {
  Fuel = "fuel",
  Charging = "charging",
}

export enum GarageEnergyBasis {
  Dispensed = "dispensed",
  Wall = "wall",
  Battery = "battery",
}

export enum GarageDispositionPrecision {
  DispositionDay = "day",
  DispositionMonth = "month",
  DispositionYear = "year",
  DispositionUndated = "unknown",
}

export enum GarageDispositionKind {
  DispositionSale = "sale",
  DispositionGift = "gift",
  DispositionOther = "other",
  DispositionUnknown = "unknown",
}

export enum GarageDimension {
  Distance = "distance",
  Duration = "duration",
  Cycles = "cycles",
  Volume = "volume",
}

export enum GarageCostSource {
  CostExpenseSource = "expense",
  CostVisitSource = "visit",
  CostAllocationSource = "allocation",
  CostLegacySource = "legacy",
  CostHistorySource = "historical",
}

export enum GarageCostCategory {
  CostMaintenance = "maintenance",
  CostRepair = "repair",
  CostModification = "modification",
  CostConsumables = "consumables",
  CostRegistration = "registration",
  CostFuel = "fuel",
  CostCharging = "charging",
  CostOther = "other",
  CostLegacy = "legacy_maintenance",
}

export enum GarageConnectorSource {
  ConnectorBMW = "bmw-cardata",
  ConnectorOBD = "elm327-obd2",
}

export enum GarageComponentOrigin {
  OriginUnknown = "unknown",
  OriginFactory = "factory",
  OriginReplacement = "replacement",
}

export enum GarageCompatibilityState {
  FitUnknown = "unknown",
  FitCompatible = "compatible",
  FitIncompatible = "incompatible",
  FitConditional = "conditional",
}

export enum ExportStatus {
  DefaultStatus = "pending",
  StatusPending = "pending",
  StatusRunning = "running",
  StatusCompleted = "completed",
  StatusFailed = "failed",
}

export enum ExportKind {
  DefaultKind = "export",
  KindExport = "export",
  KindImport = "import",
}

export enum EntityfieldType {
  TypeText = "text",
  TypeNumber = "number",
  TypeBoolean = "boolean",
  TypeTime = "time",
}

export enum AuthrolesRole {
  DefaultRole = "user",
  RoleAdmin = "admin",
  RoleUser = "user",
  RoleAttachments = "attachments",
}

export enum AttachmentType {
  DefaultType = "attachment",
  TypeAttachment = "attachment",
  TypePhoto = "photo",
  TypeVideo = "video",
  TypeWarranty = "warranty",
  TypeReceipt = "receipt",
  TypeProvenance = "provenance",
  TypeOrderConfirmation = "order_confirmation",
  TypeInvoice = "invoice",
  TypeShippingDelivery = "shipping_delivery",
  TypeAppraisalValuation = "appraisal_valuation",
  TypeInsurance = "insurance",
  TypeRegistrationLicensing = "registration_licensing",
  TypeSaleDisposal = "sale_disposal",
  TypeManual = "manual",
  TypeTechnicalReference = "technical_reference",
  TypeServiceManual = "service_manual",
  TypeSafetyRegulatory = "safety_regulatory",
  TypeDatasheet = "datasheet",
  TypeSchematic = "schematic",
  TypeMechanicalDrawing = "mechanical_drawing",
  TypeModel3D = "model_3d",
  TypePcbDesign = "pcb_design",
  TypeBillOfMaterials = "bill_of_materials",
  TypePartsCatalog = "parts_catalog",
  TypeInstallationInstructions = "installation_instructions",
  TypeCompatibilityReference = "compatibility_reference",
  TypeConfiguration = "configuration",
  TypeFirmware = "firmware",
  TypeDriver = "driver",
  TypeSoftware = "software",
  TypeSourceCode = "source_code",
  TypeBackup = "backup",
  TypeReleaseNotes = "release_notes",
  TypeRecoveryMedia = "recovery_media",
  TypeServiceHistory = "service_history",
  TypeInspectionReport = "inspection_report",
  TypeCalibration = "calibration",
  TypeTestResults = "test_results",
  TypeDiagnosticData = "diagnostic_data",
  TypeRepairDocumentation = "repair_documentation",
  TypeConditionEvidence = "condition_evidence",
  TypeMaintenanceSchedule = "maintenance_schedule",
  TypeAudio = "audio",
  TypeScreenshot = "screenshot",
  TypeProductLiterature = "product_literature",
  TypePackaging = "packaging",
  TypeIdentification = "identification",
  TypeCorrespondence = "correspondence",
  TypeResearchNotes = "research_notes",
  TypeMapRoute = "map_route",
  TypeThumbnail = "thumbnail",
}

export interface AiAdministration {
  blocked: string[];
  canRebuild: boolean;
  /**
   * Cost is what settled requests of this month are known to have cost.
   * Estimated is the part of it that no provider stated. UnknownCost
   * counts the requests Cost leaves out.
   */
  costMicros: number;
  estimatedMicros: number;
  evidence: AiEvidence[];
  facts: Record<string, Record<string, AiAnnotation>>;
  history: AiAudit[];
  legacy: AiDeployment;
  migration: AiSettings;
  /**
   * RollbackBlocked says why the previous revision cannot be restored, when
   * there is one to restore. The page then explains instead of offering it.
   */
  rollbackBlocked: AiRefusal;
  /** Spend is counted against the monthly limit and includes reservations. */
  spendMicros: number;
  state: AiState;
  unknownCostRequests: number;
  /**
   * Unpublished counts the differences between the saved draft and the
   * published settings. It words the status line and gates nothing.
   */
  unpublished: number;
  warning: boolean;
}

export interface AiAnnotation {
  at: number;
  reason: string;
  scope: string;
  source: string;
  upstream: string;
  value: string;
}

export interface AiApproval {
  approve: string[];
  clear: boolean;
  digest: string;
  version: number;
}

export interface AiAssignment {
  alternatives: string[];
  data: string[];
  mode: string;
  profile: string;
}

export interface AiAudit {
  action: string;
  actor: string;
  at: number;
  changes: string;
  result: string;
  revision: number;
}

export interface AiCatalog {
  lastSuccess: number;
  models: AiCatalogEntry[];
  refreshAt: number;
  retryAt: number;
  running: boolean;
  stale: boolean;
  status: string;
  total: number;
}

export interface AiCatalogEntry {
  available: boolean;
  /** CanonicalSlug is the name the provider answers with for this model. */
  canonicalSlug: string;
  contextLength: number;
  firstSeen: number;
  id: string;
  lastSeen: number;
  /** Price is what the provider's catalog lists, if it lists a usable one. */
  price: AiRates;
}

export interface AiChange {
  fields: string[];
  id: string;
  kind: string;
  name: string;
  section: string;
}

export interface AiConnection {
  account: string;
  allow: string[];
  attempts: number;
  concurrency: number;
  credentialVersion: number;
  deny: string[];
  enabled: boolean;
  endpoint: string;
  id: string;
  local: boolean;
  name: string;
  prices: Record<string, AiPrice>;
  provider: string;
  source: string;
  timeout: number;
}

export interface AiDeployment {
  driver: string;
  experimental: boolean;
  garageLimit: number;
  minScore: number;
  recommended: boolean;
  routes: AiLegacyRoute[];
  tagLimit: number;
}

export interface AiDescriptor {
  custom: boolean;
  fields: AiField[];
  /** Formats lists the request formats an operation offers besides its default. */
  formats: Record<string, string[]>;
  id: string;
  /** Models lists the operations of each model the provider documents. */
  models: Record<string, string[]>;
  name: string;
  operations: string[];
  protocol: string;
  ready: boolean;
  reason: string;
  supportsCustomEndpoints: boolean;
}

export interface AiDestination {
  attempts: number;
  concurrency: number;
  data: string[];
  endpoint: string;
  features: string[];
  id: string;
  provider: string;
  source: string;
  timeout: number;
}

export interface AiEvidence {
  attempts: number;
  costMicros: number;
  detail: string;
  dimensions: number;
  feature: string;
  /** HTTPStatus and Detail describe the last attempt when it failed. */
  httpStatus: number;
  inputTokens: number;
  latencyMs: number;
  outputTokens: number;
  profile: string;
  /**
   * Reported is true when the provider stated every cost counted here.
   * Otherwise the cost is an estimate from a price.
   */
  reportedCost: boolean;
  revision: number;
  /** Served is the model that answered when it is not the one requested. */
  servedModel: string;
  signals: string[];
  status: string;
  testedAt: number;
  timeoutSeconds: number;
  unknownCost: boolean;
}

export interface AiField {
  choices: string[];
  default: string;
  help: string;
  key: string;
  label: string;
  lock: string;
  max: number;
  min: number;
  required: boolean;
  type: string;
  visibleWhen: Record<string, string>;
}

export interface AiFlow {
  changed: boolean;
  data: string[];
  digest: string;
  endpoint: string;
  feature: string;
  model: string;
  profile: string;
  provider: string;
}

export interface AiImpact {
  blocked: string[];
  /**
   * Changes compares the target with the published revision From. To is the
   * revision a publication would create. RollbackRevision is the revision
   * whose settings a rollback restores.
   */
  changes: AiChange[];
  digest: string;
  disabled: string[];
  flows: AiFlow[];
  from: number;
  purge: string[];
  rebuild: string[];
  /**
   * Restores holds the settings a rollback would publish, so that a review
   * can show each value. It is not part of what the digest confirms twice:
   * the digest already covers these settings.
   */
  restores: AiSettings;
  rollback: boolean;
  rollbackRevision: number;
  to: number;
  version: number;
}

export interface AiJobCommand {
  action: string;
  key: string;
  version: number;
}

export interface AiJobProgress {
  failure: string;
  processed: number;
  remaining: number;
  retryAt: number;
  revision: number;
  status: string;
}

export interface AiLegacyRoute {
  alternative: boolean;
  available: boolean;
  batchSize: number;
  credential: string;
  crossModal: boolean;
  dimensions: number;
  feature: string;
  joint: boolean;
  minScore: number;
  model: string;
  origin: string;
  provider: string;
  queryPrefix: string;
  requestDimensions: boolean;
  source: string;
  vision: boolean;
}

export interface AiPrice {
  /** ImageTokens bounds one image with a long edge of at most 1,568 pixels. */
  imageTokens: number;
  inputPerMillion: number;
  outputPerMillion: number;
  request: number;
}

export interface AiProfile {
  batchSize: number;
  candidates: number;
  connection: string;
  crossModal: boolean;
  daily: number;
  dimensions: number;
  documentTask: string;
  /** Format selects a request format the provider offers for the operation. */
  format: string;
  id: string;
  joint: boolean;
  model: string;
  modelRevision: string;
  name: string;
  normalize: boolean;
  omitDimensions: boolean;
  operation: string;
  outputLimit: number;
  outputMode: string;
  queryPrefix: string;
  queryTask: string;
  reasoning: string;
  regions: number;
  reviewSelected: boolean;
  temperature: number;
  threshold: number;
  truncate: number;
  vision: boolean;
}

export interface AiProviderManifest {
  protocols: AiDescriptor[];
  providers: AiDescriptor[];
  version: number;
}

export interface AiRates {
  /**
   * Generation means a generated reply can cost extra, for reasoning,
   * tools or other output that is not metered here.
   */
  generation: boolean;
  /** ImageInput means image inputs cost extra, at a rate not metered here. */
  imageInput: boolean;
  /** ImageTokens bounds one image with a long edge of at most 1,568 pixels. */
  imageTokens: number;
  inputPerMillion: number;
  /** Opaque means the catalog lists a charge whose meaning is not known. */
  opaque: boolean;
  outputPerMillion: number;
  request: number;
}

export interface AiRefusal {
  code: string;
  field: string;
  params: Record<string, string>;
}

export interface AiRequirement {
  data: string[];
  feature: string;
  operations: string[];
  optional: string[];
  required: string[];
}

export interface AiSettings {
  approvals: Record<string, string>;
  assignments: Record<string, AiAssignment>;
  connections: AiConnection[];
  destinations: Record<string, string>;
  monthlyMicros: number;
  overrides: Record<string, Record<string, AiAnnotation>>;
  profiles: AiProfile[];
  /**
   * Reactivate is issued only by Apply after explicit approval. Maintenance
   * jobs may never inherit it from the active revision.
   */
  reactivate: string[];
  spaces: Record<string, AiSpace>;
  warningMicros: number;
}

export interface AiSetup {
  destinations: AiDestination[];
  local: boolean;
  manifest: AiProviderManifest;
  requirements: AiRequirement[];
  unavailable: string[];
}

export interface AiSpace {
  fingerprint: string;
  generation: number;
  legacyText: boolean;
}

export interface AiState {
  active: AiSettings;
  activeRevision: number;
  disabled: string[];
  draft: AiSettings;
  pendingRevision: number;
  previousRevision: number;
  previousUntil: number;
  version: number;
}

export interface AiUsage {
  attempts: number;
  costMicros: number;
  day: string;
  errors: number;
  estimatedMicros: number;
  feature: string;
  inputTokens: number;
  latencyMs: number;
  outputTokens: number;
  profile: string;
  reserved: number;
  retries: number;
  unknownCost: number;
  unsettled: number;
}

export interface AttachmentcatalogCategory {
  group: string;
  heading: string;
  id: string;
  label: string;
}

export interface AttachmentcatalogProfile {
  fields: Record<string, string>;
  id: string;
}

export interface AttachmentcatalogTarget {
  architecture: string;
  architectureOther: string;
  deviceIds: string[];
  deviceModel: string;
  hardwareRevision: string;
  os: string;
  osOther: string;
  osVersion: string;
  platform: string;
  platformOther: string;
}

export interface CablesAllocation {
  market?: number | null;
  purchase: number;
  /**
   * Whether these prices were recorded. A share of a recorded price is recorded
   * too, even when it comes to 0. Any other 0 is an unknown price. They are left
   * out when false, so that a confirmation from before them can be repeated.
   */
  purchaseKnown?: boolean | null;
  sold: number;
  soldKnown?: boolean | null;
}

export interface CablesCatalog {
  connectors: CablesConnector[];
  kinds: string[];
  methods: Record<string, string[]>;
  presets: Record<string, string[]>;
  properties: CablesProperty[];
  roles: string[];
  terminations: string[];
  version: number;
}

export interface CablesChannel {
  id?: string | null;
  inputRole: string;
  mapping: string;
  outputRole: string;
  signal: string;
}

export interface CablesConfiguration {
  id: string;
  label: string;
  tips: CablesTip[];
}

export interface CablesConnector {
  aliases: string[];
  key: string;
  label: string;
  mate: string;
  requirements: string;
  revision: number;
}

export interface CablesConverter {
  cutoffMv?: number | null;
  details: string;
  fuseMa?: number | null;
  inputMaxMv?: number | null;
  inputMinMv?: number | null;
  outputMv?: number | null;
}

export interface CablesCutPlan {
  currency: string;
  decimals: number;
  digest: string;
  output: CablesAllocation;
  remainingMm?: number | null;
  spool: CablesAllocation;
}

export interface CablesEndFilter {
  connector: string;
  role: string;
  subtype: string;
  termination: string;
}

export interface CablesEndpoint {
  connector: string;
  details: string;
  hostId?: string | null;
  id: string;
  label: string;
  photoId?: string | null;
  role: string;
  subtype: string;
  termination: string;
}

export interface CablesFinder {
  destination: CablesSocket;
  includeUnknown: boolean;
  inputMv?: number | null;
  intermediates: number;
  minimumMm: number;
  outputMv?: number | null;
  protocol: string;
  requiredItemId?: string | null;
  requirements: CablesRequirement[];
  signals: string[];
  source: CablesSocket;
}

export interface CablesInterval {
  lower: number;
  lowerInclusive: boolean;
  upper: number;
  upperInclusive: boolean;
}

export interface CablesMatch {
  assertions: string[];
  configurationId?: string | null;
  missing: string[];
  pathId?: string | null;
}

export interface CablesObservation {
  boolValue?: boolean | null;
  channelId?: string | null;
  configurationId?: string | null;
  endpointId?: string | null;
  keyValue?: string | null;
  members: string[];
  mode?: CablesVideoMode | null;
  notes: string;
  numberValue?: number | null;
  outcome: string;
  pathId?: string | null;
  property: string;
  range?: CablesInterval | null;
  replaces?: string | null;
  source: string;
  status: string;
  unit: string;
}

export interface CablesPath {
  channels: CablesChannel[];
  configurationId?: string | null;
  converter?: CablesConverter | null;
  direction: string;
  from: string;
  id: string;
  kind: string;
  lengthMm?: number | null;
  mapping: string;
  protocols: string[];
  to: string;
}

export interface CablesProfile {
  colors: string;
  configurations: CablesConfiguration[];
  construction: string;
  endpoints: CablesEndpoint[];
  environmentRating: string;
  jacket: string;
  kind: string;
  lengthEvidence: string;
  lengthMm?: number | null;
  paths: CablesPath[];
  reserved: boolean;
  shielding: string;
}

export interface CablesProperty {
  key: string;
  kind: string;
  label: string;
  revision: number;
  unit: string;
}

export interface CablesProposal {
  confidence: string;
  reasons: string[];
  segments: CablesSegment[];
}

export interface CablesRequirement {
  boolValue?: boolean | null;
  comparator: string;
  evidence: string;
  keyValue?: string | null;
  members: string[];
  mode?: CablesVideoMode | null;
  numberValue?: number | null;
  property: string;
  unit: string;
}

export interface CablesSegment {
  configuration?: CablesConfiguration | null;
  from: CablesEndpoint;
  id: string;
  lengthMm?: number | null;
  location: string;
  match: CablesMatch;
  name: string;
  to: CablesEndpoint;
}

export interface CablesSocket {
  connector: string;
  deviceId?: string | null;
  polarity: string;
  portId?: string | null;
  role: string;
  subtype: string;
  termination: string;
}

export interface CablesSuggestions {
  routes: CablesProposal[];
  truncated: boolean;
}

export interface CablesTip {
  interfaceId: string;
  itemId?: string | null;
  snapshot: string;
}

export interface CablesVideoMode {
  chroma: string;
  depthBits?: number | null;
  hdr: string;
  height: number;
  refreshMhz: number;
  width: number;
}

export interface CaptureCSVRow {
  date: Date | string;
  datePrecision: GarageDispositionPrecision;
  dispositionKind: GarageDispositionKind;
  kind: string;
  notes: string;
  number: number;
  order: number;
  problems: string[];
  proceedsMinor?: number | null;
  sourceId: string;
  title: string;
  unit: string;
  value: string;
}

export interface CatalogComponent {
  assembly: string;
  make: string;
  model: string;
  positions: string[];
}

export interface CatalogCondition {
  comparison: GarageServiceConditionComparison;
  signal: string;
  threshold: CatalogValue;
}

export interface CatalogFactSource {
  document: string;
  edition: string;
  evidence: string;
  fingerprint: string;
  locator: string;
  publisher: string;
  related: CatalogRelatedSource[];
  reviewedBy: string;
  reviewedOn: string;
  url: string;
}

export interface CatalogIdentity {
  basis: string;
  generation: string;
  kind: string;
  make: string;
  market: string;
  model: string;
  sourceUrl: string;
  year: number;
}

export interface CatalogIdentityPage {
  identities: CatalogIdentity[];
  nextOffset: number;
}

export interface CatalogLimit {
  calendar: CatalogValue[];
  dimension: GarageDimension;
  usage: CatalogValue[];
  variant: string;
}

export interface CatalogMatch {
  missing: string[];
  rule: CatalogRule;
}

export interface CatalogPowertrain {
  label: string;
  propulsion: string;
}

export interface CatalogRelatedSource {
  document: string;
  locator: string;
  publisher: string;
  url: string;
}

export interface CatalogRule {
  alternative: string;
  applies: CatalogScope;
  condition: CatalogCondition;
  effect: string;
  group: string;
  key: string;
  limits?: CatalogLimit[] | null;
  mode: string;
  notes: string[];
  operation: string;
  operationRevision: number;
  partialGroup: boolean;
  revision: number;
  sources: CatalogFactSource[];
}

export interface CatalogScope {
  component: CatalogComponent;
  confirm: Record<string, string>;
  duty: string;
  kind: string;
  make: string;
  market: string;
  model: string;
  powertrains: CatalogPowertrain[];
  profile: Record<string, string>;
  years: number[];
}

export interface CatalogSnapshot {
  answers: Record<string, string>;
  catalogHash: string;
  duty: string;
  rule: CatalogRule;
  schema: number;
  vehicle: CatalogVehicle;
  version: string;
}

export interface CatalogValue {
  amount: string;
  unit: string;
}

export interface CatalogVehicle {
  kind: string;
  make: string;
  market: string;
  model: string;
  profile: Record<string, string>;
  year: number;
}

export interface ConfigCaptureModel {
  model: string;
  provider: string;
  vision: boolean;
}

export interface CurrenciesCurrency {
  code: string;
  decimals: number;
  local: string;
  name: string;
  symbol: string;
}

export interface DocextractField {
  kind: string;
  page: number;
  uncertain: boolean;
  value: string;
}

export interface EnrichUndoReport {
  removedAttachments: number;
  restored: string[];
  skipped: EnrichUndoSkip[];
}

export interface EnrichUndoSkip {
  Field: string;
  Reason: string;
}

export interface EntAPIKey {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the APIKeyQuery when eager-loading is set.
   */
  edges: EntAPIKeyEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** LastUsedAt holds the value of the "last_used_at" field. */
  last_used_at: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntAPIKeyEdges {
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntAttachment {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** CustomCategoryID holds the value of the "custom_category_id" field. */
  custom_category_id: string;
  /** DateKind holds the value of the "date_kind" field. */
  date_kind: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /** DocumentDate holds the value of the "document_date" field. */
  document_date: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the AttachmentQuery when eager-loading is set.
   */
  edges: EntAttachmentEdges;
  /** Filename holds the value of the "filename" field. */
  filename: string;
  /** ID of the ent. */
  id: string;
  /** LegacyFilename holds the value of the "legacy_filename" field. */
  legacy_filename: string;
  /** Metadata holds the value of the "metadata" field. */
  metadata: string;
  /** MetadataVersion holds the value of the "metadata_version" field. */
  metadata_version: number;
  /** MimeType holds the value of the "mime_type" field. */
  mime_type: string;
  /** Path holds the value of the "path" field. */
  path: string;
  /** Primary holds the value of the "primary" field. */
  primary: boolean;
  /** Revision holds the value of the "revision" field. */
  revision: number;
  /** Sha256 holds the value of the "sha256" field. */
  sha256: string;
  /** Size holds the value of the "size" field. */
  size: number;
  /** Title holds the value of the "title" field. */
  title: string;
  /** TitleIsDefault holds the value of the "title_is_default" field. */
  title_is_default: boolean;
  /** Type holds the value of the "type" field. */
  type: AttachmentType;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** Version holds the value of the "version" field. */
  version: string;
}

export interface EntAttachmentCategory {
  /** Archived holds the value of the "archived" field. */
  archived: boolean;
  /** CatalogGroup holds the value of the "catalog_group" field. */
  catalog_group: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the AttachmentCategoryQuery when eager-loading is set.
   */
  edges: EntAttachmentCategoryEdges;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** NameKey holds the value of the "name_key" field. */
  name_key: string;
  /** Revision holds the value of the "revision" field. */
  revision: number;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntAttachmentCategoryEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
}

export interface EntAttachmentEdges {
  /** CustomCategory holds the value of the custom_category edge. */
  custom_category: EntAttachmentCategory;
  /** Entity holds the value of the entity edge. */
  entity: EntEntity;
  /** Thumbnail holds the value of the thumbnail edge. */
  thumbnail: EntAttachment;
}

export interface EntAuthRoles {
  /** AuthTokensRoles holds the value of the "auth_tokens_roles" field. */
  auth_tokens_roles: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the AuthRolesQuery when eager-loading is set.
   */
  edges: EntAuthRolesEdges;
  /** ID of the ent. */
  id: number;
  /** Role holds the value of the "role" field. */
  role: AuthrolesRole;
}

export interface EntAuthRolesEdges {
  /** Token holds the value of the token edge. */
  token: EntAuthTokens;
}

export interface EntAuthTokens {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the AuthTokensQuery when eager-loading is set.
   */
  edges: EntAuthTokensEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** Token holds the value of the "token" field. */
  token: number[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntAuthTokensEdges {
  /** Roles holds the value of the roles edge. */
  roles: EntAuthRoles[];
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntEntity {
  /** AiDescription holds the value of the "ai_description" field. */
  ai_description: string;
  /** Archived holds the value of the "archived" field. */
  archived: boolean;
  /** AssetID holds the value of the "asset_id" field. */
  asset_id: number;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityQuery when eager-loading is set.
   */
  edges: EntEntityEdges;
  /** EstimatedMarketValue holds the value of the "estimated_market_value" field. */
  estimated_market_value: number;
  /** EstimatedMarketValueDate holds the value of the "estimated_market_value_date" field. */
  estimated_market_value_date: Date | string;
  /** EstimatedMarketValueJustification holds the value of the "estimated_market_value_justification" field. */
  estimated_market_value_justification: string;
  /** GarageDispositionDate holds the value of the "garage_disposition_date" field. */
  garage_disposition_date: Date | string;
  /** GarageDispositionKind holds the value of the "garage_disposition_kind" field. */
  garage_disposition_kind: string;
  /** GarageDispositionNotes holds the value of the "garage_disposition_notes" field. */
  garage_disposition_notes: string;
  /** GarageDispositionPrecision holds the value of the "garage_disposition_precision" field. */
  garage_disposition_precision: string;
  /** GaragePurchasePriceKnown holds the value of the "garage_purchase_price_known" field. */
  garage_purchase_price_known: boolean;
  /** GarageSalePriceKnown holds the value of the "garage_sale_price_known" field. */
  garage_sale_price_known: boolean;
  /** ID of the ent. */
  id: string;
  /** ImportRef holds the value of the "import_ref" field. */
  import_ref: string;
  /** Insured holds the value of the "insured" field. */
  insured: boolean;
  /** LifetimeWarranty holds the value of the "lifetime_warranty" field. */
  lifetime_warranty: boolean;
  /** Manufacturer holds the value of the "manufacturer" field. */
  manufacturer: string;
  /** ModelNumber holds the value of the "model_number" field. */
  model_number: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Notes holds the value of the "notes" field. */
  notes: string;
  /** NotifyWarrantyExpiration holds the value of the "notify_warranty_expiration" field. */
  notify_warranty_expiration: boolean;
  /** ProductBarcode holds the value of the "product_barcode" field. */
  product_barcode: string;
  /** PurchaseDate holds the value of the "purchase_date" field. */
  purchase_date: Date | string;
  /** PurchaseFrom holds the value of the "purchase_from" field. */
  purchase_from: string;
  /** PurchasePrice holds the value of the "purchase_price" field. */
  purchase_price: number;
  /** Quantity holds the value of the "quantity" field. */
  quantity: number;
  /** SerialNumber holds the value of the "serial_number" field. */
  serial_number: string;
  /** SoldDate holds the value of the "sold_date" field. */
  sold_date: Date | string;
  /** SoldNotes holds the value of the "sold_notes" field. */
  sold_notes: string;
  /** SoldPrice holds the value of the "sold_price" field. */
  sold_price: number;
  /** SoldTo holds the value of the "sold_to" field. */
  sold_to: string;
  /** SyncChildEntityLocations holds the value of the "sync_child_entity_locations" field. */
  sync_child_entity_locations: boolean;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** WarrantyDetails holds the value of the "warranty_details" field. */
  warranty_details: string;
  /** WarrantyExpires holds the value of the "warranty_expires" field. */
  warranty_expires: string;
}

export interface EntEntityEdges {
  /** Attachments holds the value of the attachments edge. */
  attachments: EntAttachment[];
  /** Children holds the value of the children edge. */
  children: EntEntity[];
  /** EntityType holds the value of the entity_type edge. */
  entity_type: EntEntityType;
  /** Fields holds the value of the fields edge. */
  fields: EntEntityField[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Location holds the value of the location edge. */
  location: EntEntity;
  /** LocationEntities holds the value of the location_entities edge. */
  location_entities: EntEntity[];
  /** MaintenanceEntries holds the value of the maintenance_entries edge. */
  maintenance_entries: EntMaintenanceEntry[];
  /** Parent holds the value of the parent edge. */
  parent: EntEntity;
  /** Tag holds the value of the tag edge. */
  tag: EntTag[];
}

export interface EntEntityField {
  /** BooleanValue holds the value of the "boolean_value" field. */
  boolean_value: boolean;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityFieldQuery when eager-loading is set.
   */
  edges: EntEntityFieldEdges;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** NumberValue holds the value of the "number_value" field. */
  number_value: number;
  /** TextValue holds the value of the "text_value" field. */
  text_value: string;
  /** TimeValue holds the value of the "time_value" field. */
  time_value: string;
  /** Type holds the value of the "type" field. */
  type: EntityfieldType;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntEntityFieldEdges {
  /** Entity holds the value of the entity edge. */
  entity: EntEntity;
}

export interface EntEntityTemplate {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Default description for items created from this template */
  default_description: string;
  /** DefaultInsured holds the value of the "default_insured" field. */
  default_insured: boolean;
  /** DefaultLifetimeWarranty holds the value of the "default_lifetime_warranty" field. */
  default_lifetime_warranty: boolean;
  /** DefaultManufacturer holds the value of the "default_manufacturer" field. */
  default_manufacturer: string;
  /** Default model number for items created from this template */
  default_model_number: string;
  /** Default name template for items (can use placeholders) */
  default_name: string;
  /** DefaultQuantity holds the value of the "default_quantity" field. */
  default_quantity: number;
  /** Default tag IDs for items created from this template */
  default_tag_ids: string[];
  /** DefaultWarrantyDetails holds the value of the "default_warranty_details" field. */
  default_warranty_details: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityTemplateQuery when eager-loading is set.
   */
  edges: EntEntityTemplateEdges;
  /** ID of the ent. */
  id: string;
  /** Whether to include purchase fields in items created from this template */
  include_purchase_fields: boolean;
  /** Whether to include sold fields in items created from this template */
  include_sold_fields: boolean;
  /** Whether to include warranty fields in items created from this template */
  include_warranty_fields: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Notes holds the value of the "notes" field. */
  notes: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntEntityTemplateEdges {
  /** Fields holds the value of the fields edge. */
  fields: EntTemplateField[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Location holds the value of the location edge. */
  location: EntEntity;
}

export interface EntEntityType {
  /** Color holds the value of the "color" field. */
  color: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityTypeQuery when eager-loading is set.
   */
  edges: EntEntityTypeEdges;
  /** Icon holds the value of the "icon" field. */
  icon: string;
  /** ID of the ent. */
  id: string;
  /** IsLocation holds the value of the "is_location" field. */
  is_location: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntEntityTypeEdges {
  /** DefaultTemplate holds the value of the default_template edge. */
  default_template: EntEntityTemplate;
  /** Entities holds the value of the entities edge. */
  entities: EntEntity[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
}

export interface EntExport {
  /** ArtifactPath holds the value of the "artifact_path" field. */
  artifact_path: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the ExportQuery when eager-loading is set.
   */
  edges: EntExportEdges;
  /** Error holds the value of the "error" field. */
  error: string;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** ID of the ent. */
  id: string;
  /** Kind holds the value of the "kind" field. */
  kind: ExportKind;
  /** Progress holds the value of the "progress" field. */
  progress: number;
  /** SizeBytes holds the value of the "size_bytes" field. */
  size_bytes: number;
  /** Status holds the value of the "status" field. */
  status: ExportStatus;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntExportEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
}

export interface EntFederatedCredential {
  /** Audience holds the value of the "audience" field. */
  audience: string;
  /** ClaimConditions holds the value of the "claim_conditions" field. */
  claim_conditions: Record<string, string>;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the FederatedCredentialQuery when eager-loading is set.
   */
  edges: EntFederatedCredentialEdges;
  /** ID of the ent. */
  id: string;
  /** Issuer holds the value of the "issuer" field. */
  issuer: string;
  /** LastUsedAt holds the value of the "last_used_at" field. */
  last_used_at: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Subject holds the value of the "subject" field. */
  subject: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntFederatedCredentialEdges {
  /** Tokens holds the value of the tokens edge. */
  tokens: EntFederatedToken[];
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntFederatedToken {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** CredentialID holds the value of the "credential_id" field. */
  credential_id: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the FederatedTokenQuery when eager-loading is set.
   */
  edges: EntFederatedTokenEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntFederatedTokenEdges {
  /** Credential holds the value of the credential edge. */
  credential: EntFederatedCredential;
}

export interface EntGroup {
  /** ContactDetails holds the value of the "contact_details" field. */
  contact_details: string;
  /** ContactMessage holds the value of the "contact_message" field. */
  contact_message: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Currency holds the value of the "currency" field. */
  currency: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the GroupQuery when eager-loading is set.
   */
  edges: EntGroupEdges;
  /** GarageEffectsPaused holds the value of the "garage_effects_paused" field. */
  garage_effects_paused: boolean;
  /** GarageEnabled holds the value of the "garage_enabled" field. */
  garage_enabled: boolean;
  /** GarageTimeZone holds the value of the "garage_time_zone" field. */
  garage_time_zone: string;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntGroupEdges {
  /** Entities holds the value of the entities edge. */
  entities: EntEntity[];
  /** EntityTemplates holds the value of the entity_templates edge. */
  entity_templates: EntEntityTemplate[];
  /** EntityTypes holds the value of the entity_types edge. */
  entity_types: EntEntityType[];
  /** Exports holds the value of the exports edge. */
  exports: EntExport[];
  /** InvitationTokens holds the value of the invitation_tokens edge. */
  invitation_tokens: EntGroupInvitationToken[];
  /** LabelTemplates holds the value of the label_templates edge. */
  label_templates: EntLabelTemplate[];
  /** Notifiers holds the value of the notifiers edge. */
  notifiers: EntNotifier[];
  /** Tags holds the value of the tags edge. */
  tags: EntTag[];
  /** UserGroups holds the value of the user_groups edge. */
  user_groups: EntUserGroup[];
  /** Users holds the value of the users edge. */
  users: EntUser[];
  /** ValueSnapshots holds the value of the value_snapshots edge. */
  value_snapshots: EntValueSnapshot[];
}

export interface EntGroupInvitationToken {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the GroupInvitationTokenQuery when eager-loading is set.
   */
  edges: EntGroupInvitationTokenEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** Token holds the value of the "token" field. */
  token: number[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** Uses holds the value of the "uses" field. */
  uses: number;
}

export interface EntGroupInvitationTokenEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
}

export interface EntLabelTemplate {
  /** Fabric.js compatible canvas JSON */
  canvas_data: Record<string, any>;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /** Output DPI for rendering */
  dpi: number;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the LabelTemplateQuery when eager-loading is set.
   */
  edges: EntLabelTemplateEdges;
  /** Label height in mm */
  height: number;
  /** ID of the ent. */
  id: string;
  /** Whether template is shared with group */
  is_shared: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Horizontal print offset in mm; positive moves labels right */
  offset_x: number;
  /** Vertical print offset in mm; positive moves labels down */
  offset_y: number;
  /** Output format: png, pdf */
  output_format: string;
  /** User who created this template */
  owner_id: string;
  /** Preset size key like 'brother_dk2205' */
  preset: string;
  /** Custom sheet layout (page size, grid, margins, gaps in mm); overrides the preset's */
  sheet_layout: LabelmakerSheetLayout;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** Label width in mm */
  width: number;
}

export interface EntLabelTemplateEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Owner holds the value of the owner edge. */
  owner: EntUser;
}

export interface EntMaintenanceEntry {
  /** ActualCost holds the value of the "actual_cost" field. */
  actual_cost: number;
  /** Cost holds the value of the "cost" field. */
  cost: number;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Date holds the value of the "date" field. */
  date: Date | string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the MaintenanceEntryQuery when eager-loading is set.
   */
  edges: EntMaintenanceEntryEdges;
  /** EntityID holds the value of the "entity_id" field. */
  entity_id: string;
  /** EstimatedCost holds the value of the "estimated_cost" field. */
  estimated_cost: number;
  /** ID of the ent. */
  id: string;
  /** LegacyCostStatus holds the value of the "legacy_cost_status" field. */
  legacy_cost_status: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** ScheduledDate holds the value of the "scheduled_date" field. */
  scheduled_date: Date | string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntMaintenanceEntryEdges {
  /** Entity holds the value of the entity edge. */
  entity: EntEntity;
}

export interface EntNotifier {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the NotifierQuery when eager-loading is set.
   */
  edges: EntNotifierEdges;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** ID of the ent. */
  id: string;
  /** IsActive holds the value of the "is_active" field. */
  is_active: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntNotifierEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntPasskeyChallenge {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the PasskeyChallengeQuery when eager-loading is set.
   */
  edges: EntPasskeyChallengeEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** Purpose holds the value of the "purpose" field. */
  purpose: PasskeychallengePurpose;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntPasskeyChallengeEdges {
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntPasskeyCredential {
  /** Aaguid holds the value of the "aaguid" field. */
  aaguid: number[];
  /** Attachment holds the value of the "attachment" field. */
  attachment: string;
  /** AttestationType holds the value of the "attestation_type" field. */
  attestation_type: string;
  /** BackupEligible holds the value of the "backup_eligible" field. */
  backup_eligible: boolean;
  /** BackupState holds the value of the "backup_state" field. */
  backup_state: boolean;
  /** CloneWarning holds the value of the "clone_warning" field. */
  clone_warning: boolean;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the PasskeyCredentialQuery when eager-loading is set.
   */
  edges: EntPasskeyCredentialEdges;
  /** ID of the ent. */
  id: string;
  /** LastUsedAt holds the value of the "last_used_at" field. */
  last_used_at: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** SignCount holds the value of the "sign_count" field. */
  sign_count: number;
  /** Transports holds the value of the "transports" field. */
  transports: string[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
  /** UserPresent holds the value of the "user_present" field. */
  user_present: boolean;
  /** UserVerified holds the value of the "user_verified" field. */
  user_verified: boolean;
}

export interface EntPasskeyCredentialEdges {
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntPasswordResetTokens {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the PasswordResetTokensQuery when eager-loading is set.
   */
  edges: EntPasswordResetTokensEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** Token holds the value of the "token" field. */
  token: number[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UsedAt holds the value of the "used_at" field. */
  used_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntPasswordResetTokensEdges {
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntTag {
  /** Color holds the value of the "color" field. */
  color: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the TagQuery when eager-loading is set.
   */
  edges: EntTagEdges;
  /** Icon holds the value of the "icon" field. */
  icon: string;
  /** ID of the ent. */
  id: string;
  /** IsVehicle holds the value of the "is_vehicle" field. */
  is_vehicle: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntTagEdges {
  /** Children holds the value of the children edge. */
  children: EntTag[];
  /** Entities holds the value of the entities edge. */
  entities: EntEntity[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Parent holds the value of the parent edge. */
  parent: EntTag;
}

export interface EntTemplateField {
  /** BooleanValue holds the value of the "boolean_value" field. */
  boolean_value: boolean;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the TemplateFieldQuery when eager-loading is set.
   */
  edges: EntTemplateFieldEdges;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** NumberValue holds the value of the "number_value" field. */
  number_value: number;
  /** TextValue holds the value of the "text_value" field. */
  text_value: string;
  /** TimeValue holds the value of the "time_value" field. */
  time_value: string;
  /** Type holds the value of the "type" field. */
  type: TemplatefieldType;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntTemplateFieldEdges {
  /** EntityTemplate holds the value of the entity_template edge. */
  entity_template: EntEntityTemplate;
}

export interface EntUser {
  /** ActivatedOn holds the value of the "activated_on" field. */
  activated_on: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** DefaultGroupID holds the value of the "default_group_id" field. */
  default_group_id: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the UserQuery when eager-loading is set.
   */
  edges: EntUserEdges;
  /** Email holds the value of the "email" field. */
  email: string;
  /** ID of the ent. */
  id: string;
  /** IsSuperuser holds the value of the "is_superuser" field. */
  is_superuser: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** OidcIssuer holds the value of the "oidc_issuer" field. */
  oidc_issuer: string;
  /** OidcSubject holds the value of the "oidc_subject" field. */
  oidc_subject: string;
  /** Settings holds the value of the "settings" field. */
  settings: Record<string, any>;
  /** Superuser holds the value of the "superuser" field. */
  superuser: boolean;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntUserEdges {
  /** APIKeys holds the value of the api_keys edge. */
  api_keys: EntAPIKey[];
  /** AuthTokens holds the value of the auth_tokens edge. */
  auth_tokens: EntAuthTokens[];
  /** FederatedCredentials holds the value of the federated_credentials edge. */
  federated_credentials: EntFederatedCredential[];
  /** Groups holds the value of the groups edge. */
  groups: EntGroup[];
  /** LabelTemplates holds the value of the label_templates edge. */
  label_templates: EntLabelTemplate[];
  /** Notifiers holds the value of the notifiers edge. */
  notifiers: EntNotifier[];
  /** PasskeyChallenges holds the value of the passkey_challenges edge. */
  passkey_challenges: EntPasskeyChallenge[];
  /** PasskeyCredentials holds the value of the passkey_credentials edge. */
  passkey_credentials: EntPasskeyCredential[];
  /** PasswordResetTokens holds the value of the password_reset_tokens edge. */
  password_reset_tokens: EntPasswordResetTokens[];
  /** UserGroups holds the value of the user_groups edge. */
  user_groups: EntUserGroup[];
}

export interface EntUserGroup {
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the UserGroupQuery when eager-loading is set.
   */
  edges: EntUserGroupEdges;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** Role holds the value of the "role" field. */
  role: UsergroupRole;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntUserGroupEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntValueSnapshot {
  /** Automatic holds the value of the "automatic" field. */
  automatic: boolean;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Date holds the value of the "date" field. */
  date: Date | string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the ValueSnapshotQuery when eager-loading is set.
   */
  edges: EntValueSnapshotEdges;
  /** Estimated holds the value of the "estimated" field. */
  estimated: number;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** Household holds the value of the "household" field. */
  household: number;
  /** ID of the ent. */
  id: string;
  /** IncludesPurchasePrices holds the value of the "includes_purchase_prices" field. */
  includes_purchase_prices: boolean;
  /** ItemCount holds the value of the "item_count" field. */
  item_count: number;
  /** Total holds the value of the "total" field. */
  total: number;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntValueSnapshotEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
}

export interface GarageBuyerFile {
  name: string;
  printPath: string;
}

export interface GarageBuyerHistory {
  entries: GarageBuyerHistoryEntry[];
  files: GarageBuyerFile[];
  from: string;
  previewToken: string;
  redacted: string[];
  to: string;
  vehicle: GarageBuyerVehicle;
}

export interface GarageBuyerHistoryEntry {
  date: Date | string;
  dateTo: string;
  kind: string;
  notes: string;
  operations: string[];
  provenance: string;
  provider: string;
  reading: string;
  title: string;
}

export interface GarageBuyerHistorySelection {
  attachmentIds?: string[] | null;
  build: boolean;
  from: string;
  identifiers: boolean;
  identity: boolean;
  privateNotes: boolean;
  provenance: boolean;
  provider: boolean;
  reading: boolean;
  retainedParts: boolean;
  titles: boolean;
  to: string;
}

export interface GarageBuyerVehicle {
  frame: string;
  make: string;
  model: string;
  modelYear?: number | null;
  serial: string;
  vin: string;
}

export interface GarageConnectorDiagnostics {
  codes: string[];
  observedAt: string;
}

export interface GarageConnectorReading {
  observedAt: string;
  unit: string;
  value: string;
}

export interface GarageCostAmount {
  amountMinor: number;
  currency: string;
  currencyExponent: number;
}

export interface GarageCostEvent {
  converted: GarageCostPortion[];
  credit: boolean;
  date: Date | string;
  dateTo: string;
  itemId: string;
  legacyOmitted: boolean;
  portions: GarageCostPortion[];
  projectId?: string | null;
  source: GarageCostSource;
  sourceId: string;
  title: string;
  visitId?: string | null;
}

export interface GarageCostPeriod {
  from: string;
  to: string;
}

export interface GarageCostPortion {
  amount?: GarageCostAmount | null;
  category: GarageCostCategory;
}

export interface GarageCostTotals {
  amounts: GarageCurrencyTotal[];
  dateGaps: number;
  legacyOmissions: number;
  missingAmounts: number;
}

export interface GarageCounterTransition {
  capacity?: string | null;
  kind: GarageTransitionKind;
  newStart?: string | null;
  priorFinal?: string | null;
  /**
   * The quantities above use Unit. It remains fixed if the opening reading
   * is later corrected to use a different unit.
   */
  unit: string;
}

export interface GarageCurrencyTotal {
  amount: string;
  currency: string;
}

export interface GarageDisposition {
  date: Date | string;
  kind: GarageDispositionKind;
  notes: string;
  precision: GarageDispositionPrecision;
  proceeds?: GarageCostAmount | null;
}

export interface GarageDispositionFields {
  date: Date | string;
  kind: GarageDispositionKind;
  notes: string;
  precision: GarageDispositionPrecision;
}

export interface GarageEnergyCost {
  currency: string;
  perKm?: string | null;
  perMile?: string | null;
  total: string;
}

export interface GarageEnergyInterval {
  basis?: GarageEnergyBasis | null;
  costs: GarageEnergyCost[];
  distanceKm?: string | null;
  distanceMi?: string | null;
  endDay: string;
  endId: string;
  gap?: string | null;
  kWh?: string | null;
  kWhPer100Km?: string | null;
  kWhPer100Mi?: string | null;
  liters?: string | null;
  litersPer100Km?: string | null;
  missingPriceCount: number;
  mpgImperial?: string | null;
  mpgUs?: string | null;
  startDay: string;
  startId: string;
  usageEstimated: boolean;
}

export interface GarageEnergyTrend {
  contextEstimated: boolean;
  costs: GarageEnergyCost[];
  earlierIntervals: number;
  intervals: GarageEnergyInterval[];
  missingPriceCount: number;
  stream: GarageEnergyStream;
}

export interface GarageInspectionAnswer {
  outcome: string;
  value: string;
}

export interface GarageInspectionCheck {
  method: string;
  name: string;
  unit: string;
}

export interface GarageMeterUnit {
  dimension: GarageDimension;
  key: string;
}

export interface GarageMountedUsageStoragePeriod {
  end: GarageUsagePoint;
  start: GarageUsagePoint;
}

export interface GarageOperationDefinition {
  action: string;
  category: string;
  component: string;
  effect: string;
  fields: GarageServiceField[];
  key: string;
  kinds?: string[] | null;
  label: string;
  positions?: string[] | null;
  revision: number;
}

export interface GarageOwnershipLifecycleCost {
  basis: string;
  depreciation?: GarageCurrencyTotal | null;
  ownership: GarageCurrencyTotal[];
  partial: boolean;
}

export interface GarageReceiptDetail {
  action: string;
  amountPolicy: string;
  category: string;
  component: string;
  effect: string;
  fields: GarageServiceField[];
  invoiceWide: boolean;
  key: string;
  kinds?: string[] | null;
  label: string;
  positions?: string[] | null;
  revision: number;
  treatment: string;
}

export interface GarageServiceAnswer {
  unit?: string | null;
  value: string;
}

export interface GarageServiceBaselineSource {
  displayLabel?: string | null;
  kind: string;
  label: string;
  labelVariant?: string | null;
  recordId: string;
  title: string;
}

export interface GarageServiceCalendarProgress {
  due: GarageServiceDateRange;
  elapsedDays: GarageServiceDayRange;
  reason: string;
  remainingDays: GarageServiceDayRange;
  state: GarageScheduleState;
}

export interface GarageServiceConditionObservation {
  afterService: boolean;
  at: GarageServicePoint;
  id: string;
  indicatedDue: boolean;
  method: string;
  signal: string;
  source: string;
  target: GarageServiceTarget;
  unit: string;
  value: string;
  verified: boolean;
  wheelMeasurementId?: string | null;
  wheelVisitId?: string | null;
}

export interface GarageServiceCost {
  conversionSource?: string | null;
  converted?: GarageCostAmount | null;
  costKind: string;
  currency?: string | null;
  payer: string;
  totalMinor?: number | null;
}

export interface GarageServiceDateRange {
  earliest: string;
  latest: string;
}

export interface GarageServiceDayRange {
  maximum: number;
  minimum: number;
}

export interface GarageServiceField {
  choices?: string[] | null;
  id: string;
  label: string;
  required?: boolean | null;
  type: string;
  units?: string[] | null;
}

export interface GarageServiceOccurrenceDecision {
  kind: GarageServiceDecisionKind;
  occurrence: GarageServiceOccurrenceKey;
  reason: string;
  untilDate: string;
  /**
   * UntilUsage is a normalized observed meter total with the specified
   * continuity, independent of the rule's elapsed usage or any projection.
   */
  untilUsage?: GarageServiceSnoozeUsage | null;
}

export interface GarageServiceOccurrenceKey {
  anchorId: string;
  contextId: string;
  phase: string;
  revisionId: string;
  session: number;
  slot: number;
}

export interface GarageServicePlanProgress {
  applicabilityReview: boolean;
  baseline: GarageServiceDateRange;
  baselineId: string;
  baselineSource?: GarageServiceBaselineSource | null;
  calendar: GarageServiceCalendarProgress;
  checklistLinkId: string;
  completionId: string;
  completionToday?: string | null;
  condition: GarageServiceConditionObservation;
  conditionAgeDays: GarageServiceDayRange;
  conditionThreshold: string;
  conditionUnit: string;
  decision: GarageServiceOccurrenceDecision;
  missed: GarageServiceSlotRange[];
  occurrence: GarageServiceOccurrenceKey;
  planId: string;
  planName: string;
  reasons: string[];
  ruleId: string;
  ruleName: string;
  skipped: GarageServiceOccurrenceKey[];
  state: GarageScheduleState;
  suppression: string;
  target: GarageServiceTarget;
  unresolved: boolean;
  usage: GarageServiceUsageProgress;
  window: GarageServiceDateRange;
}

export interface GarageServicePoint {
  dates: GarageServiceDateRange;
  localTime: string;
  order: number;
  orderMeterId: string;
  visitId: string;
}

export interface GarageServiceSlotRange {
  first: number;
  last: number;
}

export interface GarageServiceSnoozeUsage {
  continuity: number;
  meterId: string;
  quantity: string;
}

export interface GarageServiceTarget {
  effect: string;
  operation: string;
  roleId: string;
}

export interface GarageServiceUpcomingGroup {
  actionable: boolean;
  contextId: string;
  earliestDue: string;
  phase: string;
  reasons: GarageServicePlanProgress[];
  session: number;
  state: GarageScheduleState;
  target: GarageServiceTarget;
}

export interface GarageServiceUsageProgress {
  consumptionPercent: string;
  elapsed: string;
  lowerBound: boolean;
  measured: string;
  measuredAt: string;
  measurementAgeDays: number;
  projectedDueDate: string;
  reason: string;
  remaining: string;
  state: GarageScheduleState;
  threshold: string;
  unit: string;
}

export interface GarageUsageForecast {
  annualUse: string;
  asOf: string;
  baselineDate: string;
  basis: string;
  estimatedKnown: string;
  unit: string;
}

export interface GarageUsageObservation {
  at: GarageUsagePoint;
  rawValue: string;
  transition?: GarageCounterTransition | null;
  tripStart?: GarageUsagePoint | null;
  unit: string;
}

export interface GarageUsagePoint {
  date: Date | string;
  order: number;
  time?: string | null;
}

export interface GarageVehicleCapabilities {
  battery: string;
  distanceUnit: string;
  finalDrive: string;
  identifierFormat: string;
  propulsion: string;
  registration: boolean;
  ridingHours: boolean;
  suspension: string;
  wheelLayout: string;
}

export interface GarageVehicleDefinitions {
  kinds: GarageVehicleKind[];
  options: GarageVehicleOptions;
}

export interface GarageVehicleKind {
  defaults: GarageVehicleCapabilities;
  key: string;
  name: string;
  version: number;
}

export interface GarageVehicleOptions {
  batteries: string[];
  distanceUnits: string[];
  finalDrives: string[];
  identifierFormats: string[];
  propulsions: string[];
  suspensions: string[];
  wheelLayouts: GarageWheelLayout[];
}

export interface GarageWarrantyStatus {
  expiresOn: string;
  knownUsage: string;
  measuredThrough: string;
  reasons: string[];
  state: string;
  usageComplete: boolean;
}

export interface GarageWheelLayout {
  key: string;
  positions: string[];
}

export interface InboxAction {
  href: string;
  id: string;
  /** "answer" | "open" | "rerun" | "dismiss" | "complete" | "snooze" | "discard" */
  kind: string;
  /** i18n key */
  label: string;
}

export interface InboxEntry {
  /** one to five */
  actions: InboxAction[];
  at: string;
  detail: string;
  evidence: InboxEvidence[];
  /** opaque source-qualified ID */
  id: string;
  itemId: string;
  itemName: string;
  requiresNote: boolean;
  source: string;
  statement: string;
}

export interface InboxEvidence {
  attachmentId: string;
  label: string;
  url: string;
}

export interface LabelmakerBarcodeFormatInfo {
  /** What kind of content this format supports */
  contentType: LabelmakerContentType;
  description: string;
  format: LabelmakerBarcodeFormat;
  is2D: boolean;
  /** 0 means variable/unlimited */
  maxLength: number;
  name: string;
}

export interface LabelmakerLabelPreset {
  brand: string;
  /** Whether this is continuous tape */
  continuous: boolean;
  description: string;
  /** Height in mm */
  height: number;
  key: string;
  name: string;
  /**
   * Sheet layout information (for Avery-style sheet labels)
   * If SheetLayout is set, labels are arranged on a printable sheet
   */
  sheetLayout: LabelmakerSheetLayout;
  /**
   * TapeMM is the cassette width for tape presets, where Height is the
   * printable height and Width the minimum label length. Zero otherwise.
   */
  tapeMm: number;
  /** Whether this supports two-color printing (black/red) */
  twoColor: boolean;
  /** Width in mm */
  width: number;
}

export interface LabelmakerSheetLayout {
  /**
   * Number of labels across
   * @min 1
   * @max 50
   */
  columns: number;
  /**
   * Horizontal gap between labels in mm
   * @min 0
   * @max 500
   */
  gutterH: number;
  /**
   * Vertical gap between labels in mm
   * @min 0
   * @max 500
   */
  gutterV: number;
  /**
   * Left margin in mm
   * @min 0
   * @max 500
   */
  marginLeft: number;
  /**
   * Top margin in mm
   * @min 0
   * @max 500
   */
  marginTop: number;
  /**
   * Sheet height in mm (e.g., 279.4 for Letter, 297 for A4)
   * @max 1000
   */
  pageHeight: number;
  /**
   * Sheet width in mm (e.g., 215.9 for Letter, 210 for A4)
   * @max 1000
   */
  pageWidth: number;
  /**
   * Number of labels down
   * @min 1
   * @max 100
   */
  rows: number;
}

export interface APIKeyCreate {
  cableScope: "none" | "read" | "write";
  expiresAt?: Date | string | null;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
}

export interface APIKeyCreatedOut {
  cableScope: string;
  createdAt: Date | string;
  expiresAt?: Date | string | null;
  id: string;
  lastUsedAt?: string | null;
  name: string;
  token: string;
  userId: string;
}

export interface APIKeyOut {
  cableScope: string;
  createdAt: Date | string;
  expiresAt?: Date | string | null;
  id: string;
  lastUsedAt?: string | null;
  name: string;
  userId: string;
}

export interface Actor {
  /** enrichment only */
  attemptId: string;
  /** "user" | "api_key" | "enrichment" | "system" */
  kind: string;
  /**
   * Label is the display name captured when the change is written: the
   * user's name, or the API key's name.
   */
  label: string;
  /** "web" | "api" | "mcp" | "enrichment" | "system" */
  origin: string;
  /** enrichment only */
  runId: string;
  /** UserID is zero for system. */
  userId: string;
}

export interface AnnualOwnershipCost {
  totals: GarageCostTotals;
  year: number;
}

export interface AnswerInput {
  choice: string;
  note: string;
}

export interface AppointmentPerformedWork {
  expectedLink?: string | null;
  lineIndex: number;
  targetId: string;
}

export interface AttachmentCategoryEdit {
  expectedRevision: number;
  group: string;
  name: string;
}

export interface AttachmentCategoryView {
  archived: boolean;
  group: string;
  id: string;
  name: string;
  revision: number;
}

export interface AttachmentConflict {
  fields: string[];
  id: string;
  revision: number;
}

export interface AttachmentDetails {
  createdAt: Date | string;
  customCategoryId?: string | null;
  customCategoryName?: string | null;
  date: string;
  dateKind: string;
  description: string;
  filename?: string | null;
  id: string;
  legacyFilename?: string | null;
  metadata: Record<string, any>;
  metadataVersion: number;
  mimeType: string;
  path: string;
  primary: boolean;
  revision: number;
  sha256?: string | null;
  size?: number | null;
  targets: AttachmentcatalogTarget[];
  thumbnail: EntAttachment;
  title: string;
  titleIsDefault: boolean;
  type: string;
  updatedAt: Date | string;
  version: string;
}

export interface AttachmentEdit {
  customCategoryId?: string | null;
  date?: Date | string | null;
  dateKind?: string | null;
  description?: string | null;
  expectedRevision: number;
  metadata?: object | null;
  primary: boolean;
  targets?: object[] | null;
  title?: string | null;
  type?: string | null;
  version?: string | null;
}

export interface AttachmentPreferences {
  favorites: string[];
  hidden: string[];
  revision: number;
}

export interface AttachmentReplacementResult {
  attachment: AttachmentDetails;
  clearedFields: string[];
  replacedId: string;
}

export interface AttachmentSearchHit {
  createdAt: Date | string;
  customCategoryId?: string | null;
  customCategoryName?: string | null;
  entityId: string;
  filename?: string | null;
  id: string;
  isLocation: boolean;
  legacyFilename?: string | null;
  mimeType: string;
  path: string;
  primary: boolean;
  revision: number;
  size?: number | null;
  thumbnail: EntAttachment;
  title: string;
  type: string;
  updatedAt: Date | string;
}

export interface AttachmentSearchResult {
  categories: Record<string, number>;
  items: AttachmentSearchHit[];
  total: number;
}

export interface AttachmentSuggestion {
  category: string;
  confidence: string;
  evidence: string;
  reason: string;
}

export interface AttachmentSuggestionInput {
  entityId: string;
  filename: string;
  mimeType: string;
}

export interface AttachmentUploadOutcome {
  attachmentId: string;
  deduplicated: boolean;
  differences: string[];
  originalFilenameUnknown: boolean;
  sha256: string;
}

export interface BarcodeProduct {
  barcode: string;
  fields?: EntityFieldData[] | null;
  imageBase64: string;
  imageURL: string;
  item: EntityCreate;
  manufacturer: string;
  /** Identifications */
  modelNumber: string;
  /** Extras */
  notes: string;
  search_engine_name: string;
}

export interface BookingTarget {
  appointmentId: string;
  occurrence: GarageServiceOccurrenceKey;
}

export interface CableBatch {
  citation: string;
  claims: CablesObservation[];
  confirm?: CableBatchPlan | null;
  keep: number;
  physicalCount: number;
  profile: CablesProfile;
  /** @maxLength 128 */
  requestKey: string;
  split: boolean;
  units: CableUnit[];
}

export interface CableBatchPlan {
  currency: string;
  decimals: number;
  digest: string;
  rows: CableBatchRow[];
  sourceVersion: string;
}

export interface CableBatchRow {
  amount: CablesAllocation;
  asset: number;
  id: string;
}

export interface CableConnection {
  configurationId?: string | null;
  connectedAt: string;
  disconnectedAt?: string | null;
  endpointId?: string | null;
  id: string;
  portId?: string | null;
  revision: number;
  snapshot: string;
}

export interface CableConnections {
  links: CableConnection[];
  ports: DevicePort[];
}

export interface CableCounts {
  candidates: number;
  installed: number;
  profiles: number;
  recentFailures: number;
  untested: number;
}

export interface CableCut {
  confirm?: CablesCutPlan | null;
  expectedRevision: number;
  leadId: string;
  lengthMm: number;
  name: string;
  /** @maxLength 128 */
  requestKey: string;
  reverseId?: string | null;
  shareBps?: number | null;
  source: string;
  wasteMm: number;
}

export interface CableDefinitionInput {
  category: string;
  expectedRevision: number;
  key: string;
  label: string;
  mate: string;
  /** @maxLength 128 */
  requestKey: string;
  requirements: string;
  unit: string;
  valueKind: string;
}

export interface CableDeletion {
  confirmation: string;
  connections: string[];
}

export interface CableDetail {
  definitionVersion: number;
  entityId: string;
  id: string;
  overview?: CableOverview | null;
  profile: CablesProfile;
  revision: number;
}

export interface CableHistory {
  results: CableResult[];
  revision: number;
}

export interface CableMeasurement {
  correctsId?: string | null;
  expectedRevision: number;
  remainingMm?: number | null;
  /** @maxLength 128 */
  requestKey: string;
  restock: boolean;
  /** @maxLength 255 */
  source: string;
}

export interface CableOverview {
  current: CableResult[];
  installed: string[];
  remainingMm?: number | null;
  snapshot: string;
}

export interface CablePage {
  applied: CableQuery;
  items: CableRow[];
  ranked: boolean;
  total: number;
}

export interface CableQuery {
  asset: number;
  availability: string;
  construction: string;
  directional: boolean;
  from: CablesEndFilter;
  includeArchived: boolean;
  includeSold: boolean;
  includeUnknown: boolean;
  kind: string;
  limit: number;
  locationId?: string | null;
  maximumMm?: number | null;
  minimumMm?: number | null;
  offset: number;
  pathKind: string;
  protocol: string;
  rankText: string;
  remainingMm?: number | null;
  requireTip: boolean;
  requirements: CablesRequirement[];
  signals: string[];
  sort: string;
  stock: boolean;
  subtree: boolean;
  text: string;
  to: CablesEndFilter;
}

export interface CableResult {
  attachmentId?: string | null;
  boolValue?: boolean | null;
  channelId?: string | null;
  citation: string;
  conditions: string;
  configurationId?: string | null;
  conflict: boolean;
  corrected: boolean;
  correctsId?: string | null;
  current: boolean;
  endpointId?: string | null;
  id: string;
  keyValue?: string | null;
  members: string[];
  method: string;
  mode?: CablesVideoMode | null;
  needsRetest: boolean;
  notes: string;
  numberValue?: number | null;
  observedAt: string;
  operator: string;
  outcome: string;
  pathId?: string | null;
  property: string;
  range?: CablesInterval | null;
  rawText: string;
  replaces?: string | null;
  runId?: string | null;
  setup: string;
  source: string;
  status: string;
  supersedesId?: string | null;
  tester: string;
  testerId?: string | null;
  unit: string;
  verified: boolean;
}

export interface CableRow {
  configuration?: CablesConfiguration | null;
  endpoints: CablesEndpoint[];
  evidence: CableResult[];
  installed: boolean;
  item: EntitySummary;
  kind: string;
  lastTest?: string | null;
  lengthMm?: number | null;
  match: CablesMatch;
  remainingMm?: number | null;
  reserved: boolean;
  sold: boolean;
  tipUnavailable: boolean;
}

export interface CableSave {
  expectedRevision: number;
  profile: CablesProfile;
  /** @maxLength 128 */
  requestKey: string;
}

export interface CableStock {
  movements: CableStockEntry[];
  revision: number;
}

export interface CableStockEntry {
  amountMinor: number;
  correctsId?: string | null;
  currency: string;
  deltaMm?: number | null;
  id: string;
  leadId?: string | null;
  occurredAt: string;
  operation: string;
  remainingMm?: number | null;
  snapshot: string;
  wasteMm: number;
}

export interface CableTestInput {
  attachmentId?: string | null;
  citation: string;
  conditions: string;
  correctsId?: string | null;
  expectedRevision: number;
  measurements: CablesObservation[];
  method: string;
  observedAt: string;
  preview: boolean;
  rawText: string;
  /** @maxLength 128 */
  requestKey: string;
  tester: string;
  testerId?: string | null;
}

export interface CableUnit {
  colors: string;
  lengthMm?: number | null;
  name: string;
  photos: string[];
  serial: string;
}

export interface CaptureDraftSummary {
  attachmentId: string;
  documentId?: string | null;
  expiresAt: Date | string;
  id: string;
  model: string;
  provider: string;
  task: string;
}

export interface CatalogAdoptionInput {
  answers: Record<string, string>;
  catalogHash: string;
  duty: string;
  expectedPlanRevision: number;
  newPlanName: string;
  planId?: string | null;
  previewToken: string;
  requestKey: string;
  selections: CatalogSelection[];
}

export interface CatalogAdoptionPreview {
  changes: CatalogRuleChange[];
  planId: string;
  today: string;
  token: string;
}

export interface CatalogLimitChoice {
  /** BaselineLifetime uses the effective threshold unit shown in the preview. */
  baselineLifetime: string;
  baselineReadingId?: string | null;
  meterId?: string | null;
  override?: CatalogLimitOverride | null;
  variant: string;
}

export interface CatalogLimitOverride {
  amount: string;
  days: number;
  months: number;
  unit: string;
}

export interface CatalogMatchInput {
  answers: Record<string, string>;
  duty: string;
}

export interface CatalogMatchResult {
  catalogHash: string;
  matches: CatalogMatch[];
  observations: CatalogObservationView[];
  state: string;
  vehicle: CatalogVehicle;
  version: string;
}

export interface CatalogObservationUpdate {
  accountedLineId?: string | null;
  accountedLineIds?: string[] | null;
  confidence: string;
  evidence: string;
  expectedRevision: number;
  make: string;
  model: string;
  observedOn: string;
  requestKey: string;
}

export interface CatalogObservationView {
  accountedLineId?: string | null;
  accountedLineIds: string[];
  confidence: string;
  confirmableLines: CatalogReplacementCandidate[];
  current: boolean;
  evidence: string;
  id: string;
  make: string;
  model: string;
  observedOn: string;
  reconfirmLineId?: string | null;
  reconfirmLineIds: string[];
  revision: number;
  roleId: string;
}

export interface CatalogReplacementCandidate {
  latestDate: string;
  lineId: string;
}

export interface CatalogRuleChange {
  needsDecisionChoice: boolean;
  new: ScheduleRuleView;
  newStatus: GarageServicePlanProgress[];
  old?: ScheduleRuleView | null;
  oldStatus: GarageServicePlanProgress[];
}

export interface CatalogSelection {
  baseline: GarageServiceDateRange;
  baselinePhase: GarageServiceIntervalPhase;
  decisionChoice: string;
  expectedRevision: number;
  key: string;
  limits: CatalogLimitChoice[];
  name: string;
  observationRoleId?: string | null;
  roleId?: string | null;
  ruleId?: string | null;
}

export interface CompatibilityInput {
  adapterId?: string | null;
  constraints: string;
  expectedRevision: number;
  hostId: string;
  reference: string;
  requestKey: string;
  roleId: string;
  source: string;
  state: GarageCompatibilityState;
}

export interface CompatibilityPage {
  evidence: CompatibilityView[];
  nextCursor?: string | null;
}

export interface CompatibilityView {
  adapterId?: string | null;
  constraints: string;
  expectedRevision: number;
  hostId: string;
  id: string;
  partId: string;
  reference: string;
  requestKey: string;
  revision: number;
  roleId: string;
  source: string;
  state: GarageCompatibilityState;
}

export interface ComponentInput {
  confidence: string;
  designatedHostId?: string | null;
  expectedRevision: number;
  kind: string;
  origin: GarageComponentOrigin;
  originalHostId?: string | null;
  priorUsage: ComponentPriorUsage[];
  requestKey: string;
  source: string;
}

export interface ComponentPage {
  components: ComponentView[];
  nextCursor?: string | null;
}

export interface ComponentPriorUsage {
  complete: boolean;
  dimension: GarageDimension;
  measure: string;
  unit: string;
  value: string;
}

export interface ComponentView {
  confidence: string;
  currentHostId?: string | null;
  designatedHostId?: string | null;
  kind: string;
  location?: VehicleLocation | null;
  name: string;
  origin: GarageComponentOrigin;
  originalHostId?: string | null;
  partId: string;
  priorUsage: ComponentPriorUsage[];
  revision: number;
  source: string;
}

export interface ComponentWork {
  dateFrom: string;
  dateTo: string;
  definitionRevision: number;
  effect: string;
  historicalId?: string | null;
  hostId: string;
  id: string;
  installationId?: string | null;
  lineId: string;
  operation: string;
  title: string;
  visitId?: string | null;
}

export interface ComponentWorkPage {
  nextCursor?: string | null;
  work: ComponentWork[];
}

export interface ConnectionCommand {
  action: string;
  configurationId?: string | null;
  endpointId?: string | null;
  expectedRevision: number;
  linkId?: string | null;
  notes: string;
  port?: DevicePort | null;
  portId?: string | null;
  /** @maxLength 128 */
  requestKey: string;
}

export interface ConnectorDiagnosticApproval {
  confirmed: boolean;
  issueId: string;
  requestKey: string;
}

export interface ConnectorDiagnosticConfirmation {
  observationId: string;
}

export interface ConnectorDraftView {
  codes: string[];
  expiresAt: Date | string;
  id: string;
  meterId?: string | null;
  observedAt: string;
  reason: string;
  source: GarageConnectorSource;
  unit: string;
  value: string;
}

export interface ConnectorGrantInput {
  allowReadings: boolean;
  allowSummary: boolean;
  consent: boolean;
  expiresAt: Date | string;
  meterId?: string | null;
  source: GarageConnectorSource;
}

export interface ConnectorGrantIssued {
  grant: ConnectorGrantView;
  secret: string;
}

export interface ConnectorGrantView {
  allowReadings: boolean;
  allowSummary: boolean;
  expiresAt: Date | string;
  id: string;
  lastSyncAt?: string | null;
  meterId?: string | null;
  revokedAt?: string | null;
  source: GarageConnectorSource;
  sourceClock?: string | null;
}

export interface ConnectorResult {
  status: string;
}

export interface ConnectorSummary {
  lastSyncAt?: string | null;
  readingDate: string;
  source: GarageConnectorSource;
  sourceClock?: string | null;
  stale: boolean;
  unit: string;
  value: string;
}

export interface ConnectorView {
  drafts: ConnectorDraftView[];
  grants: ConnectorGrantView[];
}

export interface CoverageItem {
  id: string;
  imageId?: string | null;
  insured: boolean;
  lifetimeWarranty: boolean;
  /** LocationID is where the item is kept, also when it is inside another item. */
  locationId?: string | null;
  name: string;
  quantity: number;
  thumbnailId?: string | null;
  value: number;
  valueKnown: boolean;
  warrantyExpires: Date | string;
}

export interface CoverageReport {
  items: CoverageItem[];
  /** Locations are all of the collection's, so that an item's path can be told. */
  locations: ValueLocation[];
}

export interface CustomerIssueEvent {
  date: Date | string;
  kind: string;
  state?: GarageIssueState | null;
}

export interface CustomerIssueEvidence {
  events: CustomerIssueEvent[];
  firstDate: string;
  next?: IssueTimelineCursor | null;
  state: GarageIssueState;
}

export interface DetailActivity {
  events: DetailEvent[];
  groupId: string;
  itemId: string;
  nextCursor?: string | null;
}

export interface DetailDraft {
  cable?: CableDetail | null;
  canEditCable: boolean;
  canEditVehicle: boolean;
  fieldToken: string;
  item: DetailInventory;
  vehicle?: VehicleProfileData | null;
}

export interface DetailEdit {
  cable?: CableSave | null;
  changeFrame: boolean;
  changeSerial: boolean;
  changeVin: boolean;
  fieldToken: string;
  item?: EntityUpdate | null;
  requestKey: string;
  vehicle?: VehicleUpdate | null;
}

export interface DetailEvent {
  at: string;
  dateFrom?: string | null;
  dateTo?: string | null;
  /** Expense is missing its amount when the price is not known. */
  expense?: EnergyExpenseView | null;
  kind: string;
  name?: string | null;
  precision: string;
  quantity?: string | null;
  recordId: string;
  /** Stream, Quantity and Unit describe a fuel stop, a charge session or a meter reading. */
  stream?: string | null;
  unit?: string | null;
  visitId?: string | null;
}

export interface DetailInventory {
  /** AIDescription is written only by enrichment. It can be cleared, not edited. */
  aiDescription: string;
  archived: boolean;
  /** @example "0" */
  assetId: string;
  attachments: ItemAttachment[];
  /** Child locations (for entities whose entity_type.is_location = true). */
  children: EntitySummary[];
  /**
   * ContainedItemCount is how many owned item records are in a location or
   * in any location inside it: not archived, sold or disposed of. Populated
   * when querying locations; absent when it is not available.
   */
  containedItemCount?: number | null;
  createdAt: Date | string;
  /** CreatedFieldIDs is returned by PUT for new fields with a clientRef. */
  createdFieldIds?: Record<string, string> | null;
  description: string;
  dispositionRecorded?: boolean | null;
  entityType?: EntityTypeSummary | null;
  estimatedMarketValue?: number | null;
  /** Estimated Used-Market Value */
  estimatedMarketValueDate: Date | string;
  estimatedMarketValueJustification: string;
  fields: EntityFieldData[];
  id: string;
  imageId?: string | null;
  insured: boolean;
  /**
   * ItemCount is the summed quantity of the unarchived items stored
   * directly in a location, populated when querying locations.
   */
  itemCount: number;
  /** Warranty */
  lifetimeWarranty: boolean;
  /**
   * Location is resolved: this entity's own location, else the nearest
   * location ancestor. Read-only — write via LocationID.
   */
  location?: EntitySummary | null;
  /**
   * LocationID is set only when this entity has its own location, nil when
   * inherited. Same name as the EntityUpdate field so a GET/PUT round trip
   * doesn't pin an inherited location or drop an explicit one.
   */
  locationId?: string | null;
  manufacturer: string;
  matchingAttachmentIds: string[];
  modelNumber: string;
  name: string;
  /** Extras */
  notes: string;
  notifyWarrantyExpiration: boolean;
  parent?: EntitySummary | null;
  /** ProductBarcode holds the canonical digits of the item's product code. */
  productBarcode: string;
  /** Purchase */
  purchaseDate: Date | string;
  purchaseFrom: string;
  purchasePrice: number;
  /**
   * PurchasePriceKnown marks a price of 0 as a real one. Without it 0 means
   * that no price was recorded. Any other price is known either way.
   */
  purchasePriceKnown: boolean;
  quantity: number;
  serialNumber?: string | null;
  /** Sold */
  soldDate: Date | string;
  soldNotes: string;
  soldPrice: number;
  soldPriceKnown: boolean;
  soldTo: string;
  syncChildEntityLocations: boolean;
  tags: TagSummary[];
  thumbnailId?: string | null;
  /**
   * TotalPrice is what the owned items in this entity's subtree are worth:
   * each one's market estimate, or else its purchase price.
   */
  totalPrice?: number | null;
  /**
   * TotalPriceKnown reports whether any of them has a known value. When none
   * has, a TotalPrice of 0 says nothing about what they are worth.
   */
  totalPriceKnown?: boolean | null;
  updatedAt: Date | string;
  warrantyDetails: string;
  warrantyExpires: Date | string;
}

export interface DetailRecords {
  equipment: boolean;
  ownership: boolean;
  schedules: boolean;
  /** Warranties counts the contracts kept in addition to the item's own warranty. */
  warranties: number;
}

export interface DetailReference {
  id: string;
  itemId: string;
  kind: string;
  recordId: string;
}

export interface DetailReferences {
  attachmentId: string;
  groupId: string;
  nextCursor?: string | null;
  ownerId: string;
  uses: DetailReference[];
}

export interface DetailResult {
  cableRevision?: number | null;
  id: string;
  updatedAt: Date | string;
  vehicleRevision?: number | null;
}

export interface DetailWork {
  /** The limits as the schedule has them, so that the page says the same about them. */
  calendar?: GarageServiceCalendarProgress | null;
  due: string;
  name: string;
  reasons?: string[] | null;
  remaining: string;
  ruleId: string;
  state: GarageScheduleState;
  unit: string;
  usage?: GarageServiceUsageProgress | null;
  window?: GarageServiceDateRange | null;
}

export interface DevicePort {
  claims: CablesObservation[];
  connector: string;
  details: string;
  id: string;
  label: string;
  position: string;
  revision: number;
  role: string;
  subtype: string;
  termination: string;
}

export interface DispositionInput {
  amountMinor?: number | null;
  date: Date | string;
  expectedUpdatedAt: string;
  garageSaleIncludes?: RetainedInstallation[] | null;
  garageSaleKeeps?: RetainedComponent[] | null;
  keepAmount?: boolean | null;
  kind: GarageDispositionKind;
  notes: string;
  precision: GarageDispositionPrecision;
  requestKey: string;
  reviewDisposition: boolean;
}

export interface DispositionProceeds {
  amounts: GarageCurrencyTotal[];
  excludedByDate: number;
  missingAmounts: number;
}

export interface DuplicateOptions {
  copyAttachments: boolean;
  copyCustomFields: boolean;
  copyMaintenance: boolean;
  copyPrefix: string;
}

export interface EnergyEventView {
  at: string;
  basis: GarageEnergyBasis;
  endCharge?: number | null;
  energyType: string;
  expense: EnergyExpenseView;
  full: boolean;
  gapBefore: boolean;
  id: string;
  localDate: string;
  localTime: string;
  quantity: string;
  readingId?: string | null;
  revision: number;
  station?: string | null;
  stream: GarageEnergyStream;
  unit: string;
}

export interface EnergyExpenseView {
  amount?: string | null;
  currency: string;
  id: string;
}

export interface EnergyPage {
  canWrite: boolean;
  currency: string;
  distanceUnit: string;
  entityId: string;
  events: EnergyEventView[];
  groupId: string;
  mixedTravel: boolean;
  nextCursor?: string | null;
  timeZone: string;
  trendLimited: boolean;
  trends: GarageEnergyTrend[];
}

export interface EnergyPriceInput {
  amount?: string | null;
  currency?: string | null;
}

export interface EnergyReadingOption {
  id: string;
  localTime: string;
  meter: string;
  order: number;
  quantity: string;
  unit: string;
}

export interface EnergySources {
  day: string;
  entityId: string;
  expenses: EnergyExpenseView[];
  groupId: string;
  limited: boolean;
  readings: EnergyReadingOption[];
}

export interface EnergyUpdate {
  at: string;
  basis: GarageEnergyBasis;
  endCharge?: number | null;
  energyType: string;
  expectedRevision: number;
  expenseId?: string | null;
  full: boolean;
  gapBefore: boolean;
  price?: EnergyPriceInput | null;
  quantity: string;
  readingId?: string | null;
  requestKey: string;
  station?: string | null;
  stream: GarageEnergyStream;
  unit: string;
}

export interface EnrichAttempt {
  CostKnown: boolean;
  CostMicros: number;
  Error: string;
  Escalated: boolean;
  FinishedAt?: string | null;
  ID: string;
  Input: number;
  Output: number;
  Profile: string;
  Reason: string;
  RunID: string;
  Stage: string;
  StartedAt: string;
  State: string;
  Turns: number;
}

export interface EnrichBatch {
  Agreed: number;
  CostMicros: number;
  Counts: Record<string, number>;
  CreatedAt: string;
  CreatedBy: string;
  Different: number;
  DryRun: boolean;
  Explicit: boolean;
  FinishedAt?: string | null;
  Force: boolean;
  GroupID: string;
  ID: string;
  NotifiedAt?: string | null;
  PauseReason: string;
  Profiles?: Record<string, string> | null;
  Rejected: number;
  Silent: boolean;
  Stages?: string[] | null;
  State: string;
  Total: number;
  UnknownCosts: number;
}

export interface EnrichQuestion {
  Answer: string;
  AnsweredAt?: string | null;
  AnsweredBy?: string | null;
  AttemptID: string;
  Change?: object | null;
  Choices?: object[] | null;
  CreatedAt: string;
  Current?: object | null;
  EntityID: string;
  EntityName: string;
  Evidence?: object[] | null;
  ID: string;
  Key: string;
  Kind: SpecQuestionKind;
  Note: string;
  Prompt: string;
  Proposed?: object | null;
  RunID: string;
  Stage: string;
  State: string;
  Subject: string;
}

export interface EnrichRun {
  BatchID: string;
  CostMicros: number;
  CreatedAt: string;
  EntityID?: string | null;
  EntityName: string;
  FinishedAt?: string | null;
  GroupID: string;
  ID: string;
  Identity?: object | null;
  Outcome?: object | null;
  Position: number;
  RequeuePending: boolean;
  SkipReason: string;
  Stages: EnrichStageRow[];
  StartedAt?: string | null;
  State: string;
  UnknownCosts: number;
}

export interface EnrichSettings {
  approvedArchives: string[];
  /** at most 8,000 characters */
  conventions: string;
  /**
   * DailyMicros and MonthlyMicros cap the collection's enrichment spend
   * across models and paid sources.
   */
  dailyMicros: number;
  disabledStages: string[];
  maxFileBytes: number;
  maxItemBytes: number;
  monthlyMicros: number;
  /** 1–8 */
  parallelism: number;
  perBatchMicros: number;
  perItemMicros: number;
  /** at most 100 */
  retiredFields: string[];
  revaluationDays: number;
  /** "exa" | "kagi" */
  searchBackend: string;
  /**
   * SecretsSet is read-only: the names that have a stored secret. The
   * values are never part of the settings.
   */
  secretsSet: string[];
  sources: Record<string, EnrichSourceConfig>;
  trustedDomains: string[];
  /** Version is the token a save must send back. 0 means never saved. */
  version: number;
  warrantyLeadDays: number;
}

export interface EnrichSourceConfig {
  enabled: boolean;
  options: Record<string, string>;
  stages: string[];
}

export interface EnrichStageRow {
  Applied: boolean;
  Attempts: number;
  Decision?: object | null;
  Fingerprint: string;
  Level: string;
  Reason: string;
  Result?: object | null;
  Stage: string;
  State: string;
}

export interface EnrichTranscriptEvent {
  CreatedAt: string;
  Kind: string;
  Payload?: object | null;
  Position: number;
  Restricted: boolean;
  Size: number;
}

export interface EntityCreate {
  /** @maxLength 1000 */
  description: string;
  entityTypeId?: string | null;
  fields?: EntityFieldData[] | null;
  /** Only needed when ParentID is another item and this lives elsewhere (#1688). */
  locationId?: string | null;
  /** @maxLength 255 */
  manufacturer?: string | null;
  /**
   * Identifications — optional at create time; populated e.g. by the
   * barcode product-search import flow (#1578).
   * @maxLength 255
   */
  modelNumber?: string | null;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  parentId?: string | null;
  /**
   * ProductBarcode is a UPC-A, EAN-13 or EAN-8 code. It is stored as its canonical digits.
   * @maxLength 64
   */
  productBarcode?: string | null;
  quantity: number;
  /** Edges */
  tagIds: string[];
}

export interface EntityDeletionPreview {
  attachments: number;
  cableEvidenceInUse: boolean;
  cables: CableDeletion;
  energyEvents: number;
  equipmentRoles: number;
  garageCorrections: number;
  garageCoverageTerms: number;
  garageDocumentOwners: GarageDocumentOwner[];
  garageDocuments: number;
  garagePlatePeriods: number;
  garageProvenance: number;
  garageRenewalTerms: number;
  historicalServices: number;
  inspectionChecklists: number;
  inspections: number;
  issues: number;
  maintenanceEntries: number;
  ownershipRecords: number;
  restorationProjects: number;
  scheduleConditions: number;
  scheduleContexts: number;
  schedulePlans: number;
  serviceAppointments: number;
  serviceVisits: number;
  usageMeters: number;
  usageReadings: number;
  vehicleProfiles: number;
}

export interface EntityFieldData {
  booleanValue: boolean;
  /** ClientRef correlates new fields with server-assigned IDs in an update response. */
  clientRef?: string | null;
  id: string;
  name: string;
  numberValue: number;
  textValue: string;
  timeValue: string;
  type: string;
}

export interface EntityIDPage {
  ids: string[];
  total: number;
}

export interface EntityListResult {
  items: EntitySummary[];
  page: number;
  pageSize: number;
  total: number;
  totalPrice: number;
  /** TotalPriceKnown is false when none of the items has a known value. */
  totalPriceKnown: boolean;
}

export interface EntityNameCounts {
  before: number;
  total: number;
}

export interface EntityOut {
  /** AIDescription is written only by enrichment. It can be cleared, not edited. */
  aiDescription: string;
  archived: boolean;
  /** @example "0" */
  assetId: string;
  attachments: ItemAttachment[];
  /** Child locations (for entities whose entity_type.is_location = true). */
  children: EntitySummary[];
  /**
   * ContainedItemCount is how many owned item records are in a location or
   * in any location inside it: not archived, sold or disposed of. Populated
   * when querying locations; absent when it is not available.
   */
  containedItemCount?: number | null;
  createdAt: Date | string;
  /** CreatedFieldIDs is returned by PUT for new fields with a clientRef. */
  createdFieldIds?: Record<string, string> | null;
  description: string;
  dispositionRecorded?: boolean | null;
  entityType?: EntityTypeSummary | null;
  estimatedMarketValue?: number | null;
  /** Estimated Used-Market Value */
  estimatedMarketValueDate: Date | string;
  estimatedMarketValueJustification: string;
  fields: EntityFieldData[];
  id: string;
  imageId?: string | null;
  insured: boolean;
  /**
   * ItemCount is the summed quantity of the unarchived items stored
   * directly in a location, populated when querying locations.
   */
  itemCount: number;
  /** Warranty */
  lifetimeWarranty: boolean;
  /**
   * Location is resolved: this entity's own location, else the nearest
   * location ancestor. Read-only — write via LocationID.
   */
  location?: EntitySummary | null;
  /**
   * LocationID is set only when this entity has its own location, nil when
   * inherited. Same name as the EntityUpdate field so a GET/PUT round trip
   * doesn't pin an inherited location or drop an explicit one.
   */
  locationId?: string | null;
  manufacturer: string;
  matchingAttachmentIds: string[];
  modelNumber: string;
  name: string;
  /** Extras */
  notes: string;
  notifyWarrantyExpiration: boolean;
  parent?: EntitySummary | null;
  /** ProductBarcode holds the canonical digits of the item's product code. */
  productBarcode: string;
  /** Purchase */
  purchaseDate: Date | string;
  purchaseFrom: string;
  purchasePrice: number;
  /**
   * PurchasePriceKnown marks a price of 0 as a real one. Without it 0 means
   * that no price was recorded. Any other price is known either way.
   */
  purchasePriceKnown: boolean;
  quantity: number;
  serialNumber: string;
  /** Sold */
  soldDate: Date | string;
  soldNotes: string;
  soldPrice: number;
  soldPriceKnown: boolean;
  soldTo: string;
  syncChildEntityLocations: boolean;
  tags: TagSummary[];
  thumbnailId?: string | null;
  /**
   * TotalPrice is what the owned items in this entity's subtree are worth:
   * each one's market estimate, or else its purchase price.
   */
  totalPrice?: number | null;
  /**
   * TotalPriceKnown reports whether any of them has a known value. When none
   * has, a TotalPrice of 0 says nothing about what they are worth.
   */
  totalPriceKnown?: boolean | null;
  updatedAt: Date | string;
  warrantyDetails: string;
  warrantyExpires: Date | string;
}

export interface EntityPatch {
  archived?: boolean | null;
  confirmGarageResume?: boolean | null;
  entityTypeId?: string | null;
  id: string;
  locationId?: string | null;
  parentId?: string | null;
  /**
   * ProductBarcode: omitted leaves the stored code alone and "" clears it.
   * @maxLength 64
   */
  productBarcode?: string | null;
  quantity?: number | null;
  tagIds?: string[] | null;
}

export interface EntityPath {
  id: string;
  name: string;
  type: EntityPathType;
}

export interface EntityPickerItem {
  assetId: string;
  id: string;
  name: string;
  place: string;
}

export interface EntitySelection {
  archived: boolean;
  id: string;
  isLocation: boolean;
}

export interface EntitySummary {
  archived: boolean;
  /** @example "0" */
  assetId: string;
  /**
   * ContainedItemCount is how many owned item records are in a location or
   * in any location inside it: not archived, sold or disposed of. Populated
   * when querying locations; absent when it is not available.
   */
  containedItemCount?: number | null;
  createdAt: Date | string;
  description: string;
  dispositionRecorded?: boolean | null;
  entityType?: EntityTypeSummary | null;
  estimatedMarketValue?: number | null;
  id: string;
  imageId?: string | null;
  insured: boolean;
  /**
   * ItemCount is the summed quantity of the unarchived items stored
   * directly in a location, populated when querying locations.
   */
  itemCount: number;
  /**
   * Location is set only when this entity has its own location, i.e. it is
   * stored somewhere other than its parent item. Unlike EntityOut.Location
   * it is not resolved, which would cost an ancestor walk per row.
   */
  location?: EntitySummary | null;
  /**
   * Identifications, so clients can match a looked-up product against a
   * whole inventory without fetching every entity.
   */
  manufacturer: string;
  matchingAttachmentIds: string[];
  modelNumber: string;
  name: string;
  /** Edges */
  parent?: EntitySummary | null;
  purchasePrice: number;
  /**
   * PurchasePriceKnown marks a price of 0 as a real one. Without it 0 means
   * that no price was recorded. Any other price is known either way.
   */
  purchasePriceKnown: boolean;
  quantity: number;
  /** Sale details */
  soldDate: Date | string;
  tags: TagSummary[];
  thumbnailId?: string | null;
  updatedAt: Date | string;
}

export interface EntityTemplateCreate {
  /** @maxLength 1000 */
  defaultDescription?: string | null;
  defaultInsured: boolean;
  defaultLifetimeWarranty: boolean;
  /** Default location and tags */
  defaultLocationId?: string | null;
  /** @maxLength 255 */
  defaultManufacturer?: string | null;
  /** @maxLength 255 */
  defaultModelNumber?: string | null;
  /** @maxLength 255 */
  defaultName?: string | null;
  /** Default values for entities */
  defaultQuantity?: number | null;
  defaultTagIds?: string[] | null;
  /** @maxLength 1000 */
  defaultWarrantyDetails?: string | null;
  /** @maxLength 1000 */
  description: string;
  /** Custom fields */
  fields: TemplateField[];
  includePurchaseFields: boolean;
  includeSoldFields: boolean;
  /** Metadata flags */
  includeWarrantyFields: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /** @maxLength 1000 */
  notes: string;
}

export interface EntityTemplateOut {
  createdAt: Date | string;
  defaultDescription: string;
  defaultInsured: boolean;
  defaultLifetimeWarranty: boolean;
  /** Default location and tags */
  defaultLocation: TemplateLocationSummary;
  defaultManufacturer: string;
  defaultModelNumber: string;
  defaultName: string;
  /** Default values for entities */
  defaultQuantity: number;
  defaultTags: TemplateTagSummary[];
  defaultWarrantyDetails: string;
  description: string;
  /** Custom fields */
  fields: TemplateField[];
  id: string;
  includePurchaseFields: boolean;
  includeSoldFields: boolean;
  /** Metadata flags */
  includeWarrantyFields: boolean;
  name: string;
  notes: string;
  updatedAt: Date | string;
}

export interface EntityTemplateSummary {
  createdAt: Date | string;
  description: string;
  id: string;
  name: string;
  updatedAt: Date | string;
}

export interface EntityTemplateUpdate {
  /** @maxLength 1000 */
  defaultDescription?: string | null;
  defaultInsured: boolean;
  defaultLifetimeWarranty: boolean;
  /** Default location and tags */
  defaultLocationId?: string | null;
  /** @maxLength 255 */
  defaultManufacturer?: string | null;
  /** @maxLength 255 */
  defaultModelNumber?: string | null;
  /** @maxLength 255 */
  defaultName?: string | null;
  /** Default values for entities */
  defaultQuantity?: number | null;
  defaultTagIds?: string[] | null;
  /** @maxLength 1000 */
  defaultWarrantyDetails?: string | null;
  /** @maxLength 1000 */
  description: string;
  /** Custom fields */
  fields: TemplateField[];
  id: string;
  includePurchaseFields: boolean;
  includeSoldFields: boolean;
  /** Metadata flags */
  includeWarrantyFields: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /** @maxLength 1000 */
  notes: string;
}

export interface EntityTypeCreate {
  color?: string | null;
  defaultTemplateId: string;
  icon?: string | null;
  isLocation: boolean;
  name: string;
}

export interface EntityTypeSummary {
  color?: string | null;
  createdAt: Date | string;
  defaultTemplate: EntityTemplateSummary;
  defaultTemplateId: string;
  description: string;
  icon?: string | null;
  id: string;
  isLocation: boolean;
  name: string;
  updatedAt: Date | string;
}

export interface EntityTypeUpdate {
  color?: string | null;
  defaultTemplateId: string;
  icon?: string | null;
  id: string;
  isLocation: boolean;
  name: string;
}

export interface EntityUpdate {
  archived: boolean;
  assetId: string;
  confirmGarageResume?: boolean | null;
  /** @maxLength 1000 */
  description: string;
  entityTypeId?: string | null;
  estimatedMarketValue?: number | null;
  /** Estimated Used-Market Value */
  estimatedMarketValueDate: Date | string;
  /** @maxLength 1000 */
  estimatedMarketValueJustification: string;
  fields: EntityFieldData[];
  garageSaleIncludes?: RetainedInstallation[] | null;
  garageSaleKeeps?: RetainedComponent[] | null;
  id: string;
  insured: boolean;
  /** Warranty */
  lifetimeWarranty: boolean;
  /**
   * Only needed when ParentID is another item and this lives elsewhere (#1688).
   * Otherwise ParentID carries the location. See resolveLocationOverride.
   */
  locationId?: string | null;
  manufacturer: string;
  modelNumber: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /** Extras */
  notes: string;
  notifyWarrantyExpiration: boolean;
  parentId?: string | null;
  /**
   * ProductBarcode: omitted leaves the stored code alone, "" clears it, and
   * any other value must be a valid UPC-A, EAN-13 or EAN-8 code.
   * @maxLength 64
   */
  productBarcode?: string | null;
  /** Purchase */
  purchaseDate: Date | string;
  /** @maxLength 255 */
  purchaseFrom: string;
  purchasePrice?: number | null;
  quantity: number;
  /** Identifications */
  serialNumber: string;
  /**
   * A zero price can mean "free" or "not recorded". Set these only to say
   * which; without them a price keeps its meaning until it changes.
   */
  setPurchasePriceKnown?: boolean | null;
  setSoldPriceKnown?: boolean | null;
  /** Sold */
  soldDate: Date | string;
  soldNotes: string;
  soldPrice?: number | null;
  /** @maxLength 255 */
  soldTo: string;
  syncChildEntityLocations: boolean;
  /** Edges */
  tagIds: string[];
  warrantyDetails: string;
  warrantyExpires: Date | string;
}

export interface EquipmentRoleUpdate {
  component: string;
  expectedRevision: number;
  name: string;
  position: string;
  requestKey: string;
  retired: boolean;
}

export interface EvidenceLink {
  attachmentId: string;
  itemId?: string | null;
  kind: string;
}

export interface ExportOut {
  artifactPath: string;
  createdAt: Date | string;
  error: string;
  groupId: string;
  id: string;
  /**
   * Kind is "export" for server-produced backup artifacts, "import" for
   * user-uploaded restore zips. The lifecycle fields below behave the
   * same for both.
   */
  kind: string;
  progress: number;
  sizeBytes: number;
  status: string;
  updatedAt: Date | string;
}

export interface FederatedCredentialCreate {
  /**
   * @minLength 1
   * @maxLength 1024
   */
  audience: string;
  cableScope: "none" | "read" | "write";
  /**
   * ClaimConditions are extra claims the token must carry, each compared
   * exactly against its string value, e.g. {"environment": "production"}.
   */
  claimConditions: Record<string, string>;
  /**
   * @minLength 1
   * @maxLength 2048
   */
  issuer: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /**
   * @minLength 1
   * @maxLength 1024
   */
  subject: string;
}

export interface FederatedCredentialOut {
  audience: string;
  cableScope: string;
  claimConditions: Record<string, string>;
  createdAt: Date | string;
  id: string;
  issuer: string;
  lastUsedAt?: string | null;
  name: string;
  subject: string;
  userId: string;
}

export interface GarageCoverageUpdate {
  baselineReadingId?: string | null;
  claimContact: string;
  durationDays: number;
  durationMonths: number;
  exclusions: string;
  expectedRevision: number;
  expiresOn: string;
  kind: string;
  legacyToken: string;
  lifetime: boolean;
  meterId?: string | null;
  name: string;
  notes: string;
  previousId?: string | null;
  provider: string;
  reference: string;
  remind: boolean;
  requestKey: string;
  startsOn: string;
  usageInclusive: boolean;
  usageLimit: string;
  usageMode: string;
  usageSource: string;
  usageUnit: string;
}

export interface GarageCoverageView {
  baselineReadingId?: string | null;
  claimContact: string;
  durationDays: number;
  durationMonths: number;
  exclusions: string;
  expiresOn: string;
  id: string;
  kind: string;
  legacyLinked: boolean;
  legacyToken: string;
  lifetime: boolean;
  meterId?: string | null;
  name: string;
  notes: string;
  previousId?: string | null;
  provider: string;
  reference: string;
  remind: boolean;
  reminderDelivered: boolean;
  reminderQuiet: boolean;
  revision: number;
  startsOn: string;
  status: GarageWarrantyStatus;
  superseded: boolean;
  usageInclusive: boolean;
  usageLimit: string;
  usageMode: string;
  usageSource: string;
  usageUnit: string;
  wheelSourceId?: string | null;
}

export interface GarageDocumentLink {
  id: string;
  kind: string;
  label: string;
  targetId: string;
}

export interface GarageDocumentLinkUpdate {
  requestKey: string;
  target: GarageDocumentTarget;
}

export interface GarageDocumentOwner {
  id: string;
  name: string;
}

export interface GarageDocumentPage {
  canWrite: boolean;
  documents: GarageDocumentView[];
  groupId: string;
  itemId: string;
  nextCursor?: string | null;
}

export interface GarageDocumentTarget {
  expectedRevision: number;
  id: string;
  kind: string;
}

export interface GarageDocumentUpdate {
  attachmentId: string;
  category: string;
  documentOn: string;
  expectedRevision: number;
  notes: string;
  requestKey: string;
  title: string;
}

export interface GarageDocumentView {
  attachmentId: string;
  category: string;
  documentOn: string;
  external: boolean;
  filename: string;
  id: string;
  links: GarageDocumentLink[];
  mimeType: string;
  notes: string;
  originalItemId: string;
  revision: number;
  thumbnailId?: string | null;
  title: string;
}

export interface GarageExpenseInput {
  amountMinor?: number | null;
  attachmentId?: string | null;
  category: GarageCostCategory;
  conversionSource: string;
  convertedMinor?: number | null;
  coverageTermId?: string | null;
  creditVisitId?: string | null;
  currency: string;
  date: Date | string;
  expectedRevision: number;
  kind: string;
  notes: string;
  projectId?: string | null;
  purchaseItemId?: string | null;
  renewalTermId?: string | null;
  requestKey: string;
  title: string;
}

export interface GarageLegacyEnrollment {
  requestKey: string;
  reviewKey: string;
}

export interface GarageLegacyWarranty {
  available: boolean;
  expiresOn: string;
  lifetime: boolean;
  notes: string;
  optedIn: boolean;
  quiet: boolean;
  reviewKey: string;
}

export interface GarageModelEvidenceTarget {
  id: string;
  make: string;
  model: string;
  observedOn: string;
  revision: number;
}

export interface GarageOwnershipSnapshot {
  canWrite: boolean;
  enabled: boolean;
  groupId: string;
  hasDocuments: boolean;
  itemId: string;
  legacy: GarageLegacyWarranty;
  lifecycle: GarageLifecycle;
  modelEvidenceTargets: GarageModelEvidenceTarget[];
  mountedDistanceAllowed: boolean;
  plates: GaragePlateView[];
  provenance: GarageProvenanceView[];
  terms: GarageRenewalView[];
  today: string;
  warranties: GarageCoverageView[];
  wheelWarrantySource?: GarageWheelWarrantySource | null;
}

export interface GaragePlateFields {
  effectiveOn: string;
  jurisdiction: string;
  plate: string;
}

export interface GaragePlateUpdate {
  effectiveOn: string;
  expectedRevision: number;
  jurisdiction: string;
  plate: string;
  requestKey: string;
}

export interface GaragePlateView {
  current: boolean;
  effectiveOn: string;
  id: string;
  jurisdiction: string;
  plate: string;
  revision: number;
}

export interface GarageProvenanceUpdate {
  confidence: string;
  dateFrom?: string | null;
  dateTo?: string | null;
  description: string;
  expectedRevision: number;
  kind: string;
  originality: string;
  partId?: string | null;
  precision: string;
  requestKey: string;
  source: string;
  subject: string;
}

export interface GarageProvenanceView {
  confidence: string;
  dateFrom?: string | null;
  dateTo?: string | null;
  description: string;
  id: string;
  kind: string;
  originality: string;
  partId?: string | null;
  partName: string;
  precision: string;
  revision: number;
  source: string;
  subject: string;
}

export interface GarageReminderStatus {
  groupId: string;
  lastEvaluatedAt?: string | null;
  lastFailureAt?: string | null;
  paused: boolean;
  restoreReview: boolean;
  /**
   * ServerPaused is true while the operator has stopped Garage for the whole
   * server. No setting of the collection changes that.
   */
  serverPaused: boolean;
  uncertain: number;
}

export interface GarageRenewalUpdate {
  effectiveOn: string;
  expectedRevision: number;
  expiresOn: string;
  jurisdiction: string;
  kind: string;
  notes: string;
  plate?: GaragePlateFields | null;
  previousId?: string | null;
  reference: string;
  remind: boolean;
  requestKey: string;
}

export interface GarageRenewalView {
  effectiveOn: string;
  expiresOn: string;
  id: string;
  jurisdiction: string;
  kind: string;
  notes: string;
  previousId?: string | null;
  reference: string;
  remind: boolean;
  revision: number;
  state: string;
}

export interface GarageSaleChecklist {
  disposed: boolean;
  itemId: string;
  openIssues: number;
  pendingMaintenance: number;
  retainedParts: number;
  /** Sold retains the legacy exact-date sale indicator. */
  sold: boolean;
  updatedAt: Date | string;
}

export interface GarageSettings {
  enabled: boolean;
  remindersPaused: boolean;
  timeZone: string;
}

export interface GarageSettingsUpdate {
  enabled?: boolean | null;
  remindersPaused?: boolean | null;
  timeZone?: string | null;
}

export interface GarageWarrantyOverview {
  /** TimeZone is where Today is, so that a page left open knows when the next day begins there. */
  timeZone: string;
  today: string;
  warranties: GarageWarrantyOverviewRow[];
}

export interface GarageWarrantyOverviewRow {
  expiresOn: string;
  id: string;
  itemId: string;
  itemName: string;
  kind: string;
  legacyLinked: boolean;
  name: string;
  state: string;
}

export interface GarageWheelWarrantyAdoption {
  baselineReadingId?: string | null;
  claimContact: string;
  durationDays: number;
  durationMonths: number;
  exclusions: string;
  expectedRevision: number;
  expiresOn: string;
  kind: string;
  lifetime: boolean;
  meterId?: string | null;
  name: string;
  notes: string;
  provider: string;
  reference: string;
  remind: boolean;
  requestKey: string;
  sourceId: string;
  startsOn: string;
  usageInclusive: boolean;
  usageLimit: string;
  usageMode: string;
  usageSource: string;
  usageUnit: string;
}

export interface GarageWheelWarrantySource {
  distance: string;
  id: string;
  months: number;
  notes: string;
  revision: number;
  unit: string;
}

export interface Group {
  cablesEnabled: boolean;
  contactDetails: string;
  contactMessage: string;
  createdAt: Date | string;
  currency: string;
  garage: GarageSettings;
  id: string;
  name: string;
  updatedAt: Date | string;
}

export interface RepoGroupInvitation {
  expiresAt: Date | string;
  group: Group;
  id: string;
  uses: number;
}

export interface GroupMemberSummary {
  email: string;
  id: string;
  name: string;
  role: UsergroupRole;
}

export interface GroupStatistics {
  totalItemPrice: number;
  totalItems: number;
  totalLocations: number;
  totalTags: number;
  totalUsers: number;
  totalWithWarranty: number;
  /** ValuedItems is how many of the items have a known value. */
  valuedItems: number;
}

export interface GroupUpdate {
  cablesEnabled?: boolean | null;
  /** @maxLength 500 */
  contactDetails?: string | null;
  /**
   * Nil leaves the stored value alone, so callers that only know about
   * name and currency do not erase it.
   * @maxLength 1000
   */
  contactMessage?: string | null;
  currency: string;
  garage?: GarageSettingsUpdate | null;
  name: string;
}

export interface HistoricalService {
  confidence: string;
  conversionSource?: string | null;
  converted?: GarageCostAmount | null;
  costKind: string;
  currency?: string | null;
  currencyExponent: number;
  dateFrom?: string | null;
  dateTo?: string | null;
  evidence: EvidenceLink[];
  id: string;
  itemId: string;
  lines: ServiceLineView[];
  notes: string;
  payer: string;
  precision: string;
  provenance: string;
  providerId?: string | null;
  providerName?: string | null;
  readingUnit?: string | null;
  reconciledVisitId?: string | null;
  reportedReading?: string | null;
  revision: number;
  title: string;
  totalMinor?: number | null;
}

export interface HistoricalServiceInput {
  confidence: string;
  conversionSource?: string | null;
  converted?: GarageCostAmount | null;
  costKind: string;
  currency?: string | null;
  dateFrom?: string | null;
  dateTo?: string | null;
  evidence: EvidenceLink[];
  expectedRevision: number;
  lines: ServiceLineInput[];
  notes: string;
  payer: string;
  precision: string;
  provenance: string;
  providerId?: string | null;
  readingUnit: string;
  replaceReceiptLines?: boolean | null;
  reportedReading: string;
  requestKey: string;
  title: string;
  totalMinor?: number | null;
}

export interface InstallationActionView {
  changes: InstallationView[];
  id?: string | null;
  scheduleImpact?: InstallationScheduleImpact[] | null;
}

export interface InstallationAppointmentImpact {
  appointmentId: string;
  available: boolean;
  date: Date | string;
  name: string;
  targetId: string;
  targetName: string;
  wasAvailable: boolean;
}

export interface InstallationChangeInput {
  adapterId?: string | null;
  at: GarageUsagePoint;
  end?: GarageUsagePoint | null;
  expectedRevision: number;
  fitLineId?: string | null;
  fitReadings?: InstallationReadingInput[] | null;
  hostId?: string | null;
  installationId?: string | null;
  kind: GarageInstallationActionKind;
  observed: boolean;
  partId: string;
  removalLineId?: string | null;
  removalReadings?: InstallationReadingInput[] | null;
  roleId?: string | null;
}

export interface InstallationCommandInput {
  changes?: InstallationChangeInput[] | null;
  reason: string;
  requestKey: string;
  undoOfId?: string | null;
}

export interface InstallationDeadlineImpact {
  after?: InstallationDeadlineState | null;
  before?: InstallationDeadlineState | null;
  occurrence: GarageServiceOccurrenceKey;
  ruleName: string;
}

export interface InstallationDeadlineState {
  due: string;
  review: boolean;
  state: GarageScheduleState;
}

export interface InstallationPage {
  installations: InstallationView[];
  nextCursor?: string | null;
}

export interface InstallationReadingInput {
  meterId: string;
  readingId: string;
}

export interface InstallationScheduleImpact {
  appointments: InstallationAppointmentImpact[];
  deadlines: InstallationDeadlineImpact[];
  itemId: string;
  itemName: string;
  projectionLimited: boolean;
}

export interface InstallationView {
  actionId?: string | null;
  adapterId?: string | null;
  end?: GarageUsagePoint | null;
  endReadings: InstallationReadingInput[];
  fitLineId?: string | null;
  hostId: string;
  hostName: string;
  id: string;
  observed: boolean;
  partId: string;
  partName: string;
  removeLineId?: string | null;
  revision: number;
  roleId?: string | null;
  roleName?: string | null;
  start: GarageUsagePoint;
  startReadings: InstallationReadingInput[];
  undoActionId?: string | null;
  voided: boolean;
}

export interface InvoiceCandidate {
  amount?: number | null;
  currency: string;
  date: Date | string;
  exponent: number;
  id: string;
  linked: boolean;
  number: string;
  provider: string;
  revision: number;
}

export interface InvoiceCandidates {
  candidates: InvoiceCandidate[];
  total: number;
}

export interface InvoiceReceiptInput {
  answers: Record<string, GarageServiceAnswer>;
  key: string;
  notes: string;
}

export interface InvoiceReceiptView {
  answers: Record<string, GarageServiceAnswer>;
  definition: GarageOperationDefinition;
  key: string;
  notes: string;
}

export interface InvoiceRejection {
  id: string;
  revision: number;
}

export interface IssueChecklistInput {
  checks: GarageInspectionCheck[];
  expectedRevision: number;
  name: string;
  requestKey: string;
}

export interface IssueChecklistView {
  checks: GarageInspectionCheck[];
  id: string;
  name: string;
  revision: number;
}

export interface IssueDetail {
  documents: WorkDocumentView[];
  firstDate: string;
  followups: IssueFollowupView[];
  groupId: string;
  id: string;
  inspectionCheck?: number | null;
  inspectionId?: string | null;
  nextFollowup?: string | null;
  nextFollowupId?: string | null;
  nextTimeline?: IssueTimelineCursor | null;
  revision: number;
  severity: string;
  state: GarageIssueState;
  symptoms: string;
  timeline: IssueTimelineEvent[];
  title: string;
}

export interface IssueEdit {
  expectedRevision: number;
  firstDate: string;
  inspectionCheck?: number | null;
  inspectionId?: string | null;
  requestKey: string;
  severity: string;
  symptoms: string;
  title: string;
}

export interface IssueFollowupInput {
  closed: boolean;
  dueDate: string;
  expectedRevision: number;
  requestKey: string;
  title: string;
}

export interface IssueFollowupView {
  closedDate?: string | null;
  dueDate: string;
  id: string;
  revision: number;
  title: string;
}

export interface IssueInspectionInput {
  answers: GarageInspectionAnswer[];
  checklistId: string;
  checklistRevision: number;
  date: Date | string;
  evidence: EvidenceLink[];
  privateNotes: string;
  requestKey: string;
  visitId?: string | null;
}

export interface IssueInspectionResult {
  issueId?: string | null;
  method: string;
  name: string;
  outcome: string;
  unit: string;
  value: string;
}

export interface IssueInspectionView {
  date: Date | string;
  evidence: EvidenceLink[];
  id: string;
  name: string;
  privateNotes?: string | null;
  results: IssueInspectionResult[];
  visitId?: string | null;
}

export interface IssueInspectionsPage {
  checklists: IssueChecklistView[];
  groupId: string;
  inspections: IssueInspectionView[];
  nextChecklist?: string | null;
  nextReport?: string | null;
}

export interface IssueObservationInput {
  codes: string[];
  date: Date | string;
  evidence: EvidenceLink[];
  finding: string;
  privateNotes: string;
  readingId?: string | null;
  requestKey: string;
  source: string;
  symptoms: string;
}

export interface IssuePage {
  groupId: string;
  issues: IssueSummary[];
  nextCursor?: string | null;
  openCount: number;
  /**
   * Version is another number after any issue of the item is added or changed. Issues
   * can move to another page then, so pages of two versions do not make one list.
   */
  version: number;
}

export interface IssueRequest {
  requestKey: string;
}

export interface IssueSummary {
  firstDate: string;
  id: string;
  nextFollowup?: string | null;
  revision: number;
  severity: string;
  state: GarageIssueState;
  title: string;
}

export interface IssueTimelineCursor {
  date: Date | string;
  id: string;
}

export interface IssueTimelineEvent {
  codes?: string[] | null;
  date: Date | string;
  evidence?: EvidenceLink[] | null;
  finding?: string | null;
  id: string;
  kind: string;
  privateNotes?: string | null;
  readingId?: string | null;
  readingUnit?: string | null;
  readingValue?: string | null;
  source?: string | null;
  state?: GarageIssueState | null;
  symptoms?: string | null;
  title?: string | null;
  visitId?: string | null;
}

export interface IssueTransitionInput {
  expectedRevision: number;
  notes: string;
  requestKey: string;
  state: GarageIssueState;
}

export interface IssueVisitInput {
  notes: string;
  requestKey: string;
  visitId: string;
}

export interface ItemAttachment {
  createdAt: Date | string;
  customCategoryId?: string | null;
  customCategoryName?: string | null;
  filename?: string | null;
  id: string;
  legacyFilename?: string | null;
  mimeType: string;
  path: string;
  primary: boolean;
  revision: number;
  size?: number | null;
  thumbnail: EntAttachment;
  title: string;
  type: string;
  updatedAt: Date | string;
}

export interface ItemAttachmentUpdate {
  customCategoryId?: string | null;
  expectedRevision: number;
  primary: boolean;
  title: string;
  type: string;
}

export interface ItemChange {
  actor: Actor;
  at: string;
  basis: string;
  changeSet: string;
  entityId: string;
  field: string;
  id: string;
  imported: boolean;
  kind: string;
  /** Masked is true when a value exists and was withheld from this caller. */
  masked: boolean;
  new: object;
  /**
   * Old and New are JSON values. Either is null when the change had no
   * value on that side, or when the caller may not see the value.
   */
  old: object;
  refId?: string | null;
  refLabel: string;
  source: object;
}

export interface ItemDetailContext {
  activityUnavailable: boolean;
  cableAccess: "disabled" | "denied" | "read" | "write";
  cableKind?: string | null;
  cableRevision?: number | null;
  canCreateIssue: boolean;
  canSetupCable: boolean;
  garage: VehicleDetail;
  identityLocked: boolean;
  item: DetailInventory;
  latest?: ReadingView | null;
  nextWork: DetailWork[];
  profile: "ordinary" | "vehicle" | "cable" | "conflict";
  readingStale: boolean;
  readingUnavailable: boolean;
  records: DetailRecords;
  /**
   * SuppliedParts is true when services used this item as a supply. Garage then
   * refuses to keep records of it as one single thing, so the page offers none.
   */
  suppliedParts: boolean;
  workDeferred: boolean;
  workLimited: boolean;
  workUnavailable: boolean;
}

export interface ItemHistoryPage {
  changes: ItemChange[];
  nextCursor: string;
}

export interface LabelTemplateCreate {
  canvasData: Record<string, any>;
  /** @maxLength 1000 */
  description: string;
  /**
   * @min 72
   * @max 1200
   */
  dpi: number;
  /** @max 1000 */
  height: number;
  isShared: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /**
   * @min -50
   * @max 50
   */
  offsetX: number;
  /**
   * @min -50
   * @max 50
   */
  offsetY: number;
  outputFormat: "png" | "pdf";
  preset?: string | null;
  /** SheetLayout overrides the preset's page layout; null follows the preset */
  sheetLayout?: LabelmakerSheetLayout | null;
  /** @max 1000 */
  width: number;
}

export interface LabelTemplateOut {
  canvasData: Record<string, any>;
  createdAt: Date | string;
  description: string;
  dpi: number;
  height: number;
  id: string;
  isOwner: boolean;
  isShared: boolean;
  name: string;
  offsetX: number;
  offsetY: number;
  outputFormat: string;
  ownerId: string;
  preset: string;
  sheetLayout?: LabelmakerSheetLayout | null;
  updatedAt: Date | string;
  width: number;
}

export interface LabelTemplateSummary {
  createdAt: Date | string;
  description: string;
  height: number;
  id: string;
  isOwner: boolean;
  isShared: boolean;
  name: string;
  preset: string;
  /** SheetLayout is the template's own page layout, null when it follows the preset */
  sheetLayout?: LabelmakerSheetLayout | null;
  updatedAt: Date | string;
  width: number;
}

export interface LabelTemplateUpdate {
  canvasData: Record<string, any>;
  /** @maxLength 1000 */
  description: string;
  /**
   * @min 72
   * @max 1200
   */
  dpi: number;
  /** @max 1000 */
  height: number;
  id: string;
  isShared: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /**
   * @min -50
   * @max 50
   */
  offsetX: number;
  /**
   * @min -50
   * @max 50
   */
  offsetY: number;
  outputFormat: "png" | "pdf";
  preset?: string | null;
  /** SheetLayout overrides the preset's page layout. Omitted preserves the stored layout; null follows the preset. */
  sheetLayout?: LabelmakerSheetLayout | null;
  /** @max 1000 */
  width: number;
}

export interface MaintenanceCompletion {
  completedDate: Date | string;
}

export interface MaintenanceEntry {
  actualCost?: number | null;
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  description: string;
  estimatedCost?: number | null;
  id: string;
  legacyCostEligible: boolean;
  name: string;
  scheduledDate: Date | string;
}

export interface MaintenanceEntryCreate {
  actualCost?: number | null;
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  description: string;
  estimatedCost?: number | null;
  name: string;
  scheduledDate: Date | string;
}

export interface MaintenanceEntryUpdate {
  actualCost?: number | null;
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  description: string;
  estimatedCost?: number | null;
  name: string;
  scheduledDate: Date | string;
}

export interface MaintenanceEntryWithDetails {
  actualCost?: number | null;
  appointmentId?: string | null;
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  countsAsSpend: boolean;
  currencyExponent?: number | null;
  description: string;
  effectiveStatus: MaintenanceFilterStatus;
  estimatedCost?: number | null;
  id: string;
  itemID: string;
  itemName: string;
  legacyCostEligible: boolean;
  legacyCostOmitted: boolean;
  name: string;
  providerId?: string | null;
  providerName?: string | null;
  scheduledDate: Date | string;
  serviceCost?: GarageServiceCost | null;
  serviceVisitId?: string | null;
  spendAmount?: number | null;
  timeZone: string;
  today: string;
}

export interface MeterList {
  canWrite: boolean;
  eligible: boolean;
  entityId: string;
  groupId: string;
  hasPrimaryMeter: boolean;
  lifecycle: GarageLifecycle;
  meters: MeterSummary[];
  nextCursor?: string | null;
  timeZone: string;
  today: string;
  units: GarageMeterUnit[];
}

export interface MeterSummary {
  annualUse?: string | null;
  dimension: GarageDimension;
  displayUnit: string;
  id: string;
  mode: GarageMeterMode;
  name: string;
  primary: boolean;
  priorKnown: boolean;
  revision: number;
}

export interface MeterUpdate {
  annualUse?: string | null;
  dimension: GarageDimension;
  displayUnit: string;
  expectedRevision: number;
  mode: GarageMeterMode;
  name: string;
  primary: boolean;
  priorKnown: boolean;
  requestKey: string;
}

export interface MountedUsageGapView {
  end: GarageUsagePoint;
  reason: string;
  start?: GarageUsagePoint | null;
}

export interface MountedUsageView {
  dimension: GarageDimension;
  gapPeriods: MountedUsageGapView[];
  gaps: string[];
  known?: string | null;
  /** Exact rational amount in NormalizedUnit. */
  knownNormalized?: string | null;
  measure: string;
  /** Date of the last confirmed observation used. */
  measuredThrough?: string | null;
  normalizedUnit: string;
  prior?: ComponentPriorUsage | null;
  storedPeriods: GarageMountedUsageStoragePeriod[];
  through: GarageUsagePoint;
  unit: string;
}

export interface NewServicePart {
  manufacturer: string;
  modelNumber: string;
  name: string;
  serialNumber: string;
}

export interface NotifierCreate {
  isActive: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  url: string;
}

export interface NotifierOut {
  createdAt: Date | string;
  groupId: string;
  id: string;
  isActive: boolean;
  name: string;
  updatedAt: Date | string;
  url: string;
  userId: string;
}

export interface NotifierUpdate {
  isActive: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  url?: string | null;
}

export interface OperationUpdate {
  definition: GarageOperationDefinition;
  expectedRevision: number;
  requestKey: string;
  retired: boolean;
}

export interface OwnershipMeasurement {
  quantity: string;
  rate: GarageCurrencyTotal[];
  unit: string;
}

export interface OwnershipPortfolio {
  depreciation: GarageCurrencyTotal[];
  estimated: GarageCurrencyTotal[];
  incomplete: number;
  marketValue: GarageCurrencyTotal[];
  rateVehicles: number;
  rates: OwnershipPortfolioRate[];
  realized: GarageCurrencyTotal[];
  staleValues: number;
  valued: number;
  vehicles: number;
}

export interface OwnershipPortfolioRate {
  rates: GarageCurrencyTotal[];
  unit: string;
  vehicles: number;
}

export interface OwnershipProjectReport {
  actual: GarageCostTotals;
  budget?: GarageCostAmount | null;
  commitments: GarageCurrencyTotal[];
  estimates: GarageCurrencyTotal[];
  id: string;
  itemId: string;
  name: string;
  projected: GarageCurrencyTotal[];
  status: string;
  unpriced: number;
}

export interface OwnershipReport {
  annual: AnnualOwnershipCost[];
  canWrite: boolean;
  currency: string;
  currencyExponent: number;
  disposition?: GarageDisposition | null;
  dispositionProceeds: DispositionProceeds;
  /** False when Disposition only reflects the item's own sale date. */
  dispositionRecorded: boolean;
  events: GarageCostEvent[];
  exclusions: string[];
  groupId: string;
  itemId?: string | null;
  itemUpdatedAt?: string | null;
  lifecycle?: GarageOwnershipLifecycleCost | null;
  maintenanceYtd: GarageCostTotals;
  measurement?: OwnershipMeasurement | null;
  nextOffset?: number | null;
  period: GarageCostPeriod;
  portfolio?: OwnershipPortfolio | null;
  projectAllocationGaps: number;
  projected: GarageCurrencyTotal[];
  projectionGaps: number;
  projects: OwnershipProjectReport[];
  purchase?: GarageCostAmount | null;
  purchaseDate: Date | string;
  /** The stored sale price, also when no sale is recorded yet. */
  recordedSalePrice?: GarageCostAmount | null;
  /** The stored price cannot be part of a sale, so saving one needs another amount. */
  recordedSalePriceInvalid: boolean;
  sale?: GarageCostAmount | null;
  saleDate: string;
  today: string;
  totals: GarageCostTotals;
  valuation?: OwnershipValuation | null;
  valuationStale: boolean;
  valuations: OwnershipValuation[];
  warnings: string[];
}

export interface OwnershipTransactionInput {
  amountMinor?: number | null;
  date: Date | string;
  expectedUpdatedAt: string;
  garageSaleIncludes?: RetainedInstallation[] | null;
  garageSaleKeeps?: RetainedComponent[] | null;
  keepAmount?: boolean | null;
  requestKey: string;
  reviewSale: boolean;
}

export interface OwnershipValuation {
  date: Date | string;
  id?: string | null;
  price: GarageCostAmount;
  revision: number;
  source: string;
}

export interface OwnershipValuationInput {
  amountMinor: number;
  date: Date | string;
  expectedRevision: number;
  requestKey: string;
  source: string;
}

export interface PaginationResultEnrichAttempt {
  items: EnrichAttempt[];
  page: number;
  pageSize: number;
  total: number;
}

export interface PaginationResultEnrichBatch {
  items: EnrichBatch[];
  page: number;
  pageSize: number;
  total: number;
}

export interface PaginationResultEnrichRun {
  items: EnrichRun[];
  page: number;
  pageSize: number;
  total: number;
}

export interface PaginationResultEntityPickerItem {
  items: EntityPickerItem[];
  page: number;
  pageSize: number;
  total: number;
}

export interface PaginationResultEntitySummary {
  items: EntitySummary[];
  page: number;
  pageSize: number;
  total: number;
}

export interface PaginationResultReceiptOut {
  items: ReceiptOut[];
  page: number;
  pageSize: number;
  total: number;
}

export interface PasskeyOut {
  attachment: string;
  backupEligible: boolean;
  backupState: boolean;
  cloneWarning: boolean;
  createdAt: Date | string;
  id: string;
  lastUsedAt?: string | null;
  name: string;
  userId: string;
}

export interface ProviderUpdate {
  contact: string;
  diy: boolean;
  expectedRevision: number;
  location: string;
  name: string;
  notes: string;
  requestKey: string;
  retired: boolean;
}

export interface PublicContact {
  details: string;
  message: string;
}

export interface ReadingCorrection {
  actor: string;
  after: GarageUsageObservation;
  at: string;
  before: GarageUsageObservation;
  historical: boolean;
  id: string;
  reason: string;
}

export interface ReadingCorrectionPage {
  corrections: ReadingCorrection[];
  nextCursor?: string | null;
}

export interface ReadingUpdate {
  at: GarageUsagePoint;
  expectedRevision: number;
  rawValue: string;
  reason?: string | null;
  requestKey: string;
  sourceKey?: string | null;
  transition?: GarageCounterTransition | null;
  tripStart?: GarageUsagePoint | null;
  unit: string;
}

export interface ReadingView {
  at: GarageUsagePoint;
  display: string;
  id: string;
  known: string;
  lifetime: boolean;
  rawValue: string;
  revision: number;
  segmentId: string;
  source: string;
  transition?: GarageCounterTransition | null;
  tripStart?: GarageUsagePoint | null;
  unit: string;
}

export interface ReceiptClaimOut {
  entityId: string;
  entityName: string;
  quantity: number;
}

export interface ReceiptLineOut {
  allocatedDiscount: number;
  claims: ReceiptClaimOut[];
  description: string;
  discount: number;
  id: string;
  lineTotal: number;
  /** LineTotal − AllocatedDiscount */
  net: number;
  page: number;
  position: number;
  quantity: number;
  sku: string;
  /** Quantity − claimed */
  unclaimed: number;
  unitPrice: number;
}

export interface ReceiptOut {
  claimedLines: number;
  createdAt: Date | string;
  currency: string;
  discount: number;
  filename: string;
  id: string;
  kind: string;
  lines: ReceiptLineOut[];
  merchant: string;
  mimeType: string;
  notes: string;
  orderDate: string;
  orderNumber: string;
  parseError: string;
  shipping: number;
  size: number;
  state: string;
  subtotal: number;
  tax: number;
  total: number;
}

export interface ReconcileServiceInput {
  date: Date | string;
  expectedRevision: number;
  reading?: VisitReading | null;
  requestKey: string;
}

export interface RestorationProjectInput {
  budgetMinor?: number | null;
  expectedRevision: number;
  name: string;
  privateNotes: string;
  requestKey: string;
  status: string;
}

export interface RestorationProjectSummary {
  budgetCurrency?: string | null;
  budgetMinor?: number | null;
  id: string;
  name: string;
  revision: number;
  status: string;
}

export interface RestorationProjectView {
  budgetCurrency?: string | null;
  budgetMinor?: number | null;
  documents: WorkDocumentView[];
  groupId: string;
  id: string;
  name: string;
  privateNotes: string;
  revision: number;
  status: string;
  tasks: RestorationTaskView[];
}

export interface RestorationProjectsPage {
  groupId: string;
  nextCursor?: string | null;
  projects: RestorationProjectSummary[];
}

export interface RestorationTaskInput {
  commitmentMinor?: number | null;
  estimateMinor?: number | null;
  evidence: EvidenceLink[];
  expectedRevision: number;
  issueId?: string | null;
  locationId?: string | null;
  name: string;
  partId?: string | null;
  partWanted: string;
  phase: string;
  position: number;
  privateNotes: string;
  progress: number;
  requestKey: string;
  reversal: string;
  sourcing: string;
  status: string;
  storageLabel: string;
  visitId?: string | null;
}

export interface RestorationTaskView {
  commitmentMinor?: number | null;
  estimateMinor?: number | null;
  evidence: EvidenceLink[];
  id: string;
  issueId?: string | null;
  locationId?: string | null;
  name: string;
  partId?: string | null;
  partWanted: string;
  phase: string;
  planningCurrency?: string | null;
  position: number;
  privateNotes: string;
  progress: number;
  reversal: string;
  revision: number;
  sourcing: string;
  status: string;
  storageLabel: string;
  visitId?: string | null;
}

export interface RetainedComponent {
  partId: string;
  revision: number;
}

export interface RetainedInstallation {
  id: string;
  revision: number;
}

export interface ScheduleCompletionUpdate {
  expectedLink?: string | null;
  occurrence: GarageServiceOccurrenceKey;
  requestKey: string;
  serviceLineId: string;
}

export interface ScheduleConditionUpdate {
  afterService: boolean;
  date: Date | string;
  expectedRevision: number;
  indicatedDue: boolean;
  method: string;
  order: number;
  requestKey: string;
  roleId?: string | null;
  signal: string;
  source: string;
  unit: string;
  value: string;
  verified: boolean;
  visitId?: string | null;
}

export interface ScheduleConditionView {
  afterService: boolean;
  date: Date | string;
  id: string;
  indicatedDue: boolean;
  method: string;
  order: number;
  revision: number;
  roleId?: string | null;
  signal: string;
  source: string;
  unit: string;
  value: string;
  verified: boolean;
  visitId?: string | null;
}

export interface ScheduleContextUpdate {
  cancelled: boolean;
  date: Date | string;
  distance: string;
  distanceUnit: string;
  duration: string;
  durationUnit: string;
  expectedRevision: number;
  finishDate: string;
  kind: string;
  name: string;
  occurrence: number;
  repeatDays: number;
  repeatMonths: number;
  requestKey: string;
  seriesDate: string;
  seriesId?: string | null;
  sessionCount: number;
  sessionsClosed: number;
  sessionsOpened: number;
  timeZone: string;
}

export interface ScheduleContextView {
  cancelled: boolean;
  date: Date | string;
  distance: string;
  distanceUnit: string;
  duration: string;
  durationUnit: string;
  finishDate: string;
  id: string;
  kind: string;
  name: string;
  occurrence: number;
  repeatDays: number;
  repeatMonths: number;
  revision: number;
  seriesDate: string;
  seriesId?: string | null;
  sessionCount: number;
  sessionsClosed: number;
  sessionsOpened: number;
  timeZone: string;
}

export interface ScheduleDecisionUpdate {
  kind: GarageServiceDecisionKind;
  occurrence: GarageServiceOccurrenceKey;
  reason: string;
  requestKey: string;
  untilDate: string;
  untilReading?: ScheduleSnoozeReading | null;
  /**
   * UntilUsage is a normalized observed meter total with the specified
   * continuity, independent of the rule's elapsed usage or any projection.
   */
  untilUsage?: GarageServiceSnoozeUsage | null;
}

export interface ScheduleLimitSettings {
  amount: string;
  baselineLifetime: string;
  baselineReadingId?: string | null;
  days: number;
  dimension: GarageDimension;
  leadDays: number;
  leadUsage: string;
  meterId?: string | null;
  months: number;
  sourceAmount: string;
  sourceDays: number;
  sourceMonths: number;
  sourceUnit: string;
  unit: string;
  variant: string;
}

export interface SchedulePlanClone {
  expectedRevision: number;
  name: string;
  requestKey: string;
}

export interface SchedulePlanUpdate {
  basis: GarageServicePlanBasis;
  enabled: boolean;
  expectedRevision: number;
  from: string;
  name: string;
  requestKey: string;
  severeDuty: boolean;
  through: string;
}

export interface SchedulePlanView {
  basis: GarageServicePlanBasis;
  enabled: boolean;
  from: string;
  id: string;
  name: string;
  revision: number;
  rules: ScheduleRuleView[];
  severeDuty: boolean;
  through: string;
}

export interface ScheduleRuleRevisions {
  nextBefore: number;
  rules: ScheduleRuleView[];
}

export interface ScheduleRuleUpdate {
  baseline: GarageServiceDateRange;
  baselineOrder: number;
  baselinePhase: GarageServiceIntervalPhase;
  conditionComparison: GarageServiceConditionComparison;
  conditionSignal: string;
  conditionThreshold: string;
  conditionUnit: string;
  confirmed: boolean;
  effectiveFrom: string;
  eligibleFrom: string;
  expectedRevision: number;
  fixedEarlyDays: number;
  fixedEarlyUsage: string;
  limits: ScheduleLimitSettings[];
  mode: string;
  name: string;
  operationRevision: number;
  requestKey: string;
  retired: boolean;
  ridingOnly: boolean;
  sourceName: string;
  sourceReference: string;
  target: GarageServiceTarget;
  taskDays: number;
}

export interface ScheduleRuleView {
  baseline: GarageServiceDateRange;
  baselineOrder: number;
  baselinePhase: GarageServiceIntervalPhase;
  catalogSource?: CatalogSnapshot | null;
  conditionComparison: GarageServiceConditionComparison;
  conditionSignal: string;
  conditionThreshold: string;
  conditionUnit: string;
  confirmed: boolean;
  effectiveFrom: string;
  eligibleFrom: string;
  fixedEarlyDays: number;
  fixedEarlyUsage: string;
  fixedFirstSlot: number;
  id: string;
  limits: ScheduleLimitSettings[];
  mode: string;
  name: string;
  operationRevision: number;
  planId: string;
  retired: boolean;
  revision: number;
  revisionId: string;
  ridingOnly: boolean;
  sourceName: string;
  sourceReference: string;
  target: GarageServiceTarget;
  taskDays: number;
}

export interface ScheduleSnoozeReading {
  meterId: string;
  quantity: string;
  unit: string;
}

export interface ServiceAnswerSuggestion {
  answers: Record<string, GarageServiceAnswer>;
  date: Date | string;
}

export interface ServiceAppointmentCompletion {
  expectedRevision: number;
  performed: AppointmentPerformedWork[];
  requestKey: string;
  visit: ServiceVisitInput;
}

export interface ServiceAppointmentPage {
  bookedTargets?: BookingTarget[] | null;
  items: ServiceAppointmentView[];
  nextCursor?: string | null;
}

export interface ServiceAppointmentUpdate {
  expectedRevision: number;
  name: string;
  notes: string;
  requestKey: string;
  scheduledDate: Date | string;
  targets: GarageServiceOccurrenceKey[];
}

export interface ServiceAppointmentView {
  entryId: string;
  id: string;
  itemId: string;
  name: string;
  notes: string;
  revision: number;
  scheduledDate: Date | string;
  state: string;
  targets: ServiceAppointmentWorkView[];
  visitId?: string | null;
}

export interface ServiceAppointmentWorkView {
  available: boolean;
  expectedLink?: string | null;
  id: string;
  name: string;
  occurrence: GarageServiceOccurrenceKey;
  outcome: string;
  performedLineId?: string | null;
  target: GarageServiceTarget;
}

export interface ServiceCommand {
  expectedRevision: number;
  requestKey: string;
}

export interface ServiceComponentTarget {
  installationId?: string | null;
  partId: string;
}

export interface ServiceHistoryPage {
  canWrite: boolean;
  currency: string;
  currencyExponent: number;
  groupId: string;
  historical: HistoricalService[];
  itemId: string;
  lifecycle: GarageLifecycle;
  nextHistorical?: string | null;
  nextVisit?: string | null;
  timeZone: string;
  today: string;
  visits: ServiceVisit[];
}

export interface ServiceInvoiceInput {
  currency: string;
  details?: InvoiceReceiptInput[] | null;
  evidence: EvidenceLink[];
  expectedRevision: number;
  items: ServiceInvoiceItem[];
  number: string;
  providerId?: string | null;
  requestKey: string;
  totalMinor: number;
}

export interface ServiceInvoiceItem {
  itemId: string;
  visit: ServiceVisitInput;
  visitId?: string | null;
}

export interface ServiceInvoiceView {
  currency: string;
  currencyExponent: number;
  details: InvoiceReceiptView[];
  evidence: EvidenceLink[];
  id: string;
  number: string;
  providerId?: string | null;
  providerName?: string | null;
  revision: number;
  totalMinor: number;
  visits: ServiceVisit[];
}

export interface ServiceLineInput {
  amountMinor?: number | null;
  answers: Record<string, GarageServiceAnswer>;
  discountMinor?: number | null;
  followUp: boolean;
  laborMinor?: number | null;
  lineId?: string | null;
  notes: string;
  operationKey: string;
  operationRevision: number;
  partActions?: ServicePartAction[] | null;
  partsMinor?: number | null;
  physicalTarget?: ServiceComponentTarget | null;
  relatedLine?: ServiceLineRelation | null;
  roleId?: string | null;
  stock?: ServiceStockUse[] | null;
}

export interface ServiceLineRelation {
  index?: number | null;
}

export interface ServiceLineView {
  amountMinor?: number | null;
  answers: Record<string, GarageServiceAnswer>;
  definition: GarageOperationDefinition;
  discountMinor?: number | null;
  displayLabel?: string | null;
  followUp: boolean;
  id: string;
  labelVariant?: string | null;
  laborMinor?: number | null;
  lineId?: string | null;
  lineKind: string;
  notes: string;
  operationKey: string;
  operationRevision: number;
  order: number;
  partActions?: ServicePartAction[] | null;
  partsMinor?: number | null;
  physicalTarget?: ServiceComponentTarget | null;
  relatedLine?: ServiceLineRelation | null;
  relatedLineId?: string | null;
  roleId?: string | null;
  stock?: ServiceStockUse[] | null;
}

export interface ServiceOperation {
  action: string;
  aliases?: string[] | null;
  category: string;
  component: string;
  custom: boolean;
  displayLabel?: string | null;
  effect: string;
  fields: GarageServiceField[];
  key: string;
  kinds?: string[] | null;
  label: string;
  labelVariant?: string | null;
  positions?: string[] | null;
  retired: boolean;
  revision: number;
  suggested: boolean;
}

export interface ServicePackageInput {
  expectedRevision: number;
  kinds: string[];
  name: string;
  requestKey: string;
  retired: boolean;
  steps: ServicePackageStep[];
}

export interface ServicePackageStep {
  label: string;
  operation: string;
  optional: boolean;
  position: string;
  quantity: number;
}

export interface ServicePackageView {
  custom: boolean;
  id: string;
  kinds: string[];
  name: string;
  retired: boolean;
  revision: number;
  steps: ServicePackageStep[];
}

export interface ServicePartAction {
  adapterId?: string | null;
  expectedRevision: number;
  installationId?: string | null;
  kind: GarageInstallationActionKind;
  newPart?: NewServicePart | null;
  order: number;
  partId?: string | null;
  readings?: InstallationReadingInput[] | null;
  time: string;
}

export interface ServiceProvider {
  contact?: string | null;
  diy: boolean;
  id: string;
  location?: string | null;
  name: string;
  notes?: string | null;
  retired: boolean;
  revision: number;
}

export interface ServiceReadingView {
  dimension: string;
  id: string;
  meterId: string;
  unit: string;
  value: string;
}

export interface ServiceRole {
  component: string;
  id: string;
  name: string;
  position?: string | null;
  retired: boolean;
  revision: number;
}

export interface ServiceScheduleSnapshot {
  canWrite: boolean;
  conditions: ScheduleConditionView[];
  contexts: ScheduleContextView[];
  enabled: boolean;
  groupId: string;
  itemId: string;
  lifecycle: GarageLifecycle;
  plans: SchedulePlanView[];
  previewRuleId?: string | null;
  projectionLimited: boolean;
  statuses: GarageServicePlanProgress[];
  timeZone: string;
  today: string;
  upcoming: GarageServiceUpcomingGroup[];
}

export interface ServiceStockUse {
  existingPurchase: boolean;
  itemId: string;
  quantity: string;
}

export interface ServiceUpcomingItem {
  itemId: string;
  name: string;
  projectionLimited: boolean;
  upcoming: GarageServiceUpcomingGroup[];
}

export interface ServiceUpcomingPage {
  enabled: boolean;
  groupId: string;
  items: ServiceUpcomingItem[];
  nextCursor?: string | null;
  today: string;
}

export interface ServiceVisit {
  conversionSource?: string | null;
  converted?: GarageCostAmount | null;
  costKind: string;
  currency?: string | null;
  currencyExponent: number;
  date: Date | string;
  entryId: string;
  evidence: EvidenceLink[];
  id: string;
  invoiceId?: string | null;
  invoiceNumber?: string | null;
  itemId: string;
  lines: ServiceLineView[];
  notes: string;
  payer: string;
  providerId?: string | null;
  providerName?: string | null;
  reading?: ServiceReadingView | null;
  revision: number;
  sourceHistoryId?: string | null;
  title: string;
  totalMinor?: number | null;
  unallocatedMinor?: number | null;
}

export interface ServiceVisitInput {
  confirmLegacyDate: boolean;
  conversionSource?: string | null;
  converted?: GarageCostAmount | null;
  costKind: string;
  currency?: string | null;
  date: Date | string;
  evidence: EvidenceLink[];
  expectedRevision: number;
  invoiceNumber: string;
  legacyEntryId?: string | null;
  lines: ServiceLineInput[];
  notes: string;
  payer: string;
  providerId?: string | null;
  reading?: VisitReading | null;
  replaceReceiptLines?: boolean | null;
  requestKey: string;
  title: string;
  totalMinor?: number | null;
}

export interface TagCreate {
  color: string;
  description: string;
  icon: string;
  /**
   * IsVehicle counts items with this tag, or a tag under it, as vehicles.
   * Garage vehicles always count as vehicles and need no tag.
   */
  isVehicle?: boolean | null;
  /** @minLength 1 */
  name: string;
  parentId?: string | null;
}

export interface TagOut {
  children: TagSummary[];
  color: string;
  createdAt: Date | string;
  description: string;
  icon: string;
  id: string;
  isVehicle: boolean;
  /**
   * ItemCount is the number of unarchived items with this tag or a tag
   * under it. Only filled in by the tag list.
   */
  itemCount?: number | null;
  name: string;
  parent?: TagSummary | null;
  parentId?: string | null;
  updatedAt: Date | string;
}

export interface TagSummary {
  color: string;
  createdAt: Date | string;
  description: string;
  icon: string;
  id: string;
  isVehicle: boolean;
  /**
   * ItemCount is the number of unarchived items with this tag or a tag
   * under it. Only filled in by the tag list.
   */
  itemCount?: number | null;
  name: string;
  parentId?: string | null;
  updatedAt: Date | string;
}

export interface TagUpdate {
  color: string;
  description: string;
  icon: string;
  id: string;
  /** IsVehicle is left unchanged when nil. */
  isVehicle?: boolean | null;
  /** @minLength 1 */
  name: string;
  parentId?: string | null;
}

export interface TemplateField {
  booleanValue?: boolean | null;
  id: string;
  name: string;
  numberValue?: number | null;
  textValue: string;
  timeValue?: string | null;
  type: string;
}

export interface TemplateLocationSummary {
  id: string;
  name: string;
}

export interface TemplateTagSummary {
  id: string;
  name: string;
}

export interface TireSetView {
  breakInDistance: string;
  breakInUnit: string;
  construction: string;
  direction: string;
  itemId: string;
  kind: string;
  layout: string;
  lifecycle: GarageLifecycle;
  loadRating: string;
  manufactureCode: string;
  manufacturedOn: string;
  mount?: InstallationView | null;
  name: string;
  positions: string[];
  rearSize: string;
  revision: number;
  size: string;
  speedRating: string;
  startingDistance?: WheelStartingDistance | null;
  storage?: VehicleLocation | null;
  warrantyDistance: string;
  warrantyMonths: number;
  warrantyNotes: string;
  warrantyUnit: string;
}

export interface TireSetsPage {
  canWrite: boolean;
  groupId: string;
  layout: string;
  mountedSets: TireSetView[];
  nextCursor?: string | null;
  positions: WheelPositionView[];
  tireSets: TireSetView[];
  today: string;
}

export interface TotalsByOrganizer {
  id: string;
  name: string;
  total: number;
}

export interface TreeItem {
  children: TreeItem[];
  color?: string | null;
  /**
   * ContainedItemCount is how many owned item records are in a location or in
   * any location inside it. Archived, sold and disposed items are listed in
   * the tree but not counted. Locations only.
   */
  containedItemCount?: number | null;
  /**
   * HasListedItems includes archived, sold and disposed items at any depth,
   * even when item nodes are omitted. Locations only.
   */
  hasListedItems?: boolean | null;
  icon?: string | null;
  id: string;
  name: string;
  type: string;
}

export interface UsagePage {
  entityId: string;
  forecast?: GarageUsageForecast | null;
  groupId: string;
  latest?: ReadingView | null;
  lifecycle: GarageLifecycle;
  meter: MeterSummary;
  nextCursor?: string | null;
  readings: ReadingView[];
  stale: boolean;
}

export interface UserOut {
  defaultGroupId: string;
  email: string;
  groupIds: string[];
  hasPassword: boolean;
  id: string;
  isSuperuser: boolean;
  name: string;
  oidcIssuer: string;
  oidcSubject: string;
}

export interface UserUpdate {
  email: string;
  name: string;
}

export interface ValueItem {
  asOf: string;
  id: string;
  isVehicle: boolean;
  locationId?: string | null;
  name: string;
  quantity: number;
  tagIds: string[];
  value?: number | null;
  valueSource: "estimate" | "purchase_price" | "";
  withSubItems?: ValueSubItemTotal | null;
}

export interface ValueLocation {
  id: string;
  name: string;
  parentId?: string | null;
}

export interface ValueOverTime {
  end: string;
  entries: ValueOverTimeEntry[];
  start: string;
  valueAtEnd: number;
  valueAtStart: number;
}

export interface ValueOverTimeEntry {
  date: Date | string;
  name: string;
  value: number;
}

export interface ValueReport {
  history: ValueSnapshot[];
  items: ValueItem[];
  locations: ValueLocation[];
  tags: ValueTag[];
}

export interface ValueSnapshot {
  basis: "value" | "estimates" | "imported";
  date: Date | string;
  estimated?: number | null;
  household?: number | null;
  itemCount: number;
  total: number;
}

export interface ValueSnapshotImport {
  date: Date | string;
  /** @min 0 */
  household?: number | null;
  /** @min 0 */
  itemCount: number;
  /** @min 0 */
  total: number;
}

export interface ValueSubItemTotal {
  includesPurchasePrices: boolean;
  value?: number | null;
}

export interface ValueTag {
  color: string;
  icon: string;
  id: string;
  isVehicle: boolean;
  name: string;
  parentId?: string | null;
}

export interface VehicleActivity {
  at: string;
  dateFrom?: string | null;
  dateTo?: string | null;
  kind: string;
  name?: string | null;
  /**
   * How exact the event's date is, and the days it falls between when it is a
   * partial date. At is then only the time it was recorded.
   */
  precision?: string | null;
}

export interface VehicleDetail {
  activity: VehicleActivity[];
  canEnable: boolean;
  canWrite: boolean;
  currency: string;
  disposition?: GarageDispositionFields | null;
  enabled: boolean;
  entityId: string;
  estimatedMarketValue?: number | null;
  groupId: string;
  hasIssueHistory: boolean;
  itemSerial?: string | null;
  kind?: string | null;
  lifecycle: GarageLifecycle;
  location?: VehicleLocation | null;
  manufacturer: string;
  model: string;
  modelYear?: number | null;
  name: string;
  openIssues: number;
  pendingMaintenance: number;
  pendingSchedules: number;
  photoId?: string | null;
  profile?: VehicleProfileData | null;
  purchasePrice: number;
  scheduleProjectionLimited: boolean;
  timeZone: string;
}

export interface VehicleIdentifiers {
  frameNumber: string;
  itemSerial: string;
  vin: string;
}

export interface VehicleListEntry {
  entityId: string;
  item?: EntitySummary | null;
  kind?: string | null;
  lifecycle: GarageLifecycle;
  manufacturer: string;
  model: string;
  modelYear?: number | null;
  name: string;
  openIssues: number;
}

export interface VehicleLocation {
  id: string;
  name: string;
}

export interface VehiclePage {
  canWrite: boolean;
  enabled: boolean;
  groupId: string;
  nextCursor?: string | null;
  vehicles: VehicleListEntry[];
}

export interface VehicleProfileData {
  capabilities: GarageVehicleCapabilities;
  definitionVersion: number;
  drivetrain: string;
  editable: boolean;
  generation: string;
  identifiers?: VehicleIdentifiers | null;
  kind: string;
  market: string;
  /**
   * @min 1800
   * @max 2200
   */
  modelYear?: number | null;
  paintCode: string;
  powertrain: string;
  revision: number;
  trim: string;
}

export interface VehicleReview {
  warnings: string[];
}

export interface VehicleUpdate {
  capabilities?: GarageVehicleCapabilities | null;
  drivetrain: string;
  /** @min 0 */
  expectedRevision: number;
  frameNumber: string;
  generation: string;
  kind: string;
  market: string;
  /**
   * @min 1800
   * @max 2200
   */
  modelYear?: number | null;
  paintCode: string;
  powertrain: string;
  requestKey: string;
  reviewIdentifiers: boolean;
  trim: string;
  vin: string;
}

export interface VisitReading {
  confirmSameDay: boolean;
  meterId?: string | null;
  observation?: GarageUsageObservation | null;
  readingId?: string | null;
}

export interface WheelFitmentChange {
  adapterId?: string | null;
  at: GarageUsagePoint;
  end?: GarageUsagePoint | null;
  expectedRevision: number;
  fitLineId?: string | null;
  fitOdometerHost?: string | null;
  fitReadings?: InstallationReadingInput[] | null;
  hostId?: string | null;
  installationId?: string | null;
  kind: GarageInstallationActionKind;
  observed: boolean;
  partId: string;
  position: string;
  removalLineId?: string | null;
  removalOdometerHost?: string | null;
  removalReadings?: InstallationReadingInput[] | null;
  roleId?: string | null;
}

export interface WheelFitmentInput {
  changes: WheelFitmentChange[];
  confirmWarnings: boolean;
  odometers?: WheelOdometer[] | null;
  reason: string;
  requestKey: string;
  rotate: boolean;
}

export interface WheelFitmentView {
  changes: InstallationView[];
  id?: string | null;
  scheduleImpact?: InstallationScheduleImpact[] | null;
  warnings: string[];
}

export interface WheelItemInput {
  breakInDistance: string;
  breakInUnit: string;
  construction: string;
  direction: string;
  expectedRevision: number;
  kind: string;
  layout: string;
  loadRating: string;
  manufactureCode: string;
  manufacturedOn: string;
  positions: string[];
  rearSize: string;
  requestKey: string;
  size: string;
  speedRating: string;
  startingDistance?: WheelStartingDistance | null;
  /**
   * Older clients may echo recorded warranty facts. Only coverage commands can
   * introduce new warranty terms.
   */
  warrantyDistance?: string | null;
  warrantyMonths?: number | null;
  warrantyNotes?: string | null;
  warrantyUnit?: string | null;
}

export interface WheelItemView {
  breakInDistance: string;
  breakInUnit: string;
  construction: string;
  direction: string;
  itemId: string;
  kind: string;
  layout: string;
  lifecycle: GarageLifecycle;
  loadRating: string;
  manufactureCode: string;
  manufacturedOn: string;
  name: string;
  positions: string[];
  rearSize: string;
  revision: number;
  size: string;
  speedRating: string;
  startingDistance?: WheelStartingDistance | null;
  storage?: VehicleLocation | null;
  warrantyDistance: string;
  warrantyMonths: number;
  warrantyNotes: string;
  warrantyUnit: string;
}

export interface WheelMeasurementInput {
  at: GarageUsagePoint;
  basis: string;
  expectedRevision: number;
  kind: string;
  lineId?: string | null;
  location: string;
  position: string;
  positionOnly: boolean;
  reason: string;
  requestKey: string;
  tireId?: string | null;
  unit: string;
  value: string;
}

export interface WheelMeasurementPage {
  measurements: WheelMeasurementView[];
  nextCursor?: string | null;
}

export interface WheelMeasurementView {
  at: GarageUsagePoint;
  basis: string;
  canonicalUnit: string;
  canonicalValue: string;
  id: string;
  itemId: string;
  kind: string;
  lineId?: string | null;
  location: string;
  position: string;
  revision: number;
  roleId?: string | null;
  tireId?: string | null;
  unit: string;
  value: string;
  visitId?: string | null;
}

export interface WheelOdometer {
  confirmSameDay: boolean;
  hostId: string;
  meterId?: string | null;
  observation?: GarageUsageObservation | null;
  readingId?: string | null;
}

export interface WheelPositionItemView {
  actionId?: string | null;
  adapterId?: string | null;
  end?: GarageUsagePoint | null;
  endReadings: InstallationReadingInput[];
  fitLineId?: string | null;
  hostId: string;
  hostName: string;
  id: string;
  kind: string;
  observed: boolean;
  partId: string;
  partName: string;
  removeLineId?: string | null;
  revision: number;
  roleId?: string | null;
  roleName?: string | null;
  size: string;
  start: GarageUsagePoint;
  startReadings: InstallationReadingInput[];
  undoActionId?: string | null;
  voided: boolean;
}

export interface WheelPositionView {
  mounted: WheelPositionItemView[];
  position: string;
  setId?: string | null;
}

export interface WheelStartingDistance {
  complete: boolean;
  unit: string;
  value: string;
}

export interface WorkDocumentInput {
  documentId: string;
  requestKey: string;
}

export interface WorkDocumentView {
  attachmentId: string;
  category: string;
  documentId: string;
  id: string;
  originalItemId: string;
  title: string;
}

export interface SearchIndexCounts {
  enabled: boolean;
  indexed: number;
  noSignal: number;
  ready: boolean;
  stale: number;
  total: number;
  worker: SearchIndexWorkerProgress;
}

export interface SearchIndexProgress {
  build: AiJobProgress;
  enabled: boolean;
  experimental: boolean;
  photos: SearchIndexCounts;
  text: SearchIndexCounts;
}

export interface SearchIndexWorkerProgress {
  failure:
    | "provider_access"
    | "rate_limited"
    | "provider_unavailable"
    | "provider_rejected"
    | "timeout"
    | "index_limit"
    | "index_error";
  lastAttemptAt: string;
  lastSuccessAt: string;
  nextRetryAt: string;
  state: "idle" | "queued" | "working" | "backing_off" | "blocked";
}

export interface AttachmentUploadResponse {
  /** AIDescription is written only by enrichment. It can be cleared, not edited. */
  aiDescription: string;
  archived: boolean;
  /** @example "0" */
  assetId: string;
  attachmentId: string;
  attachments: ItemAttachment[];
  /** Child locations (for entities whose entity_type.is_location = true). */
  children: EntitySummary[];
  /**
   * ContainedItemCount is how many owned item records are in a location or
   * in any location inside it: not archived, sold or disposed of. Populated
   * when querying locations; absent when it is not available.
   */
  containedItemCount?: number | null;
  createdAt: Date | string;
  /** CreatedFieldIDs is returned by PUT for new fields with a clientRef. */
  createdFieldIds?: Record<string, string> | null;
  deduplicated: boolean;
  description: string;
  differences: string[];
  dispositionRecorded?: boolean | null;
  entityType?: EntityTypeSummary | null;
  estimatedMarketValue?: number | null;
  /** Estimated Used-Market Value */
  estimatedMarketValueDate: Date | string;
  estimatedMarketValueJustification: string;
  fields: EntityFieldData[];
  id: string;
  imageId?: string | null;
  insured: boolean;
  /**
   * ItemCount is the summed quantity of the unarchived items stored
   * directly in a location, populated when querying locations.
   */
  itemCount: number;
  /** Warranty */
  lifetimeWarranty: boolean;
  /**
   * Location is resolved: this entity's own location, else the nearest
   * location ancestor. Read-only — write via LocationID.
   */
  location?: EntitySummary | null;
  /**
   * LocationID is set only when this entity has its own location, nil when
   * inherited. Same name as the EntityUpdate field so a GET/PUT round trip
   * doesn't pin an inherited location or drop an explicit one.
   */
  locationId?: string | null;
  manufacturer: string;
  matchingAttachmentIds: string[];
  modelNumber: string;
  name: string;
  /** Extras */
  notes: string;
  notifyWarrantyExpiration: boolean;
  originalFilenameUnknown: boolean;
  parent?: EntitySummary | null;
  /** ProductBarcode holds the canonical digits of the item's product code. */
  productBarcode: string;
  /** Purchase */
  purchaseDate: Date | string;
  purchaseFrom: string;
  purchasePrice: number;
  /**
   * PurchasePriceKnown marks a price of 0 as a real one. Without it 0 means
   * that no price was recorded. Any other price is known either way.
   */
  purchasePriceKnown: boolean;
  quantity: number;
  serialNumber: string;
  sha256: string;
  /** Sold */
  soldDate: Date | string;
  soldNotes: string;
  soldPrice: number;
  soldPriceKnown: boolean;
  soldTo: string;
  syncChildEntityLocations: boolean;
  tags: TagSummary[];
  thumbnailId?: string | null;
  /**
   * TotalPrice is what the owned items in this entity's subtree are worth:
   * each one's market estimate, or else its purchase price.
   */
  totalPrice?: number | null;
  /**
   * TotalPriceKnown reports whether any of them has a known value. When none
   * has, a TotalPrice of 0 says nothing about what they are worth.
   */
  totalPriceKnown?: boolean | null;
  updatedAt: Date | string;
  warrantyDetails: string;
  warrantyExpires: Date | string;
}

export interface CaptureAcceptance {
  confirmationId: string;
  count: number;
}

export interface CaptureAppointmentDecision {
  expectedRevision: number;
  id: string;
  performed: AppointmentPerformedWork[];
  requestKey: string;
  visit: ServiceVisitInput;
}

export interface CaptureCSVInput {
  attachmentId: string;
  documentId?: string | null;
  mapping: Record<string, string>;
}

export interface CaptureConfirmation {
  decisions: CaptureDecision[];
  rejected?: InvoiceRejection[] | null;
  requestKey: string;
  reuse?: InvoiceReuse | null;
  reviewed: boolean;
  reviewedNumber?: string | null;
}

export interface CaptureDecision {
  appointment?: CaptureAppointmentDecision | null;
  disposition?: DispositionInput | null;
  history?: HistoricalServiceInput | null;
  reading?: GarageUsageObservation | null;
  /** Row is the original CSV line number. Document decisions use zero. */
  row: number;
  visit?: ServiceVisitInput | null;
}

export interface CaptureDraftView {
  attachmentId: string;
  csvRows: CaptureCSVRow[];
  documentId?: string | null;
  expiresAt: Date | string;
  fields: DocextractField[];
  flow: string;
  headers: string[];
  id: string;
  itemUpdatedAt?: string | null;
  model: string;
  originalItemId: string;
  pages: number[];
  provider: string;
  task: string;
  warnings: string[];
}

export interface CaptureOptions {
  invoice: ConfigCaptureModel[];
  odometer: ConfigCaptureModel[];
  template: string;
}

export interface CapturePreview {
  attachmentId: string;
  documentId?: string | null;
  imagePages: number[];
  model: string;
  pageCount: number;
  pages: number[];
  provider: string;
  recipient: string;
  sourceTitle: string;
  task: string;
  textPages: number[];
  token: string;
}

export interface CaptureRun {
  attachmentId: string;
  consent: boolean;
  documentId?: string | null;
  model: string;
  pages: number[];
  provider: string;
  task: string;
  token: string;
}

export interface CaptureSelection {
  attachmentId: string;
  documentId?: string | null;
  model: string;
  pages: number[];
  task: string;
}

export interface Estimate {
  blocked: string;
  ceilingMicros: number;
  items: number;
  perItemMicros: number;
  skipped: number;
  stages: SpecStage[];
  unlimited: boolean;
  unpriced: SpecStage[];
}

export interface GarageBuyerDownload {
  attachmentIds?: string[] | null;
  build: boolean;
  from: string;
  identifiers: boolean;
  identity: boolean;
  previewToken: string;
  privateNotes: boolean;
  provenance: boolean;
  provider: boolean;
  reading: boolean;
  retainedParts: boolean;
  titles: boolean;
  to: string;
}

export interface GarageExpenseView {
  amountMinor?: number | null;
  attachmentId?: string | null;
  category: GarageCostCategory;
  conversionSource: string;
  converted?: GarageCostAmount | null;
  coverageTermId?: string | null;
  creditVisitId?: string | null;
  currency: string;
  currencyExponent: number;
  date: Date | string;
  id: string;
  itemId: string;
  kind: string;
  notes: string;
  projectId?: string | null;
  purchaseItemId?: string | null;
  renewalTermId?: string | null;
  revision: number;
  title: string;
}

export interface GarageOwnershipWrite {
  id: string;
}

export interface InvoiceReuse {
  attachmentId: string;
  number: string;
  revision: number;
  visitId: string;
}

export interface InvoiceSearch {
  number: string;
  offset: number;
  provider: string;
}

export interface IssueWriteResult {
  id: string;
}

export interface ItemStatus {
  attempts?: EnrichAttempt[] | null;
  questions: EnrichQuestion[];
  run?: EnrichRun | null;
  value: SavedValue;
}

export interface Latest {
  date: Date | string;
  version: string;
}

export interface RevalueInput {
  dryRun: boolean;
  silent: boolean;
}

export interface RevaluePreview {
  blocked: string;
  capped: boolean;
  count: number;
  estimate: Estimate;
}

export interface SavedValue {
  amount: number;
  basis: string;
  currency: string;
  date: Date | string;
  lines: string[];
  links: string[];
}

export interface ScheduleWriteResult {
  id: string;
}

export interface StartInput {
  dryRun: boolean;
  explicit: boolean;
  force: boolean;
  itemIds: string[];
  profiles: Record<string, string>;
  silent: boolean;
  stages: SpecStage[];
}

export interface TagModel {
  fields: string[];
  flow: string;
  model: string;
  provider: string;
  recipient: string;
  review: boolean;
  vision: boolean;
}

export interface UserRegistration {
  email: string;
  name: string;
  password: string;
  token: string;
}

export interface WorkloadIdentityConfigOut {
  allowedIssuers: string[];
  enabled: boolean;
  /** MaxTokenLifetimeSeconds is the longest an exchanged token can live. */
  maxTokenLifetimeSeconds: number;
}

export interface SourcesSourceInfo {
  credentials: string[];
  name: string;
  needsSecret: boolean;
  perSecond: number;
  priceMicros: number;
  pricing: string;
  receives: string[];
}

export interface AICredential {
  secret: string;
  version: number;
}

export interface AIDraft {
  draft: AiSettings;
  version: number;
}

export interface AIOverride {
  field: string;
  reason: string;
  value: string;
  version: number;
}

export interface AIPlan {
  rollback: boolean;
  version: number;
}

export interface AIProbe {
  consent: boolean;
  feature: string;
  profiles: string[];
  version: number;
}

export interface AIQueued {
  queued: boolean;
}

export interface AIRefresh {
  draft: boolean;
  force: boolean;
}

export interface AIVersion {
  version: number;
}

export interface APISummary {
  allowRegistration: boolean;
  build: Build;
  demo: boolean;
  health: boolean;
  labelPrinting: boolean;
  latest: Latest;
  /** MB */
  maxUploadSize: number;
  message: string;
  oidc: OIDCStatus;
  passkeys: PasskeyStatus;
  telemetry: TelemetryStatus;
  title: string;
  versions: string[];
}

export interface ActionAmountResult {
  completed: number;
}

export interface AttachmentCatalogResponse {
  architectures: string[];
  builtins: AttachmentcatalogCategory[];
  canManage: boolean;
  custom: AttachmentCategoryView[];
  dateKinds: string[];
  groups: string[];
  operatingSystems: string[];
  platforms: string[];
  profiles: AttachmentcatalogProfile[];
}

export interface AttachmentCategoryResponse {
  archived?: boolean;
  group: string;
  heading?: string;
  id: string;
  label?: string;
  name?: string;
  revision?: number;
}

export interface Build {
  buildTime: string;
  commit: string;
  version: string;
}

export interface CableMemberAccess {
  readOnly: boolean;
}

export interface ChangePassword {
  current: string;
  new: string;
}

export interface CopyBarcodesOptions {
  /** @maxLength 255 */
  field: string;
}

export interface CreateRequest {
  name: string;
}

export interface EnrichAnswerAll {
  choice: string;
  key: string;
}

export interface EnrichSecret {
  value: string;
}

export interface EnrichSecrets {
  values: Record<string, string>;
}

export interface EntityTemplateCreateItemRequest {
  description: string;
  /**
   * EntityTypeID is the entity type selected by the user. When set it takes
   * precedence; when empty the repository falls back to the group's default.
   */
  entityTypeId: string;
  fields?: EntityFieldData[] | null;
  locationId?: string | null;
  manufacturer?: string | null;
  modelNumber?: string | null;
  /** @minLength 1 */
  name: string;
  parentId: string;
  /**
   * ProductBarcode: omitted uses the template's "Product Barcode" field when it
   * holds one valid code; "" creates the item with no barcode.
   * @maxLength 64
   */
  productBarcode?: string | null;
  quantity: number;
  tagIds: string[];
}

export interface ExternalAttachmentResponse {
  /** AIDescription is written only by enrichment. It can be cleared, not edited. */
  aiDescription: string;
  archived: boolean;
  /** @example "0" */
  assetId: string;
  attachmentId: string;
  attachments: ItemAttachment[];
  /** Child locations (for entities whose entity_type.is_location = true). */
  children: EntitySummary[];
  /**
   * ContainedItemCount is how many owned item records are in a location or
   * in any location inside it: not archived, sold or disposed of. Populated
   * when querying locations; absent when it is not available.
   */
  containedItemCount?: number | null;
  createdAt: Date | string;
  /** CreatedFieldIDs is returned by PUT for new fields with a clientRef. */
  createdFieldIds?: Record<string, string> | null;
  description: string;
  dispositionRecorded?: boolean | null;
  entityType?: EntityTypeSummary | null;
  estimatedMarketValue?: number | null;
  /** Estimated Used-Market Value */
  estimatedMarketValueDate: Date | string;
  estimatedMarketValueJustification: string;
  fields: EntityFieldData[];
  id: string;
  imageId?: string | null;
  insured: boolean;
  /**
   * ItemCount is the summed quantity of the unarchived items stored
   * directly in a location, populated when querying locations.
   */
  itemCount: number;
  /** Warranty */
  lifetimeWarranty: boolean;
  /**
   * Location is resolved: this entity's own location, else the nearest
   * location ancestor. Read-only — write via LocationID.
   */
  location?: EntitySummary | null;
  /**
   * LocationID is set only when this entity has its own location, nil when
   * inherited. Same name as the EntityUpdate field so a GET/PUT round trip
   * doesn't pin an inherited location or drop an explicit one.
   */
  locationId?: string | null;
  manufacturer: string;
  matchingAttachmentIds: string[];
  modelNumber: string;
  name: string;
  /** Extras */
  notes: string;
  notifyWarrantyExpiration: boolean;
  parent?: EntitySummary | null;
  /** ProductBarcode holds the canonical digits of the item's product code. */
  productBarcode: string;
  /** Purchase */
  purchaseDate: Date | string;
  purchaseFrom: string;
  purchasePrice: number;
  /**
   * PurchasePriceKnown marks a price of 0 as a real one. Without it 0 means
   * that no price was recorded. Any other price is known either way.
   */
  purchasePriceKnown: boolean;
  quantity: number;
  serialNumber: string;
  /** Sold */
  soldDate: Date | string;
  soldNotes: string;
  soldPrice: number;
  soldPriceKnown: boolean;
  soldTo: string;
  syncChildEntityLocations: boolean;
  tags: TagSummary[];
  thumbnailId?: string | null;
  /**
   * TotalPrice is what the owned items in this entity's subtree are worth:
   * each one's market estimate, or else its purchase price.
   */
  totalPrice?: number | null;
  /**
   * TotalPriceKnown reports whether any of them has a known value. When none
   * has, a TotalPrice of 0 says nothing about what they are worth.
   */
  totalPriceKnown?: boolean | null;
  updatedAt: Date | string;
  warrantyDetails: string;
  warrantyExpires: Date | string;
}

export interface ForgotPasswordRequest {
  /** @example "user@example.com" */
  email: string;
}

export interface GroupAcceptInvitationResponse {
  id: string;
  name: string;
}

export interface GroupInvitation {
  expiresAt: Date | string;
  id: string;
  token: string;
  uses: number;
}

export interface GroupInvitationCreate {
  expiresAt: Date | string;
  /**
   * @min 1
   * @max 100
   */
  uses: number;
}

export interface InboxAct {
  /** @maxLength 96 */
  action: string;
  /** @maxLength 96 */
  id: string;
}

export interface InboxCount {
  count: number;
}

export interface InboxDismiss {
  /** @maxLength 96 */
  id: string;
}

export interface InboxSnooze {
  /**
   * @min 1
   * @max 30
   */
  days: number;
  /** @maxLength 96 */
  id: string;
}

export interface LabelPreviewDimensions {
  /**
   * @min 72
   * @max 1200
   */
  dpi: number;
  /**
   * mm
   * @max 1000
   */
  height: number;
  /**
   * mm
   * @max 1000
   */
  width: number;
}

export interface LabelPrintItem {
  id: string;
  /** Number of copies for this item */
  quantity: number;
}

export interface LabelPrintLocation {
  id: string;
  /** Number of copies for this location */
  quantity: number;
}

export interface LabelTemplatePrintLocationsRequest {
  /** Default copies per label */
  copies: number;
  /** Simple list (1 copy each) */
  locationIds: string[];
  /** Locations with individual quantities */
  locations: LabelPrintLocation[];
}

export interface LabelTemplatePrintRequest {
  /** Default copies per label (used if item.quantity is 0) */
  copies: number;
  /** Simple list (1 copy each) - for backward compatibility */
  itemIds: string[];
  /** Items with individual quantities */
  items: LabelPrintItem[];
}

export interface LabelTemplatePrintResponse {
  labelCount: number;
  message: string;
  success: boolean;
}

export interface LabelTemplateRenderAssetsRequest {
  /** @min 1 */
  endAssetId: number;
  /** "png" or "pdf", defaults to "pdf" */
  format: string;
  /** "Letter" or "A4" for PDF */
  pageSize: string;
  /** Draw light borders around labels for cutting */
  showCutGuides: boolean;
  /**
   * Empty slots before the first label, for partly used sheets
   * @min 0
   * @max 1000
   */
  skipLabels: number;
  /** @min 1 */
  startAssetId: number;
}

export interface LabelTemplateRenderLocationsRequest {
  /** "png" or "pdf", defaults to "png" */
  format: string;
  /** @minItems 1 */
  locationIds: string[];
  /** "Letter", "A4", or "Custom" for PDF */
  pageSize: string;
  /** Draw light borders around labels for cutting */
  showCutGuides: boolean;
  /** Leave this many positions empty on the first sheet */
  skipLabels: number;
}

export interface LabelTemplateRenderRequest {
  /** Optional: canvas data for live preview (overrides saved template) */
  canvasData: string;
  /** "png" or "pdf", defaults to "png" */
  format: string;
  /** @minItems 1 */
  itemIds: string[];
  /** "Letter", "A4", or "Custom" for PDF */
  pageSize: string;
  /** Unsaved dimensions and resolution for a single live PNG preview. */
  previewDimensions?: LabelPreviewDimensions | null;
  /** Draw light borders around labels for cutting */
  showCutGuides: boolean;
  /** Leave this many positions empty on the first sheet */
  skipLabels: number;
}

export interface LoginForm {
  /** @example "admin" */
  password: string;
  stayLoggedIn: boolean;
  /** @example "admin@admin.com" */
  username: string;
}

export interface OIDCLinkStartOut {
  authUrl: string;
}

export interface OIDCPasswordConfirm {
  password: string;
}

export interface OIDCStatus {
  allowLocal: boolean;
  autoRedirect: boolean;
  buttonText: string;
  enabled: boolean;
  initialized: boolean;
}

export interface PasskeyChallengeResponse {
  challengeId: string;
  options: any;
}

export interface PasskeyLoginFinishRequest {
  challengeId: string;
  credential: object;
  stayLoggedIn: boolean;
}

export interface PasskeyRegisterFinishRequest {
  challengeId: string;
  credential: object;
  name: string;
}

export interface PasskeyStatus {
  enabled: boolean;
  initialized: boolean;
}

export interface ReceiptContains {
  contains: boolean;
}

export interface ReceiptStatus {
  parserAssigned: boolean;
}

export interface ReceiptUpload {
  duplicate: boolean;
  id: string;
  state: string;
}

export interface ResetPasswordRequest {
  /** @minLength 6 */
  password: string;
  /** @minLength 20 */
  token: string;
}

export interface ResultsRepoExportOut {
  items: ExportOut[];
}

export interface TelemetryStatus {
  enabled: boolean;
}

export interface TokenExchangeResponse {
  access_token: string;
  expires_in: number;
  issued_token_type: string;
  token_type: string;
}

export interface TokenResponse {
  attachmentToken: string;
  expiresAt: Date | string;
  token: string;
}

export interface WipeInventoryOptions {
  wipeLocations: boolean;
  wipeMaintenance: boolean;
  wipeTags: boolean;
}

export interface Wrapped {
  item: any;
}

export interface ExternalAttachmentRequest {
  attachment_type: string;
  details: AttachmentEdit;
  external_id: string;
  source_type: string;
  title: string;
}

export interface ValidateErrorResponse {
  code?: string | null;
  error: string;
  fields: string;
}
