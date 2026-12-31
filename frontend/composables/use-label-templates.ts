import { computed, toValue, type MaybeRefOrGetter } from "vue";
import { createRefusalMemory, RecordError } from "~~/lib/record-state";
import { networkOnly } from "./use-connectivity";
import type { LabelTemplatesApi } from "~~/lib/api/classes/label-templates";
import type {
  LabelTemplateCreate,
  LabelTemplateOut,
  LabelTemplateSummary,
  LabelTemplateUpdate,
} from "~~/lib/api/types/data-contracts";

interface LabelScope {
  key: string;
  tenant: string | null;
}

// Template results are owner/collection-specific. Use the non-secret session
// generation rather than a cookie/token, and create the API client at the
// time of each request, since it captures the tenant and auth generation.
function useLabelScope() {
  const auth = useAuthContext();
  const preferences = useViewPreferences();
  const app = useNuxtApp();
  const current = computed<LabelScope | null>(() => {
    if (!auth.token) return null;
    const tenant = preferences.value.collectionId ?? auth.user?.defaultGroupId ?? null;
    return {
      key: JSON.stringify([auth.sessionVersion, auth.user?.id ?? null, tenant]),
      tenant,
    };
  });
  const client = (scope: LabelScope) =>
    app.runWithContext(() => useUserApi(scope.tenant).labelTemplates) as LabelTemplatesApi;
  return { current, client, app };
}

const listKey = (scope: LabelScope | null) => `label-templates:${scope?.key ?? "signed-out"}`;
const detailKey = (scope: LabelScope | null, id: string) => `label-template:${scope?.key ?? "signed-out"}:${id}`;

// Nuxt may carry old data into an entry when the reactive key changes. A
// scoped envelope prevents even that transient previous result from escaping.
function useScopedLabelData<T>(
  keyFor: (scope: LabelScope | null) => string,
  load: (client: LabelTemplatesApi, key: string, signal: AbortSignal) => Promise<T | null>
) {
  const { current, client } = useLabelScope();
  const key = computed(() => keyFor(current.value));
  const { data, pending, error, refresh } = useAsyncData(key, async (_nuxt, { signal }) => {
    const scope = current.value;
    const requestKey = key.value;
    const value = scope ? await load(client(scope), requestKey, signal) : null;
    return { key: requestKey, value };
  });
  const value = computed(() => (current.value && data.value?.key === key.value ? data.value.value : null));
  return {
    value,
    pending: computed(() => !!current.value && (pending.value || (!error.value && data.value?.key !== key.value))),
    error,
    refresh,
    key,
  };
}

export function useLabelTemplates() {
  const {
    value: templates,
    pending,
    refresh,
    error,
  } = useScopedLabelData<LabelTemplateSummary[]>(listKey, async api => {
    const { data, error } = await api.getAll();
    if (error) throw new Error("Failed to load label templates");
    return data;
  });
  return { templates, pending, refresh, error };
}

export function useLabelTemplate(id: MaybeRefOrGetter<string>) {
  const refusals = createRefusalMemory();
  const {
    value: template,
    pending,
    refresh,
    error,
    key: scopeKey,
  } = useScopedLabelData<LabelTemplateOut>(
    scope => detailKey(scope, toValue(id)),
    async (api, requestKey, signal) => {
      const templateId = toValue(id);
      if (!templateId) return null;
      // Once the server has refused it, a kept copy will not do.
      const request = () => api.get(templateId);
      const answer = await (refusals.last(requestKey) ? networkOnly(request) : request());
      if (signal.aborted) return null;
      const response = refusals.check(requestKey, answer, record => record?.id === templateId);
      const { data, error } = response;
      if (error) throw new RecordError("Failed to load label template", response);
      return data?.id === templateId ? data : null;
    }
  );
  return { template, pending, refresh, error, scopeKey };
}

/**
 * Whether a template is still the one on screen. Someone can have changed it meanwhile, and the server prints it as it
 * is now, so a position on the sheet before could be another one. Asks the server itself, never a kept copy.
 */
export async function isSameTemplate(
  api: LabelTemplatesApi,
  shown: Pick<LabelTemplateSummary, "id" | "updatedAt">
): Promise<boolean> {
  const { data, error, fromCache, status } = await networkOnly(() => api.get(shown.id));
  // Deleted, or no longer shared.
  if (status === 404 || status === 403) return false;
  if (error || fromCache || !data) throw new Error("Could not check the label template");
  return data.updatedAt === shown.updatedAt;
}

export function useLabelPresets() {
  const api = useUserApi();

  const { data, pending, refresh, error } = useAsyncData("label-presets", async () => {
    const { data, error } = await api.labelTemplates.getPresets();
    if (error) {
      throw new Error("Failed to load label presets");
    }
    return data;
  });

  return {
    presets: data,
    pending,
    refresh,
    error,
  };
}

export function useBarcodeFormats() {
  const api = useUserApi();

  const { data, pending, error } = useAsyncData("barcode-formats", async () => {
    const { data, error } = await api.labelTemplates.getBarcodeFormats();
    if (error) {
      throw new Error("Failed to load barcode formats");
    }
    return data;
  });

  return {
    formats: data,
    pending,
    error,
  };
}

