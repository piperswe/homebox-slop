import { exactSum } from "../../value/sum";
import { BaseAPI, route } from "../base";
import type {
  CableDefinitionInput,
  CableDetail,
  CableCounts,
  CableQuery,
  CablePage,
  CableHistory,
  CableTestInput,
  CableSave,
  CablesCatalog,
  CableStock,
  CableMeasurement,
  CableCut,
  AttachmentReplacementResult,
  CableConnections,
  ConnectionCommand,
  CablesFinder,
  CablesSuggestions,
  CableBatch,
  CableBatchPlan,
  CablesCutPlan,
  EntityCreate,
  EntityDeletionPreview,
  EntityListResult,
  EntityIDPage,
  EntityNameCounts,
  EntityPickerItem,
  EntitySelection,
  EntityOut,
  EntityPatch,
  EntityPath,
  EntitySummary,
  EntityUpdate,
  ItemDetailContext,
  ItemHistoryPage,
  DetailActivity,
  DetailReferences,
  DetailEdit,
  DetailDraft,
  DetailResult,
  ItemAttachment,
  ItemAttachmentUpdate,
  MaintenanceEntry,
  MaintenanceEntryCreate,
  MaintenanceEntryWithDetails,
  TreeItem,
} from "../types/data-contracts";
import type {
  AttachmentCatalog,
  AttachmentDetails,
  AttachmentEdit,
  AttachmentPreferences,
  AttachmentSuggestion,
  AttachmentUploadOutcome,
  CustomAttachmentCategory,
} from "../../attachments/organization";
import type { AttachmentTypes } from "../types/non-generated";
import { maintenanceQuery, type MaintenanceFilters } from "./maintenance.ts";
import type { Requests } from "~~/lib/requests";

export type ItemsQuery = {
  allPagesValue?: boolean;
  orderBy?: string;
  orderDirection?: string;
  includeArchived?: boolean;
  onlyArchived?: boolean;
  page?: number;
  pageSize?: number;
  parentIds?: string[];
  parentItemIds?: string[];
  entityTypeIds?: string[];
  tags?: string[];
  negateTags?: boolean;
  matchAllTags?: boolean;
  onlyWithoutPhoto?: boolean;
  onlyWithPhoto?: boolean;
  q?: string;
  attachmentQuery?: string;
  attachmentCategory?: string;
  attachmentDescription?: string;
  attachmentDateFrom?: string;
  attachmentDateTo?: string;
  attachmentVersion?: string;
  attachmentVendor?: string;
  attachmentPlatform?: string;
  attachmentOS?: string;
  attachmentOSVersion?: string;
  attachmentArchitecture?: string;
  fields?: string[];
  /** Items whose product barcode is one of these exact values. */
  productBarcode?: string[];
  /** Ignored by the server; keeps the service worker from answering from its cache. */
  live?: 1;
  isLocation?: boolean;
  insured?: boolean;
  /** Only names sorting before this, ignoring case. */
  nameBefore?: string;
};

export type LocationsQuery = {
  filterChildren: boolean;
  includeArchived?: boolean;
};

export type TreeQuery = {
  withItems: boolean;
};

