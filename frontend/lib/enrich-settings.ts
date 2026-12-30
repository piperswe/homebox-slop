import { reactive, computed } from "vue";
import type { EnrichAPI } from "./api/classes/enrich";
import type { EnrichSettings, SourcesSourceInfo } from "./api/types/data-contracts";

export const stages = ["record", "documents", "drivers", "purchase", "warranty", "value", "cable", "garage"];
export const search = ["exa", "kagi"];
export const reader = ["fetch", "browser_run"];
export const listingSources = ["ebay", "pricecharting", "discogs_market"];
export const marketplaces = ["EBAY_US", "EBAY_GB", "EBAY_CA", "EBAY_AU", "EBAY_DE", "EBAY_FR", "EBAY_IT", "EBAY_ES"];
export const fileSources = ["download", "wayback"];
// The server refuses a size limit outside 1 byte to these ceilings.
export const sizeCeilings = { maxFileBytes: 2 ** 30, maxItemBytes: 8 * 2 ** 30 };

export function sourceStages(name: string) {
  if (name === "nhtsa_recalls") return ["garage"];
  if (name === "ifixit") return ["documents"];
  if (name === "lvfs") return ["drivers"];
  if (listingSources.includes(name)) return ["value"];
  if (search.includes(name) || reader.includes(name))
    return [
      "identify",
      "record",
      "documents",
      "drivers",
      "warranty",
      "value",
      ...(reader.includes(name) ? ["cable"] : []),
      "garage",
    ];
  if (name === "download") return ["documents", "drivers", "warranty", "garage"];
  if (fileSources.includes(name)) return ["documents", "drivers"];
  return ["identify"];
}

type Client = Pick<
  EnrichAPI,
  "clearCache" | "settings" | "sources" | "saveSettings" | "setSecret" | "deleteSecret" | "setSecrets" | "deleteSecrets"
>;

// The settings endpoint returns one rule as text, without a field path.
function validation(message: string, draft: EnrichSettings) {
  const source = /source "([^"]+)"/.exec(message)?.[1];
  if (source)
    return {
      field: source,
      reason: message.includes("without its key") ? "missing_key" : "invalid_source",
    };
  if (message.includes("size limits"))
    return {
      field: draft.maxFileBytes < 1 || draft.maxFileBytes > sizeCeilings.maxFileBytes ? "maxFileBytes" : "maxItemBytes",
      reason: "size_limit",
    };
  if (message.includes("day counts"))
    return {
      field: draft.revaluationDays < 0 ? "revaluationDays" : "warrantyLeadDays",
      reason: "integer",
    };
  for (const [match, field] of Object.entries({
    parallelism: "parallelism",
    conventions: "conventions",
    retired: "retiredFields",
    "trusted domain": "trustedDomains",
    archive: "approvedArchives",
    "search backend": "searchBackend",
    stage: "stages",
  })) {
    if (message.includes(match)) return { field, reason: "invalid_" + field };
  }
  return { field: "", reason: "failed" };
}