export function useLabelTemplateActions() {
  const { current, client, app } = useLabelScope();

  function activeScope() {
    const scope = current.value;
    if (!scope) throw new Error("Label template session is no longer active");
    return scope;
  }

  function requireCurrent(scope: LabelScope) {
    if (current.value?.key !== scope.key) throw new Error("Label template session changed");
  }

  async function invalidate(scope: LabelScope, id?: string, keepMounted = false) {
    const keys = [listKey(scope), ...(id ? [detailKey(scope, id)] : [])];
    // Inactive keyed data must be cleared too. Refresh mounted consumers, but
    // a failed refresh must not turn a committed mutation into a failed write.
    await app.runWithContext(async () => {
      if (!keepMounted || current.value?.key !== scope.key) clearNuxtData(keys);
      if (current.value?.key === scope.key) {
        await Promise.allSettled([refreshNuxtData(keys)]);
      }
    });
  }

  async function create(body: LabelTemplateCreate): Promise<LabelTemplateOut | null> {
    const scope = activeScope();
    const { data, error } = await client(scope).create(body);
    if (error) throw new Error("Failed to create label template");
    await invalidate(scope, data?.id);
    requireCurrent(scope);
    return data;
  }

  async function update(id: string, body: LabelTemplateUpdate): Promise<LabelTemplateOut | null> {
    const scope = activeScope();
    const { data, error } = await client(scope).update(id, body);
    if (error) throw new Error("Failed to update label template");
    await invalidate(scope, id, true);
    requireCurrent(scope);
    return data;
  }

  async function remove(id: string): Promise<void> {
    const scope = activeScope();
    const { error } = await client(scope).delete(id);
    if (error) throw new Error("Failed to delete label template");
    await invalidate(scope, id);
    requireCurrent(scope);
  }

  async function duplicate(id: string): Promise<LabelTemplateOut | null> {
    const scope = activeScope();
    const { data, error } = await client(scope).duplicate(id);
    if (error) throw new Error("Failed to duplicate label template");
    await invalidate(scope, data?.id);
    requireCurrent(scope);
    return data;
  }

  async function render(
    id: string,
    itemIds: string[],
    format: string = "png",
    pageSize: string = "Letter",
    showCutGuides: boolean = false,
    canvasData?: string,
    previewDimensions?: { width: number; height: number; dpi: number }
  ): Promise<Blob> {
    const scope = activeScope();
    const blob = await client(scope).render(id, {
      itemIds,
      format,
      pageSize,
      showCutGuides,
      skipLabels: 0,
      canvasData: canvasData || "",
      previewDimensions,
    });
    requireCurrent(scope);
    return blob;
  }

  async function renderLocations(
    id: string,
    locationIds: string[],
    format: string = "png",
    pageSize: string = "Letter",
    showCutGuides: boolean = false
  ): Promise<Blob> {
    const scope = activeScope();
    const blob = await client(scope).renderLocations(id, {
      locationIds,
      format,
      pageSize,
      showCutGuides,
      skipLabels: 0,
    });
    requireCurrent(scope);
    return blob;
  }

  function getPreviewUrl(id: string): string {
    return current.value ? client(current.value).getPreviewUrl(id) : "";
  }

  return {
    create,
    update,
    remove,
    duplicate,
    render,
    renderLocations,
    getPreviewUrl,
  };
}

export type PresetKind = "sheet" | "continuous" | "die-cut";

export interface PresetInfo {
  key: string;
  brand: string;
  name: string;
  kind: PresetKind;
  /** labels per sheet, for sheet presets */
  perSheet?: number;
  /** cassette width, for P-touch tape presets */
  tapeMm?: number;
  width: number;
  height: number;
}

/**
 * Looks up label presets by key so the UI can show "Brother DK-22205" instead of
 * the raw preset key stored on a template.
 */
export function useLabelPresetLookup() {
  const { presets, pending, refresh, error } = useLabelPresets();

  const byKey = computed(() => {
    const map = new Map<string, PresetInfo>();
    for (const p of presets.value ?? []) {
      const kind: PresetKind = p.sheetLayout ? "sheet" : p.continuous ? "continuous" : "die-cut";
      map.set(p.key, {
        key: p.key,
        brand: p.brand || "",
        name: p.name,
        kind,
        perSheet: p.sheetLayout ? p.sheetLayout.columns * p.sheetLayout.rows : undefined,
        tapeMm: p.tapeMm,
        width: p.width,
        height: p.height,
      });
    }
    return map;
  });

  function find(key?: string | null): PresetInfo | null {
    if (!key) return null;
    return byKey.value.get(key) ?? null;
  }

  /** "Brother DK-22205" or the raw key while presets are still loading */
  function title(key?: string | null): string {
    const p = find(key);
    if (!p) return key ?? "";
    return [p.brand, p.name].filter(Boolean).join(" ");
  }

  return { presets, pending, refresh, error, find, title };
}