export class AttachmentsAPI extends BaseAPI {
  add(
    id: string,
    file: File | Blob,
    filename: string,
    type: AttachmentTypes | null = null,
    primary?: boolean,
    signal?: AbortSignal,
    tenant?: string,
    options: { deduplicate?: boolean; title?: string; details?: AttachmentEdit; idempotencyKey?: string } = {}
  ) {
    const formData = new FormData();
    formData.append("file", file, filename);
    formData.append("filename", filename);
    formData.append("deduplicate", String(options.deduplicate ?? true));
    if (options.title !== undefined) formData.append("title", options.title);
    if (options.details) formData.append("details", JSON.stringify(options.details));
    if (options.idempotencyKey) formData.append("idempotencyKey", options.idempotencyKey);
    if (type) {
      formData.append("type", type);
    }
    formData.append("name", filename);
    if (primary !== undefined) {
      formData.append("primary", primary.toString());
    }

    return this.http.post<FormData, EntityOut & AttachmentUploadOutcome>({
      url: route(`/entities/${id}/attachments`),
      data: formData,
      signal,
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
  }

  catalog(archived = false) {
    return this.http.get<AttachmentCatalog>({ url: route("/attachment-categories", { archived }) });
  }

  category(
    id: string,
    body: { name?: string; group?: string; expectedRevision?: number },
    action?: "archive" | "restore"
  ) {
    if (!id || action) {
      const url = !id ? "/attachment-categories" : `/attachment-categories/${id}/${action}`;
      return this.http.post<typeof body, CustomAttachmentCategory>({ url: route(url), body });
    }
    return this.http.patch<typeof body, CustomAttachmentCategory>({ url: route(`/attachment-categories/${id}`), body });
  }

  preferences() {
    return this.http.get<AttachmentPreferences>({ url: route("/attachment-preferences") });
  }

  savePreferences(body: AttachmentPreferences) {
    return this.http.put<AttachmentPreferences, AttachmentPreferences>({ url: route("/attachment-preferences"), body });
  }

  resetPreferences(revision: number) {
    return this.http.delete<AttachmentPreferences>({ url: route("/attachment-preferences", { revision }) });
  }

  replace(
    id: string,
    attachmentId: string,
    file: File,
    replacement: {
      expectedRevision: number;
      filename?: string;
      decisions?: Record<string, "keep" | "clear">;
      edit?: AttachmentEdit;
    },
    signal?: AbortSignal
  ) {
    const data = new FormData();
    data.append("file", file);
    data.append("replacement", JSON.stringify(replacement));
    return this.http.post<FormData, AttachmentReplacementResult>({
      url: route(`/entities/${id}/attachments/${attachmentId}/replacement`),
      data,
      signal,
    });
  }

  suggest(files: { filename?: string; mimeType?: string; entityId?: string }[]) {
    return this.http.post<typeof files, AttachmentSuggestion[][]>({
      url: route("/attachment-categories/suggestions"),
      body: files,
    });
  }

  details(id: string, attachmentId: string) {
    return this.http.get<AttachmentDetails>({ url: route(`/entities/${id}/attachments/${attachmentId}/metadata`) });
  }

  editDetails(id: string, attachmentId: string, body: AttachmentEdit) {
    return this.http.patch<AttachmentEdit, AttachmentDetails>({
      url: route(`/entities/${id}/attachments/${attachmentId}/metadata`),
      body,
    });
  }

  search(filters: Record<string, string | number>, entityId?: string) {
    return this.http.get<{
      items: (ItemAttachment & { entityId: string; isLocation: boolean })[];
      total: number;
      categories: Record<string, number>;
    }>({
      url: route(entityId ? `/entities/${entityId}/attachments` : "/attachments/search", filters),
    });
  }

  delete(id: string, attachmentId: string, tenant?: string) {
    return this.http.delete<void>({
      url: route(`/entities/${id}/attachments/${attachmentId}`),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
  }

  update(id: string, attachmentId: string, data: ItemAttachmentUpdate) {
    return this.http.put<ItemAttachmentUpdate, EntityOut>({
      url: route(`/entities/${id}/attachments/${attachmentId}`),
      body: data,
    });
  }

  addExternalLink(
    id: string,
    sourceType: string,
    externalId: string,
    title: string,
    attachmentType?: string,
    details?: AttachmentEdit
  ) {
    return this.http.post<
      { source_type: string; external_id: string; title: string; attachment_type?: string; details?: AttachmentEdit },
      EntityOut & { attachmentId: string }
    >({
      url: route(`/entities/${id}/attachments/external`),
      body: { source_type: sourceType, external_id: externalId, title, attachment_type: attachmentType, details },
    });
  }
}

export class FieldsAPI extends BaseAPI {
  getAll() {
    return this.http.get<string[]>({ url: route("/entities/fields") });
  }

  getAllValues(field: string, options?: { live?: 1; signal?: AbortSignal }) {
    return this.http.get<string[]>({
      url: route(`/entities/fields/values`, {
        field,
        ...(options?.live ? { live: options.live } : {}),
      }),
      signal: options?.signal,
    });
  }
}

export class ItemMaintenanceAPI extends BaseAPI {
  getLog(itemId: string, filters: MaintenanceFilters = {}, tenant?: string, signal?: AbortSignal) {
    return this.http.get<MaintenanceEntryWithDetails[]>({
      url: route(`/entities/${itemId}/maintenance`, maintenanceQuery(filters)),
      signal,
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
  }

  create(itemId: string, data: MaintenanceEntryCreate, tenant?: string, signal?: AbortSignal) {
    return this.http.post<MaintenanceEntryCreate, MaintenanceEntry>({
      url: route(`/entities/${itemId}/maintenance`),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
      signal,
      body: data,
    });
  }
}

export class ItemsApi extends BaseAPI {
  attachments: AttachmentsAPI;
  maintenance: ItemMaintenanceAPI;
  fields: FieldsAPI;

  constructor(http: Requests, token: string) {
    super(http, token);
    this.fields = new FieldsAPI(http);
    this.attachments = new AttachmentsAPI(http);
    this.maintenance = new ItemMaintenanceAPI(http);
  }

  fullpath(id: string) {
    return this.http.get<EntityPath[]>({ url: route(`/entities/${id}/path`) });
  }

  ids(q: ItemsQuery) {
    return this.http.get<EntityIDPage>({
      url: route("/entities/ids", q),
    });
  }

  nameCounts(q: ItemsQuery) {
    return this.http.get<EntityNameCounts>({
      url: route("/entities/name-counts", q),
    });
  }

  async maintenancePicker(tenant: string, signal: AbortSignal) {
    const items: EntityPickerItem[] = [];
    let total: number | undefined;
    for (let page = 1; total === undefined || items.length < total; page++) {
      const result = await this.http.get<{
        items: EntityPickerItem[];
        total: number;
      }>({
        url: route("/entities/maintenance-picker", {
          live: 1,
          page,
          pageSize: 500,
        }),
        signal,
        headers: { "X-Tenant": tenant },
      });
      if (
        result.error ||
        result.fromCache ||
        !Array.isArray(result.data?.items) ||
        !result.data.items.every(
          item =>
            typeof item?.id === "string" &&
            typeof item.name === "string" &&
            typeof item.assetId === "string" &&
            typeof item.place === "string"
        ) ||
        !Number.isSafeInteger(result.data.total) ||
        result.data.total < 0
      ) {
        throw new Error("Could not load item labels");
      }
      total ??= result.data.total;
      if (result.data.total !== total || (!result.data.items.length && items.length < total)) {
        throw new Error("Inventory changed while paging");
      }
      items.push(...result.data.items);
    }
    if (items.length !== total || new Set(items.map(item => item.id)).size !== total) {
      throw new Error("Inventory changed while paging");
    }
    return items;
  }

  selectMatching(q: ItemsQuery, image?: File, roi?: string) {
    if (!image)
      return this.http.get<EntitySelection[]>({
        url: route("/entities/selection", { ...q, live: 1 }),
      });
    const data = new FormData();
    data.append("file", image);
    if (roi) data.append("roi", roi);
    return this.http.post<FormData, EntitySelection[]>({
      url: route("/entities/search/image/selection", { ...q, q: undefined }),
      data,
    });
  }

  async getAll(q: ItemsQuery = {}, tenant?: string, signal?: AbortSignal) {
    const load = (params: ItemsQuery) =>
      this.http.get<EntityListResult>({
        url: route("/entities", params),
        signal,
        headers: tenant ? { "X-Tenant": tenant } : undefined,
      });
    if (q.page !== undefined || q.pageSize !== undefined) return load(q);
    // Legacy collection views need every child. Fetch bounded pages and reject
    // a changing result set instead of silently dropping entries.
    return this.collectPages(page => load({ ...q, page, pageSize: 500 }));
  }

  async collectPages<T extends { data?: EntityListResult | null; error?: unknown }>(
    load: (page: number) => Promise<T>
  ): Promise<T> {
    const first = await load(1);
    if (first.error || !Array.isArray(first.data?.items)) return first;
    const items = [...first.data.items];
    // Each page only says whether something on it has a known value.
    let { totalPriceKnown } = first.data;
    for (let page = 2; items.length < first.data.total; page++) {
      const next = await load(page);
      if (next.error || !next.data) return next;
      if (next.data.total !== first.data.total || !next.data.items.length)
        throw new Error("Inventory changed while paging");
      items.push(...next.data.items);
      totalPriceKnown ||= next.data.totalPriceKnown;
    }
    if (items.length !== first.data.total || new Set(items.map(item => item.id)).size !== first.data.total)
      throw new Error("Inventory changed while paging");
    if (items.length === first.data.items.length) return first;
    // Match repo.OwnedValue: never add already rounded page subtotals.
    const totalPrice = exactSum(
      items.map(item => {
        if (item.entityType?.isLocation || item.dispositionRecorded || new Date(item.soldDate).getUTCFullYear() >= 100)
          return null;
        return item.estimatedMarketValue ?? item.purchasePrice;
      })
    );
    return { ...first, data: { ...first.data, items, totalPrice, totalPriceKnown } };
  }

  imageSearchCapability() {
    return this.http.get<{ enabled: boolean }>({
      url: route("/entities/search/image"),
    });
  }

  searchImage(file: File, q: ItemsQuery = {}, roi?: string) {
    const data = new FormData();
    data.append("file", file);
    if (roi) data.append("roi", roi);
    return this.http.post<FormData, EntityListResult>({
      url: route("/entities/search/image", q),
      data,
    });
  }

  async create(item: EntityCreate, signal?: AbortSignal, tenant?: string) {
    const payload = await this.http.post<EntityCreate, EntityOut>({
      url: route("/entities"),
      body: item,
      signal,
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
    return payload;
  }

  editDraft(id: string, tenant: string, signal: AbortSignal) {
    return this.http.get<DetailDraft>({
      url: route(`/entities/${id}/detail-edit`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveDetail(id: string, tenant: string, body: DetailEdit, signal: AbortSignal) {
    return this.http.put<DetailEdit, DetailResult>({
      url: route(`/entities/${id}/detail-edit`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  fileUses(id: string, attachmentId: string, tenant: string, cursor: string, signal: AbortSignal) {
    return this.http.get<DetailReferences>({
      url: route(`/entities/${id}/detail-context/references`, { attachmentId, cursor }),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
  detailActivity(id: string, tenant: string, cursor: string, signal: AbortSignal) {
    return this.http.get<DetailActivity>({
      url: route(`/entities/${id}/detail-context/activity`, { cursor }),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  /** Removes the description enrichment wrote. It cannot be edited, only cleared. */
  clearAIDescription(id: string) {
    return this.http.delete<void>({ url: route(`/entities/${id}/ai-description`) });
  }

  /** One page of an item's recorded changes, newest first. */
  history(id: string, cursor = "") {
    return this.http.get<ItemHistoryPage>({ url: route(`/entities/${id}/history`, { cursor }) });
  }

  detailContext(id: string, tenant: string, signal?: AbortSignal) {
    return this.http.get<ItemDetailContext>({
      url: route(`/entities/${id}/detail-context`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  inventorySnapshot(id: string, tenant: string, signal?: AbortSignal) {
    return this.http.get<EntityOut>({
      url: route(`/entities/${id}`, { inventoryOnly: 1 }),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  async get(id: string) {
    return this.http.get<EntityOut>({ url: route(`/entities/${id}`) });
  }

  /** `get` that is never answered from the service worker's cache. */
  // Garage panels fetch names or attachments, never identifiers. Keep
  // these live reads separate from the inventory offline snapshot.
  garageInventory(id: string, tenant: string, signal?: AbortSignal) {
    return this.http.get<EntityOut>({
      url: route(`/entities/${id}`, { live: 1, inventoryOnly: 1 }),
      signal,
      headers: { "X-Tenant": tenant },
    });
  }

  getLive(id: string, tenant?: string, signal?: AbortSignal) {
    return this.http.get<EntityOut>({
      url: route(`/entities/${id}`, { live: 1 }),
      signal,
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
  }

  defineConnector(body: CableDefinitionInput) {
    return this.http.put<CableDefinitionInput, CablesCatalog>({ url: route("/cable-definitions"), body });
  }

  cableCounts() {
    return this.http.get<CableCounts>({ url: route("/cables/counts", { live: 1 }) });
  }

  findCables(body: CablesFinder) {
    return this.http.post<CablesFinder, CablesSuggestions>({ url: route("/cables/find"), body });
  }
  cableConnections(id: string) {
    return this.http.get<CableConnections>({ url: route(`/entities/${id}/cable-connections`, { live: 1 }) });
  }
  changeConnection(id: string, body: ConnectionCommand) {
    return this.http.post<ConnectionCommand, CableConnections>({
      url: route(`/entities/${id}/cable-connections`),
      body,
    });
  }
  searchCables(body: CableQuery, signal?: AbortSignal) {
    return this.http.post<CableQuery, CablePage>({ url: route("/cables/search"), body, signal });
  }

  cableCatalog() {
    return this.http.get<CablesCatalog>({ url: route("/cable-definitions", { live: 1 }) });
  }

  cableProfile(id: string, overview = false) {
    return this.http.get<CableDetail>({
      url: route(`/entities/${id}/cable-profile`, { live: 1, ...(overview ? { overview: "true" } : {}) }),
    });
  }

  saveCable(id: string, body: CableSave) {
    return this.http.put<CableSave, CableDetail>({ url: route(`/entities/${id}/cable-profile`), body });
  }

  cableHistory(id: string) {
    return this.http.get<CableHistory>({ url: route(`/entities/${id}/cable-tests`, { live: 1 }) });
  }

  recordCableTest(id: string, body: CableTestInput) {
    return this.http.post<CableTestInput, CableHistory>({ url: route(`/entities/${id}/cable-tests`), body });
  }

  wireStock(id: string) {
    return this.http.get<CableStock>({ url: route(`/entities/${id}/wire-stock`, { live: 1 }) });
  }

  batchCables(id: string, body: CableBatch) {
    return this.http.post<CableBatch, CableBatchPlan>({ url: route(`/entities/${id}/cable-batches`), body });
  }
  cutWire(id: string, body: CableCut) {
    return this.http.post<CableCut, CablesCutPlan>({ url: route(`/entities/${id}/wire-cuts`), body });
  }

  measureWire(id: string, body: CableMeasurement) {
    return this.http.post<CableMeasurement, CableStock>({ url: route(`/entities/${id}/wire-stock`), body });
  }

  deletionPreview(id: string) {
    return this.http.get<EntityDeletionPreview>({ url: route(`/entities/${id}/deletion-preview`, { live: 1 }) });
  }

  delete(id: string, confirmGarageHistory = false, confirmCableLinks?: string) {
    return this.http.delete<void>({
      url: route(`/entities/${id}`, {
        ...(confirmGarageHistory ? { confirmGarageHistory } : {}),
        ...(confirmCableLinks ? { confirmCableLinks } : {}),
      }),
    });
  }

  async update(id: string, item: EntityUpdate) {
    return this.http.put<EntityCreate, EntityOut>({
      url: route(`/entities/${id}`),
      body: this.dropFields(item),
    });
  }

  async patch(id: string, item: EntityPatch, signal?: AbortSignal, tenant?: string) {
    return this.http.patch<EntityPatch, EntityOut>({
      signal,
      url: route(`/entities/${id}`, tenant ? { inventoryOnly: 1 } : {}),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
      body: this.dropFields(item),
    });
  }

  async duplicate(
    id: string,
    options: {
      copyMaintenance?: boolean;
      copyAttachments?: boolean;
      copyCustomFields?: boolean;
      copyPrefix?: string;
    } = {}
  ) {
    const payload = await this.http.post<typeof options, EntityOut>({
      url: route(`/entities/${id}/duplicate`),
      body: {
        copyMaintenance: options.copyMaintenance,
        copyAttachments: options.copyAttachments,
        copyCustomFields: options.copyCustomFields,
        copyPrefix: options.copyPrefix,
      },
    });
    return payload;
  }

  import(file: File | Blob) {
    const formData = new FormData();
    formData.append("csv", file);

    return this.http.post<FormData, void>({
      url: route("/entities/import"),
      data: formData,
    });
  }

  exportURL(tenant?: string) {
    if (tenant) {
      return route("/entities/export", { tenant });
    }

    return route("/entities/export");
  }

  // =========================================================================
  // Location / Container methods (formerly in LocationsApi)
  // =========================================================================

  async getLocations(q: LocationsQuery = { filterChildren: false }) {
    const resp = await this.getAll({ ...q, isLocation: true });
    // Unwrap paginated response to flat array for backward compat
    return {
      ...resp,
      data: resp.data?.items ?? [],
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as { data: EntitySummary[]; error: any; status: number };
  }

  getTree(tq: TreeQuery = { withItems: false }, signal?: AbortSignal) {
    return this.http.get<TreeItem[]>({ url: route("/entities/tree", tq), signal });
  }

  createLocation(body: EntityCreate) {
    return this.http.post<EntityCreate, EntityOut>({ url: route("/entities"), body });
  }

  getLocation(id: string) {
    return this.http.get<EntityOut>({ url: route(`/entities/${id}`) });
  }

  deleteLocation(id: string) {
    return this.http.delete<void>({ url: route(`/entities/${id}`) });
  }

  updateLocation(id: string, body: EntityUpdate) {
    return this.http.put<EntityUpdate, EntityOut>({ url: route(`/entities/${id}`), body });
  }
}