export function settingsEditor(api: Client, tenant: string, signal: AbortSignal, forbidden: () => void) {
  const state = reactive({
    draft: undefined as EnrichSettings | undefined,
    catalog: [] as SourcesSourceInfo[],
    busy: false,
    saved: false,
    conflict: false,
    field: "",
    reason: "",
    baseline: "",
    removed: undefined as number | undefined,
  });
  // A credential write is independent of the versioned settings document.
  const document = computed(() => JSON.stringify({ ...state.draft, secretsSet: undefined }));
  const dirty = computed(() => !!state.draft && document.value !== state.baseline);
  function show(data: EnrichSettings) {
    state.draft = {
      ...data,
      secretsSet: data.secretsSet ?? [],
      disabledStages: data.disabledStages ?? [],
      sources: data.sources ?? {},
      retiredFields: data.retiredFields ?? [],
      trustedDomains: data.trustedDomains ?? [],
      approvedArchives: data.approvedArchives ?? [],
    };
    state.baseline = document.value;
    state.conflict = false;
  }
  async function run(action: () => Promise<void>, field = "") {
    if (state.busy || signal.aborted) return;
    state.busy = true;
    state.saved = false;
    state.reason = "";
    state.field = "";
    try {
      await action();
    } catch {
      state.field = field;
      state.reason = "failed";
    } finally {
      state.busy = false;
    }
  }
  function load() {
    return run(async () => {
      const [settings, catalog] = await Promise.all([api.settings(tenant, signal), api.sources(tenant, signal)]);
      if (signal.aborted) return;
      if (settings.status === 403 || catalog.status === 403) return forbidden();
      if (settings.error || catalog.error || settings.fromCache || catalog.fromCache) throw new Error();
      state.catalog = catalog.data;
      show(settings.data);
    });
  }
  function save() {
    return run(async () => {
      const draft = state.draft;
      if (!draft) return;
      for (const field of [
        "parallelism",
        "maxFileBytes",
        "maxItemBytes",
        "revaluationDays",
        "warrantyLeadDays",
      ] as const) {
        const ceiling = field in sizeCeilings ? sizeCeilings[field as keyof typeof sizeCeilings] : 0;
        if (ceiling && (!Number.isSafeInteger(draft[field]) || draft[field] < 1 || draft[field] > ceiling)) {
          state.field = field;
          state.reason = "size_limit";
          return;
        }
        if (!Number.isSafeInteger(draft[field]) || draft[field] < 0) {
          state.field = field;
          state.reason = field === "parallelism" ? "invalid_parallelism" : "integer";
          return;
        }
      }
      for (const src of state.catalog) {
        const price = draft.sources[src.name]?.options?.price_micros;
        if (price !== undefined && (!/^\d+$/.test(price) || Number(price) > 100_000_000)) {
          state.field = src.name;
          state.reason = "invalid_price";
          return;
        }
      }
      const browser = draft.sources.browser_run;
      if (browser?.enabled && !/^[a-zA-Z0-9_-]+$/.test(browser.options?.account_id ?? "")) {
        state.field = "account";
        state.reason = "invalid_account";
        return;
      }
      const clean = (lines: string[]) => lines.map(line => line.trim()).filter(Boolean);
      const trustedDomains = clean(draft.trustedDomains);
      const host = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$/;
      if (
        trustedDomains.length > 50 ||
        trustedDomains.some(site => site.length > 253 || !host.test(site) || /^[0-9.]+$/.test(site))
      ) {
        state.field = "trustedDomains";
        state.reason = "invalid_trustedDomains";
        return;
      }
      const res = await api.saveSettings(
        tenant,
        {
          ...draft,
          trustedDomains,
          approvedArchives: clean(draft.approvedArchives),
          retiredFields: clean(draft.retiredFields),
        },
        signal
      );
      if (signal.aborted) return;
      if (res.status === 403) return forbidden();
      if (res.status === 409) {
        state.conflict = true;
        return;
      }
      if (res.status === 422) {
        Object.assign(state, validation((res.data as unknown as { error?: string })?.error ?? "", draft));
        return;
      }
      if (res.error) throw new Error();
      show(res.data);
      state.saved = true;
    });
  }
  function clearCache() {
    return run(async () => {
      state.removed = undefined;
      const res = await api.clearCache(tenant, signal);
      if (signal.aborted) return;
      if (res.status === 403) return forbidden();
      if (res.error) throw new Error();
      state.removed = res.data;
    }, "cache");
  }
  // Credentials go directly to the write-only endpoint, never into the draft.
  function secret(name: string, input?: HTMLInputElement | HTMLInputElement[]) {
    return run(async () => {
      const draft = state.draft;
      if (!draft) return;
      const credentials = state.catalog.find(src => src.name === name)?.credentials ?? [name];
      const inputs = Array.isArray(input) ? input : input ? [input] : [];
      const values = inputs.map(el => el.value.trim());
      for (const el of inputs) el.value = "";
      const pair = credentials.length > 1;
      if (input && (values.length !== credentials.length || values.some(v => !v))) {
        state.field = name;
        state.reason = pair ? "key_pair" : "empty_key";
        return;
      }
      const res = pair
        ? input
          ? await api.setSecrets(
              tenant,
              name,
              Object.fromEntries(credentials.map((key, i) => [key, values[i]!])),
              signal
            )
          : await api.deleteSecrets(tenant, name, signal)
        : input
          ? await api.setSecret(tenant, credentials[0]!, values[0]!, signal)
          : await api.deleteSecret(tenant, credentials[0]!, signal);
      if (signal.aborted) return;
      if (res.status === 403) return forbidden();
      if (res.error) {
        state.field = name;
        state.reason =
          res.status === 422 && (res.data as unknown as { code?: string })?.code === "seal_key" ? "seal_key" : "failed";
        return;
      }
      const set = new Set(draft.secretsSet);
      for (const key of credentials) {
        if (input) set.add(key);
        else set.delete(key);
      }
      draft.secretsSet = [...set];
    }, name);
  }
  function source(name: string) {
    const config = (state.draft!.sources[name] ??= {
      enabled: false,
      stages: [],
      options: {},
    });
    config.options ??= {};
    return config;
  }
  function toggle(name: string, on: boolean) {
    const config = source(name);
    config.enabled = on;
    if (on && !config.stages?.length) config.stages = sourceStages(name);
    if (on && search.includes(name)) state.draft!.searchBackend = name;
  }
  function setStage(name: string, stage: string, on: boolean) {
    const config = source(name);
    const selected = new Set(config.stages);
    if (on) selected.add(stage);
    else selected.delete(stage);
    config.stages = [...selected];
  }
  return { state, dirty, load, save, secret, source, toggle, setStage, clearCache };
}
