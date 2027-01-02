<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { toggled } from "~/lib/form-select";
  import { useI18n } from "vue-i18n";
  import { useEventListener } from "@vueuse/core";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { Badge } from "~/components/ui/badge";
  import ConnectionFields from "~/components/AI/ConnectionFields.vue";
  import ProfileFields from "~/components/AI/ProfileFields.vue";
  import ProfileOverrides from "~/components/AI/ProfileOverrides.vue";
  import ActionBar from "~/components/AI/ActionBar.vue";
  import MoneyInput from "~/components/AI/MoneyInput.vue";
  import ReviewPanel from "~/components/AI/ReviewPanel.vue";
  import TestPanel from "~/components/AI/TestPanel.vue";
  import UsagePanel from "~/components/AI/UsagePanel.vue";
  import HistoryList from "~/components/AI/HistoryList.vue";
  import EnrichLimitsCard from "~/components/Enrich/LimitsCard.vue";
  import type {
    AiAdministration,
    AiSetup,
    AiSettings,
    AiProfile,
    AiConnection,
    AiPrice,
    AiUsage,
    AiJobProgress,
    AiCatalog,
    AiImpact,
    AiEvidence,
    AIVersion,
    GroupMemberSummary,
  } from "~/lib/api/types/data-contracts";
  import type { TResponse } from "~/lib/requests";
  import type { AISettingsAPI } from "~/lib/api/classes/ai";
  import {
    evidenceFeature,
    featureKey,
    testFeatureKey,
    aiTabs,
    describeProblem,
    draftState,
    formatDuration,
    formatMicros,
    describeCost,
    describeListedPrice,
    describeOutcome,
    type AiTab,
    type Described,
    type Place,
  } from "~/lib/ai-settings";

  definePageMeta({ middleware: ["auth"] });
  const { t, te } = useI18n();
  usePageTitle(() => t("ai.title"));
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi(null);
  const confirm = useConfirm();
  type Client = ReturnType<AISettingsAPI["forGroup"]>;
  const tabs = aiTabs;
  const section = ref<AiTab>("overview");
  const currentRoute = useRoute();
  const view = ref<AiAdministration>();
  const setup = ref<AiSetup>();
  const draft = ref<AiSettings>();
  const members = ref<GroupMemberSummary[]>([]);
  const version = computed(() => view.value?.state.version ?? 0);
  const baseline = ref("");
  const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== baseline.value);
  const usage = ref<AiUsage[]>([]);
  const usageError = ref("");
  const job = ref<AiJobProgress>();
  const includeUnverified = ref(true);
  const catalogs = ref<Record<string, AiCatalog>>({});
  const openLists = ref<string[]>([]);
  /** Refreshes asked for here, with the last success seen before asking. */
  const refreshing = ref<Record<string, number>>({});
  const impact = ref<AiImpact>();
  const busy = ref(false);
  const error = ref("");
  /** The card the current error belongs to, so that it can repeat the message. */
  const where = ref<Place>({});
  const notice = ref("");
  const provider = ref("");
  const comparison = ref<AiEvidence[]>([]);
  const tested = ref("");
  let controller: AbortController | undefined;
  let client: Client | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let marked: Element | undefined;

  class Rejected extends Error {
    constructor(readonly described: Described) {
      super(described.message);
    }
  }

  function formatTime(unix?: number) {
    return unix ? fmtDate(unix * 1000, "human", "datetime") : t("ai.never");
  }
  function label(key: string) {
    // A dotted feature ID cannot be a message key when another ID is its prefix.
    return t("ai.features." + featureKey(key));
  }
  const words = (group: string, key: string) => (te(`ai.${group}.${key}`) ? t(`ai.${group}.${key}`) : key);
  function id() {
    return crypto.randomUUID();
  }
  function destination(key: string) {
    return setup.value?.destinations.find(d => d.id === key);
  }
  function descriptor(key: string) {
    return [...(setup.value?.manifest.providers ?? []), ...(setup.value?.manifest.protocols ?? [])].find(
      p => p.id === destination(key)?.provider
    );
  }
  const providerName = (key: string) =>
    key === "openai" ? t("ai.compatible") : (descriptor(key)?.name ?? destination(key)?.id ?? key);
  function normalize(settings: AiSettings) {
    const s = JSON.parse(JSON.stringify(settings)) as AiSettings;
    s.connections ??= [];
    for (const c of s.connections) {
      c.allow ??= [];
      c.deny ??= [];
    }
    s.profiles ??= [];
    s.assignments ??= {};
    for (const r of setup.value?.requirements ?? []) {
      const a = (s.assignments[r.feature] ??= {
        // A stage with no assignment of its own follows the enrichment default.
        mode: r.feature.startsWith("enrich.") ? "default" : "disabled",
        profile: "",
        alternatives: [],
        data: [],
      });
      a.data ??= [];
      a.alternatives ??= [];
    }
    return s;
  }
  function cleanResponse<T>(r: TResponse<T>) {
    if (r.error || r.fromCache) throw new Rejected(describeProblem(r.status, r.data, draft.value, t, te));
    return r.data;
  }
  function unmark() {
    marked?.removeAttribute("aria-invalid");
    marked = undefined;
  }
  /** Opens the tab a message is about, brings its card into view and marks the control. */
  async function go(place: Place, invalid = false) {
    if (place.section) section.value = place.section;
    await nextTick();
    const card = place.anchor ? document.getElementById(place.anchor) : null;
    card?.scrollIntoView({ block: "center", behavior: "smooth" });
    const control = place.field ? card?.querySelector(`[data-field="${CSS.escape(place.field)}"]`) : null;
    if (control && invalid) {
      control.setAttribute("aria-invalid", "true");
      marked = control;
    }
    if (control instanceof HTMLElement && control.matches("input,textarea")) control.focus({ preventScroll: true });
  }
  async function perform(fn: (c: Client) => Promise<void>) {
    const c = client;
    if (!c || busy.value) return false;
    busy.value = true;
    error.value = "";
    where.value = {};
    notice.value = "";
    unmark();
    try {
      await fn(c);
      return true;
    } catch (e) {
      if (c !== client) return false;
      error.value = e instanceof Error ? e.message : t("ai.failed");
      if (e instanceof Rejected) {
        where.value = e.described;
        void go(e.described, true);
      }
      return false;
    } finally {
      if (c === client) busy.value = false;
    }
  }
  const loads = ref(0);
  const badAmounts = ref(0);
  provide("ai-money-errors", badAmounts);
  let jobRead = 0;
  let usageRead = 0;
  let memberRead = 0;
  let coreRead = 0;
  const usageLoading = ref(false);
  const jobLoading = ref(false);
  const jobError = ref(false);

  async function readJob(c: Client) {
    const request = ++jobRead;
    jobLoading.value = true;
    jobError.value = false;
    try {
      const next = cleanResponse(await c.job());
      if (client !== c || request !== jobRead) return;
      job.value = next;
      return next;
    } catch {
      if (client === c && request === jobRead) jobError.value = true;
    } finally {
      if (client === c && request === jobRead) jobLoading.value = false;
    }
  }

  async function load(c: Client, polling = false) {
    const revision = ++coreRead;
    const gid = tenant.value;
    const [state, options] = await Promise.all([c.state(), c.setup()]);
    if (client !== c || revision !== coreRead || (polling && (dirty.value || busy.value))) return;
    setup.value = cleanResponse(options);
    view.value = cleanResponse(state);
    draft.value = normalize(view.value.state.draft);
    loads.value++;
    baseline.value = JSON.stringify(draft.value);
    usageFilter.value = wholeMonth();
    usage.value = [];
    usageError.value = "";
    void readJob(c);
    const report = ++usageRead;
    usageLoading.value = true;
    void c
      .usage()
      .then(response => {
        if (client === c && report === usageRead) usage.value = cleanResponse(response) ?? [];
      })
      .catch(() => {
        if (client === c && report === usageRead) usageError.value = t("ai.failed");
      })
      .finally(() => {
        if (client === c && report === usageRead) usageLoading.value = false;
      });
    const names = ++memberRead;
    void api.group
      .getMembers(gid ?? undefined, controller?.signal)
      .then(people => {
        if (client === c && names === memberRead && !people.error && Array.isArray(people.data))
          members.value = people.data;
      })
      .catch(() => {}); // Names in history are optional.
    if (!destination(provider.value))
      provider.value =
        setup.value.destinations.find(d => d.id === "openrouter")?.id ?? setup.value.destinations[0]?.id ?? "";
    impact.value = undefined;
    catalogs.value = {};
    refreshing.value = {};
    comparison.value = [];
    schedule(c);
    // Saved model lists feed the suggestions of every profile, so they are read up
    // front. Nothing is asked of a provider here, and a failure costs only the suggestions.
    for (const x of view.value?.state.draft.connections ?? [])
      if (x.enabled && descriptor(x.provider)?.operations.includes("models"))
        void list(c, x.id)
          // A list that is still being refreshed has to be watched until it is done.
          .then(() => schedule(c))
          .catch(() => undefined);
  }
  function schedule(c: Client) {
    if (client !== c) return;
    clearTimeout(timer);
    if (!view.value?.state.pendingRevision && !Object.values(catalogs.value).some(cat => cat.running)) return;
    timer = setTimeout(async () => {
      if (client !== c) return;
      try {
        if (!busy.value && view.value?.state.pendingRevision) {
          const next = await readJob(c);
          if (client !== c) return;
          if (next?.status === "complete" && !dirty.value && !busy.value) {
            await load(c, true);
          }
        }
        for (const [key, cat] of Object.entries(catalogs.value)) if (cat.running) await list(c, key);
      } catch {
        if (c === client) error.value = t("ai.failed");
      }
      schedule(c);
    }, 2500);
  }
  watch(
    [tenant, session, readOnly],
    ([gid, user, offline]) => {
      controller?.abort();
      clearTimeout(timer);
      client = undefined;
      busy.value = false;
      view.value = undefined;
      draft.value = undefined;
      setup.value = undefined;
      members.value = [];
      error.value = "";
      where.value = {};
      notice.value = "";
      section.value = "overview";
      includeUnverified.value = true;
      catalogs.value = {};
      openLists.value = [];
      refreshing.value = {};
      comparison.value = [];
      impact.value = undefined;
      usageLoading.value = false;
      jobLoading.value = false;
      jobError.value = false;
      job.value = undefined;
      usage.value = [];
      usageError.value = "";
      if (!gid || !user || offline) {
        error.value = t("ai.session");
        return;
      }
      controller = new AbortController();
      client = api.ai.forGroup(gid, controller.signal);
      void perform(load).then(ok => {
        const stage = currentRoute.query.stage;
        if (
          ok &&
          client &&
          typeof stage === "string" &&
          setup.value?.requirements.some(r => r.feature === "enrich." + stage)
        )
          void go({ section: "assignments", anchor: "ai-assignment-enrich." + stage });
      });
    },
    { immediate: true, flush: "sync" }
  );
  onBeforeUnmount(() => {
    client = undefined;
    controller?.abort();
    clearTimeout(timer);
  });
  watch(
    draft,
    () => {
      impact.value = undefined;
      // A message about the saved state says nothing about what is being typed now.
      if (dirty.value) {
        notice.value = "";
        if (where.value.section) {
          error.value = "";
          where.value = {};
        }
        unmark();
      }
    },
    { deep: true }
  );

  /** Asks before throwing away edits. Used by leaving, reloading and importing. */
  async function mayDiscard() {
    if (!dirty.value) return true;
    return !(
      await confirm.open({
        title: t("confirm.discard_changes"),
        message: t("ai.discard_message"),
        tone: "destructive",
      })
    ).isCanceled;
  }
  onBeforeRouteLeave(mayDiscard);
  // Set once the owner has agreed to discard, so the reload that follows does not ask again.
  let discarding = false;
  onBeforeCollectionSwitch(async () => (discarding = await mayDiscard()));
  useEventListener(window, "beforeunload", (e: BeforeUnloadEvent) => {
    if (dirty.value && !discarding) e.preventDefault();
  });
  async function reload() {
    const c = client;
    if ((await mayDiscard()) && c === client) await perform(load);
  }

  function update(action: (c: Client) => Promise<TResponse<AIVersion>>, done: string | (() => string)) {
    return perform(async c => {
      cleanResponse(await action(c));
      if (c !== client) return;
      await load(c);
      if (c === client) notice.value = typeof done === "string" ? t(done) : done();
    });
  }
  const save = () =>
    update(
      c => c.save({ version: version.value, draft: draft.value! }),
      () =>
        t(view.value?.unpublished || !view.value?.state.activeRevision ? "ai.notices.saved" : "ai.notices.saved_same")
    );

  function priceFields(connection: string, model: string): (keyof AiPrice)[] {
    const generation = draft.value?.profiles.some(
      p => p.connection === connection && p.model === model && ["chat/completions", "responses"].includes(p.operation)
    );
    return generation ? ["request", "inputPerMillion", "outputPerMillion", "imageTokens"] : ["request"];
  }
  function setPrice(connection: string, model: string, value: number | undefined, field: keyof AiPrice = "request") {
    const c = draft.value?.connections.find(row => row.id === connection);
    if (!c) return;
    // Blank means the price is not known, which is different from free. Token rates are kept.
    const entry: Partial<AiPrice> = { ...c.prices?.[model] };
    if (value === undefined) Reflect.deleteProperty(entry, field);
    else entry[field] = value;
    const others = Object.fromEntries(Object.entries(c.prices ?? {}).filter(([name]) => name !== model));
    c.prices = Object.keys(entry).length ? { ...others, [model]: entry as AiPrice } : others;
  }
  async function added(anchor: string) {
    await nextTick();
    const card = document.getElementById(anchor);
    card?.scrollIntoView({ block: "center", behavior: "smooth" });
    card?.querySelector<HTMLElement>("input")?.focus({ preventScroll: true });
  }
  function addConnection(copy?: AiConnection) {
    const d = destination(copy?.provider ?? provider.value);
    if (!d || !draft.value) return;
    const next: AiConnection = copy
      ? {
          ...(JSON.parse(JSON.stringify(copy)) as AiConnection),
          id: id(),
          name: t("ai.copy", { name: copy.name }).slice(0, 256),
          credentialVersion: 0,
        }
      : {
          id: id(),
          name: providerName(d.id),
          provider: d.id,
          endpoint: d.endpoint,
          source: d.source,
          account: "",
          local: false,
          prices: {},
          enabled: true,
          allow: [],
          deny: [],
          timeout: Math.min(25, d.timeout),
          attempts: 1,
          concurrency: 1,
          credentialVersion: 0,
        };
    draft.value.connections.push(next);
    void added("ai-connection-" + next.id);
  }
  async function list(c: Client, key: string, offset = 0) {
    const revision = version.value;
    const cat = cleanResponse(await c.models(key, true, offset));
    if (client !== c || revision !== version.value) return;
    cat.models ??= [];
    if (offset) cat.models = [...(catalogs.value[key]?.models ?? []), ...cat.models];
    catalogs.value[key] = cat;
    const before = refreshing.value[key];
    if (before === undefined || cat.running) return;
    // Judged from what the server reports. Its times have whole seconds, so equal counts.
    const { [key]: _done, ...rest } = refreshing.value;
    refreshing.value = rest;
    const name = draft.value?.connections.find(x => x.id === key)?.name ?? "";
    if (cat.status === "complete" && cat.lastSuccess >= before)
      notice.value = t("ai.notices.models", { name, n: cat.total }, cat.total);
    else error.value = catalogFailure(cat.status, name);
  }
  /** Why a model list could not be loaded. A refusal by the spending limit has its own advice. */
  function catalogFailure(status: string, name: string) {
    if (status === "unpriced" || status === "budget") return t("ai.catalog_state." + status, { name });
    return t("ai.catalog_state.failed", { reason: words("status", status || "unavailable") });
  }
  /** A message about one tab says nothing on another, so choosing a tab puts the status back. */
  function open(tab: AiTab) {
    section.value = tab;
    error.value = "";
    where.value = {};
  }
  async function openModels(key: string) {
    const c = client;
    const connection = view.value?.state.draft.connections?.find(x => x.id === key);
    if (!c || !connection?.enabled || !descriptor(connection.provider)?.operations.includes("models")) return;
    const active = view.value?.state.active.connections?.find(x => x.id === key);
    const revision = version.value;
    try {
      await list(c, key);
      if (
        client !== c ||
        revision !== version.value ||
        !active?.enabled ||
        view.value?.state.disabled?.includes(key) ||
        connection.provider !== active.provider ||
        connection.credentialVersion !== active.credentialVersion ||
        JSON.stringify(connection.allow) !== JSON.stringify(active.allow) ||
        JSON.stringify(connection.deny) !== JSON.stringify(active.deny) ||
        !catalogs.value[key]?.stale ||
        catalogs.value[key]?.running
      )
        return;
      await c.refresh(key, { draft: false, force: false });
      if (client !== c) return;
      await list(c, key);
      schedule(c);
    } catch {
      /* Manual entry remains available during discovery outages. */
    }
  }
  function disappeared(feature: string) {
    const a = draft.value?.assignments[feature];
    return (
      draft.value?.profiles.filter(
        p =>
          (a?.profile === p.id || a?.alternatives?.includes(p.id)) &&
          (catalogs.value[p.connection]?.models.find(m => m.id === p.model)?.available === false ||
            (!catalogs.value[p.connection]?.models.some(m => m.id === p.model) &&
              matchesSaved(p) &&
              view.value?.facts?.[p.id]?.listing?.value === "unlisted"))
      ) ?? []
    );
  }
  function discover(key: string) {
    return perform(async c => {
      const before = catalogs.value[key]?.lastSuccess ?? 0;
      const result = cleanResponse(await c.refresh(key, { draft: true, force: true }));
      if (c !== client) return;
      if (!openLists.value.includes(key)) openLists.value = [...openLists.value, key];
      refreshing.value = { ...refreshing.value, [key]: before };
      await list(c, key);
      if (c !== client) return;
      if (refreshing.value[key] !== undefined) notice.value = t(result.queued ? "ai.queued" : "ai.coalesced");
      schedule(c);
    });
  }
  function toggleModels(key: string) {
    if (openLists.value.includes(key)) {
      openLists.value = openLists.value.filter(x => x !== key);
      return;
    }
    openLists.value = [...openLists.value, key];
    void perform(c => list(c, key));
  }
  function catalogLine(cat: AiCatalog, name: string) {
    if (cat.running) return t("ai.catalog_state.running");
    if (cat.status === "complete" || cat.lastSuccess)
      return t(
        cat.stale ? "ai.catalog_state.stale" : "ai.catalog_state.fresh",
        { n: cat.total, when: formatTime(cat.lastSuccess) },
        cat.total
      );
    if (!cat.status) return t("ai.catalog_state.never");
    return catalogFailure(cat.status, name);
  }
  function addProfile(p?: AiProfile) {
    const s = draft.value;
    if (!s || !s.connections.length) return;
    const copy = p
      ? { ...p, id: id(), name: t("ai.copy", { name: p.name }).slice(0, 256) }
      : ({
          id: id(),
          name: "",
          connection: (s.connections.find(c => c.enabled && !revoked(c.id)) ?? s.connections[0]!).id,
          model: "",
          operation: "",
          daily: 0,
        } as AiProfile);
    s.profiles.push(copy);
    void added("ai-profile-" + copy.id);
  }
  function matchesSaved(p: AiProfile) {
    return JSON.stringify(view.value?.state.draft.profiles?.find(x => x.id === p.id)) === JSON.stringify(p);
  }
  function verification(p: AiProfile, f: string) {
    if (!matchesSaved(p)) return "unknown";
    const e = view.value?.evidence?.find(x => x.feature === evidenceFeature(f) && x.profile === p.id);
    return e?.status ?? "unknown";
  }
  function choices(f: string) {
    const assignment = draft.value?.assignments[f];
    return options(f)
      .filter(
        p =>
          includeUnverified.value ||
          verification(p, f) === "supported" ||
          assignment?.profile === p.id ||
          assignment?.alternatives?.includes(p.id)
      )
      .sort((a, b) => Number(verification(b, f) === "supported") - Number(verification(a, f) === "supported"));
  }
  const blockedFeatures = computed(() =>
    (setup.value?.requirements ?? [])
      .filter(r => {
        const a = draft.value?.assignments[r.feature];
        if (a?.mode !== "assigned") return false;
        return (
          setup.value?.unavailable.includes(r.feature) ||
          [a.profile, ...a.alternatives].some(id => {
            const p = options(r.feature).find(p => p.id === id);
            return (
              !p ||
              verification(p, r.feature) !== "supported" ||
              !draft.value?.connections.find(c => c.id === p.connection)?.enabled
            );
          })
        );
      })
      .map(r => label(r.feature))
  );
  function options(f: string) {
    const req = setup.value?.requirements.find(r => r.feature === f);
    return (
      draft.value?.profiles.filter(
        p =>
          req?.operations.includes(p.operation) &&
          destination(draft.value?.connections.find(c => c.id === p.connection)?.provider ?? "")?.features.includes(f)
      ) ?? []
    );
  }
  /** Why a kind of data cannot be ticked for a feature, or empty when it can. */
  function dataBlocked(f: string, k: string) {
    const a = draft.value?.assignments[f];
    if (!a?.profile) return t("ai.data_blocked.no_profile");
    for (const id of [a.profile, ...a.alternatives]) {
      const p = draft.value?.profiles.find(p => p.id === id);
      const g = destination(draft.value?.connections.find(c => c.id === p?.connection)?.provider ?? "");
      if (!g?.data.includes(k)) return t("ai.data_blocked.provider", { profile: p?.name ?? "" });
      if (
        k === "photos" &&
        setup.value?.requirements.find(r => r.feature === f)?.optional?.includes("vision") &&
        !p?.vision
      )
        return t("ai.data_blocked.vision", { profile: p?.name ?? "" });
    }
    return "";
  }
  const enrichment = (f: string) => f === "enrich" || f.startsWith("enrich.");
  // The profile a stage gets from the enrichment default, if that is assigned.
  function defaultProfile() {
    const a = draft.value?.assignments.enrich;
    return a?.mode === "assigned" ? draft.value?.profiles.find(p => p.id === a.profile) : undefined;
  }
  // Profiles that would send photos with no owner-set bound on what an image costs.
  function unboundedPhotos(f: string) {
    const a = draft.value?.assignments[f];
    if (a?.mode !== "assigned" || !a.data.includes("photos")) return [];
    return [a.profile, ...a.alternatives].flatMap(id => {
      const p = draft.value?.profiles.find(p => p.id === id);
      if (!p) return [];
      const price = draft.value?.connections.find(c => c.id === p.connection)?.prices?.[p.model];
      if (!price) return [p];
      const tokens = price.inputPerMillion != null || price.outputPerMillion != null;
      const bounded = tokens
        ? price.inputPerMillion != null &&
          price.outputPerMillion != null &&
          (!price.inputPerMillion || !!price.imageTokens)
        : price.request != null;
      return bounded ? [] : [p];
    });
  }
  // Profiles a monthly limit stops: outside enrichment a generation request is
  // bounded by a fixed request price alone, so an input rate leaves it unbounded.
  function tokenPriced(f: string) {
    const a = draft.value?.assignments[f];
    if (a?.mode !== "assigned" || !(draft.value?.monthlyMicros ?? 0)) return [];
    return [a.profile, ...a.alternatives].flatMap(id => {
      const p = draft.value?.profiles.find(p => p.id === id);
      if (!p || (p.operation !== "chat/completions" && p.operation !== "responses")) return [];
      const price = draft.value?.connections.find(c => c.id === p.connection)?.prices?.[p.model];
      return price?.inputPerMillion != null ? [p] : [];
    });
  }
  const dataLabel = (k: string) => t("ai.fields." + k);
  const needs = (operations: string[]) => operations.map(op => words("operations", op)).join(t("ai.or"));
  const endpointOf = (p: AiProfile) => draft.value?.connections.find(c => c.id === p.connection)?.endpoint ?? "";

  /** Consent is asked for each run, for exactly the profiles and addresses listed. */
  async function testProfiles(ids: string[], task: string) {
    const c = client;
    const v = version.value;
    const chosen = ids.map(id => draft.value?.profiles.find(p => p.id === id)).filter(p => !!p);
    if (!c || dirty.value || !chosen.length || chosen.length !== ids.length || ids.length > 5) return;
    const { isCanceled } = await confirm.open({
      title: t(ids.length > 1 ? "ai.compare" : "ai.probe"),
      message: t("ai.consent", {
        feature: t("ai.features." + testFeatureKey(task)),
        destinations: chosen.map(p => t("ai.consent_item", { profile: p.name, endpoint: endpointOf(p) })).join("; "),
      }),
      tone: "default",
      confirmLabel: t("ai.consent_confirm"),
    });
    if (isCanceled || c !== client || v !== version.value || dirty.value) return;
    return perform(async c => {
      const input = { feature: task, profiles: ids, consent: true, version: v };
      const result =
        ids.length === 1 ? [cleanResponse(await c.probe(ids[0]!, input))] : cleanResponse(await c.compare(input));
      if (client !== c) return;
      comparison.value = result;
      tested.value = task;
      notice.value = t(result.some(e => e.attempts) ? "ai.notices.tested" : "ai.notices.not_sent", {
        feature: t("ai.features." + testFeatureKey(task)),
      });
      // A test is a paid request, so the totals move without a reload.
      // A period the report refuses is the Usage tab's to explain, not the test's.
      const report = ++usageRead;
      usageLoading.value = false;
      const f = usageFilter.value;
      const [latest, rows] = await Promise.all([
        c.state(),
        c.usage(f.from || undefined, f.to || undefined, f.member || undefined).catch(() => undefined),
      ]);
      if (client !== c || !view.value) return;
      const { evidence, facts, costMicros, estimatedMicros, unknownCostRequests, spendMicros, warning } =
        cleanResponse(latest);
      Object.assign(view.value, {
        evidence,
        facts,
        costMicros,
        estimatedMicros,
        unknownCostRequests,
        spendMicros,
        warning,
      });
      if (!rows || report !== usageRead) return;
      try {
        usage.value = cleanResponse(rows) ?? [];
        usageError.value = "";
      } catch {
        /* The rows on the Usage tab stay as they were. */
      }
    });
  }
  function plan(rollback = false) {
    return perform(async c => {
      const p = cleanResponse(await c.plan({ version: version.value, rollback }));
      if (c !== client) return;
      impact.value = p;
      await nextTick();
      const panel = document.getElementById("ai-impact");
      panel?.scrollIntoView({ block: "start", behavior: "smooth" });
      panel?.focus({ preventScroll: true });
    });
  }
  function publish(approve: string[], clear: boolean) {
    const p = impact.value;
    if (!p || dirty.value) return;
    return update(
      c => c.apply({ version: p.version, digest: p.digest, approve, clear }, p.rollback),
      // Read from the reloaded state. A publication that needs a new index only goes live later.
      () => {
        const st = view.value?.state;
        if (st?.pendingRevision) return t("ai.notices.staged", { revision: st.pendingRevision });
        if (p.rollback)
          return t("ai.notices.rolled_back", { revision: p.rollbackRevision, next: st?.activeRevision ?? p.to });
        return t("ai.notices.published", { revision: st?.activeRevision ?? p.to });
      }
    );
  }
  function command(action: string) {
    return update(c => c.command({ key: id(), version: version.value, action }), "ai.notices.job_" + action);
  }
  function changeMode(f: string, mode: string) {
    if (draft.value)
      draft.value.assignments[f] = {
        mode,
        profile: "",
        data: [],
        alternatives: [],
      };
  }
  /** Takes a card out of the draft. A saved one asks first, because nothing brings just that card back. */
  async function remove(list: { name: string }[], index: number, kept: boolean) {
    const item = list[index];
    if (!item) return;
    if (kept) {
      const { isCanceled } = await confirm.open({
        title: t("ai.remove"),
        message: t("ai.remove_warning", { name: item.name || t("ai.unnamed") }),
        tone: "destructive",
      });
      if (isCanceled) return;
    }
    const at = list.indexOf(item);
    if (at >= 0) list.splice(at, 1);
  }
  async function disable(connection: AiConnection) {
    const c = client;
    const v = version.value;
    const { isCanceled } = await confirm.open({
      title: t("ai.disable"),
      message: t("ai.disable_warning", { name: connection.name }),
      tone: "destructive",
    });
    if (isCanceled || c !== client || v !== version.value || dirty.value) return;
    return update(
      api => api.disable(connection.id, { version: v }),
      () => t("ai.notices.disabled", { name: connection.name })
    );
  }
  async function setOverride(profile: string, field: string, value: string, reason: string, done: () => void) {
    const ok = await update(
      c => c.override(profile, { version: version.value, field, value, reason }),
      value ? "ai.notices.override" : "ai.notices.override_reset"
    );
    if (ok) done();
  }
  async function importDefaults() {
    if (!view.value || !(await mayDiscard())) return;
    draft.value = normalize(view.value.migration);
    section.value = "profiles";
  }
  // The server's default period is the current UTC month, so show exactly that.
  function wholeMonth() {
    const now = new Date();
    const day = (d: Date) => d.toISOString().slice(0, 10);
    return { from: day(new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1))), to: day(now), member: "" };
  }
  const usageFilter = ref(wholeMonth());
  function reloadUsage(from: string, to: string, member: string) {
    usageError.value = "";
    return perform(async c => {
      const report = ++usageRead;
      usageLoading.value = false;
      try {
        const rows = cleanResponse(await c.usage(from || undefined, to || undefined, member || undefined));
        if (c === client && report === usageRead) usage.value = rows ?? [];
      } catch (e) {
        if (client !== c || report !== usageRead) return;
        // Rows of another period must not stay under a filter that failed.
        usage.value = [];
        usageError.value = e instanceof Error ? e.message : t("ai.failed");
        throw e;
      }
    });
  }
  const latest = computed(() =>
    Math.max(0, ...(view.value?.evidence ?? []).filter(e => e.status === "supported").map(e => e.testedAt))
  );
  const chosen = computed(() => (provider.value ? destination(provider.value) : undefined));
  const saved = (key: string) => !dirty.value && view.value?.state.draft.connections?.some(c => c.id === key) === true;
  const everSaved = (key: string) => view.value?.state.draft.connections?.some(c => c.id === key) === true;
  const revoked = (key: string) => view.value?.state.disabled?.includes(key) === true;
  /** What a connection switched off by "Disable now" still needs before it works again. */
  function revokedStep(c: AiConnection) {
    if (!c.enabled) return "enable";
    if (c.source !== "keyless" && !c.credentialVersion) return "key";
    return "publish";
  }
  const state = computed(() =>
    draftState({
      dirty: dirty.value,
      version: version.value,
      pending: view.value?.state.pendingRevision ?? 0,
      unpublished: view.value?.unpublished ?? 0,
    })
  );
  const reviewBlocked = computed(() => {
    if (!view.value) return t("ai.review_blocked.loading");
    if (dirty.value) return t("ai.review_blocked.unsaved");
    if (!version.value) return t("ai.review_blocked.empty");
    if (view.value.state.pendingRevision)
      return t("ai.review_blocked.pending", { revision: view.value.state.pendingRevision });
    return "";
  });
  const canRollback = computed(
    () => !!view.value?.state.previousRevision && view.value.state.previousUntil > Date.now() / 1000
  );
  const limitReached = computed(() => {
    const cap = view.value?.state.active.monthlyMicros ?? 0;
    return !!view.value?.state.activeRevision && cap > 0 && view.value.spendMicros >= cap;
  });
  /** Why the earlier revision cannot be restored, known before anyone asks for it. */
  const rollbackBlocked = computed(() => {
    const r = view.value?.rollbackBlocked;
    return canRollback.value && r ? describeProblem(422, r, view.value?.state.draft, t, te).message : "";
  });
  /** Connections that "Disable now" switched off and this publication would switch back on. */
  const reactivated = computed(() => {
    const ids = new Set(
      (impact.value?.flows ?? []).map(f => draft.value?.profiles.find(p => p.id === f.profile)?.connection)
    );
    return (draft.value?.connections ?? []).filter(c => ids.has(c.id) && revoked(c.id)).map(c => c.name);
  });
  /** What the published settings do for a feature, for the overview badge. */
  function activeAssignment(f: string) {
    const assignments = view.value?.state.active.assignments;
    return assignments?.[f]?.mode === "default" ? assignments.enrich : assignments?.[f];
  }
  function published(f: string) {
    const st = view.value?.state;
    if (!st?.activeRevision)
      return view.value?.legacy.routes.some(x => x.feature === f && x.available) ? "legacy" : "off";
    const a = activeAssignment(f);
    if (a?.mode !== "assigned") return "off";
    const p = st.active.profiles?.find(x => x.id === a.profile);
    if (p && st.disabled?.includes(p.connection)) return a.alternatives?.length ? "default_stopped" : "stopped";
    return "on";
  }
  const jobBlocked = computed(() => {
    if (dirty.value) return t("ai.job_blocked.unsaved");
    if (view.value?.state.pendingRevision || view.value?.canRebuild) return "";
    const search = view.value?.state.active.assignments;
    if (!view.value?.state.activeRevision || !["search", "photos"].some(f => search?.[f]?.mode === "assigned"))
      return t("ai.job_blocked.none");
    return t("ai.job_blocked.other");
  });
  function profileTests(p: AiProfile) {
    return (setup.value?.requirements ?? [])
      .filter(r => evidenceFeature(r.feature) === r.feature && options(r.feature).some(x => x.id === p.id))
      .map(r => ({
        feature: r.feature,
        evidence: matchesSaved(p)
          ? view.value?.evidence?.find(e => e.profile === p.id && e.feature === r.feature && e.testedAt)
          : undefined,
      }));
  }
  const usedBy = (p: AiProfile) =>
    (setup.value?.requirements ?? [])
      .filter(r =>
        [
          draft.value?.assignments[r.feature]?.profile,
          ...(draft.value?.assignments[r.feature]?.alternatives ?? []),
        ].includes(p.id)
      )
      .map(r => label(r.feature));
</script>
<template>
  <section data-ai-settings class="grid min-w-0 grid-cols-1 gap-4">
    <AppPageHeader
      :level="2"
      :title="t('ai.title')"
      :back="{ to: '/collection/tools', label: t('collection.tabs.tools') }"
      class="mb-0"
    >
      <template #description>{{ t("ai.summary") }}</template>
      <template #actions>
        <Button variant="outline" :disabled="busy || !tenant" @click="reload">{{ t("ai.reload") }}</Button>
      </template>
    </AppPageHeader>
    <Card class="grid grid-cols-1 gap-4 p-4 md:p-6">
      <template v-if="view && setup">
        <div class="grid grid-cols-2 gap-3 rounded-md bg-muted/60 p-3 lg:grid-cols-4" data-ai-summary>
          <div>
            <small>{{ t("ai.active") }}</small><b>{{
              view.state.activeRevision ? t("ai.revision_n", { revision: view.state.activeRevision }) : t("ai.legacy")
            }}</b>
          </div>
          <div>
            <small>{{ t("ai.draft") }}</small><b>{{ t("ai.state_short." + state) }}</b>
          </div>
          <div>
            <small>{{ t("ai.last_test") }}</small><b>{{ formatTime(latest) }}</b>
          </div>
          <div data-ai-month>
            <small>{{ t("ai.month") }}</small><b>{{ formatMicros(view.costMicros) }}</b>
            <small v-if="view.estimatedMicros">{{
              t("ai.month_estimated", { amount: formatMicros(view.estimatedMicros) })
            }}</small>
            <small v-if="view.unknownCostRequests">{{
              t("ai.month_unknown", { count: view.unknownCostRequests }, view.unknownCostRequests)
            }}</small>
          </div>
        </div>
        <p v-if="blockedFeatures.length" role="status">
          {{ t("ai.needs_review", { features: blockedFeatures.join(", ") }) }}
        </p>
        <p v-if="limitReached" role="alert" data-ai-limit-reached>{{ t("ai.limit_reached") }}</p>
        <p v-else-if="view.warning" role="alert">{{ t("ai.warning") }}</p>
      </template>
      <p v-if="!view && error" class="text-destructive" role="alert">{{ error }}</p>
      <p v-else-if="!view && busy" role="status">{{ t("ai.working") }}</p>
    </Card>
    <ReviewPanel
      v-if="impact && draft"
      :key="impact.digest + String(impact.rollback)"
      :impact="impact"
      :draft="draft"
      :published="view?.state.active"
      :unpublished="!!view?.unpublished"
      :busy="busy"
      :reactivated="reactivated"
      @apply="publish"
      @cancel="impact = undefined"
      @go="go($event)"
    />
    <template v-if="view && setup && draft">
      <nav :aria-label="t('ai.title')" class="flex flex-wrap gap-1">
        <Button
          v-for="tab in tabs"
          :key="tab"
          size="sm"
          :variant="section === tab ? 'default' : 'outline'"
          :aria-pressed="section === tab"
          @click="open(tab)"
          >{{ t("ai." + tab) }}</Button
        >
      </nav>
      <fieldset :disabled="busy" class="grid min-w-0 grid-cols-1 gap-4">
        <Card v-if="section === 'overview'" class="grid grid-cols-1 gap-4 p-5">
          <div>
            <h3>{{ t("ai.current") }}</h3>
            <p>
              {{
                view.state.activeRevision
                  ? t("ai.current_help", { revision: view.state.activeRevision })
                  : t("ai.current_help_legacy")
              }}
            </p>
            <p v-if="state === 'unpublished'" data-ai-differs>{{ t("ai.draft_differs") }}</p>
            <p v-if="canRollback" data-ai-rollback-help>
              {{
                t("ai.rollback_help", {
                  revision: view.state.previousRevision,
                  until: formatTime(view.state.previousUntil),
                })
              }}
              <template v-if="rollbackBlocked">{{ rollbackBlocked }}</template>
            </p>
          </div>
          <div
            v-for="r in setup.requirements"
            :key="r.feature"
            class="flex flex-wrap items-start justify-between gap-2 border-t pt-3"
            :data-ai-feature="r.feature"
          >
            <div>
              {{ label(r.feature) }}
              <small>{{ t("ai.feature_help." + featureKey(r.feature)) }}</small>
              <small v-if="setup.unavailable.includes(r.feature)">{{
                t("ai.driver", { driver: view.legacy.driver })
              }}</small>
              <template v-if="!view.state.activeRevision">
                <p v-for="route in view.legacy.routes.filter(x => x.feature === r.feature)" :key="route.model">
                  {{ route.model }} · {{ route.origin || route.provider }}
                  <small
                    >{{ t(route.vision ? "ai.images" : "ai.text") }}
                    {{ route.available ? "" : "· " + t("ai.unavailable") }}</small
                  >
                </p>
              </template>
              <template v-else
                ><p
                  v-for="p in view.state.active.profiles?.filter(x => x.id === activeAssignment(r.feature)?.profile)"
                  :key="p.id"
                >
                  {{ p.name }} · {{ p.model
                  }}<small>{{ view.state.active.connections.find(c => c.id === p.connection)?.endpoint }}</small>
                </p></template
              >
            </div>
            <Badge :variant="published(r.feature) === 'on' ? 'default' : 'secondary'">{{
              t("ai.published_state." + published(r.feature))
            }}</Badge>
          </div>
          <p>
            {{
              t("ai.limits", {
                tag: view.legacy.tagLimit,
                garage: view.legacy.garageLimit,
              })
            }}
          </p>
          <p v-if="view.blocked.length">{{ t("ai.mismatch") }} {{ view.blocked.join(", ") }}</p>
          <Button
            v-if="!view.state.activeRevision && view.migration.profiles?.length"
            class="w-fit"
            variant="outline"
            :disabled="!!view.blocked.length"
            @click="importDefaults"
            >{{ t("ai.import") }}</Button
          >
          <HistoryList :rows="view.history" :draft="draft" :members="members" />
        </Card>
        <template v-else-if="section === 'connections'">
          <Card class="grid grid-cols-1 gap-3 p-5">
            <h3>{{ t("ai.connections") }}</h3>
            <p>{{ t("ai.connection_help") }}</p>
            <div class="flex flex-wrap items-end gap-3">
              <label class="min-w-0 flex-1"
                >{{ t("ai.destination")
                }}<FormSelect
                  v-model="provider"
                  :options="setup.destinations.map(d => ({ value: d.id, label: providerName(d.id) }))"
              /></label>
              <Button variant="outline" :disabled="!chosen || !descriptor(provider)?.ready" @click="addConnection()">{{
                t("ai.add_connection")
              }}</Button>
            </div>
            <small v-if="te('ai.provider_hints.' + provider.replaceAll('-', '_'))" data-ai-provider-hint>{{
              t("ai.provider_hints." + provider.replaceAll("-", "_"))
            }}</small>
            <details>
              <summary>{{ t("ai.catalog") }}</summary>
              <ul class="grid grid-cols-1 gap-2 py-2 text-sm">
                <li
                  v-for="d in [...setup.manifest.providers, ...setup.manifest.protocols].filter(d => d.ready)"
                  :key="d.id + String(d.custom)"
                >
                  <b>{{ d.custom ? t("ai.compatible") : d.name }}</b>
                  <small>{{
                    d.operations
                      .filter(op => te("ai.operations_short." + op))
                      .map(op => t("ai.operations_short." + op))
                      .join(", ")
                  }}</small>
                </li>
              </ul>
              <p data-ai-unsupported>
                {{
                  t(
                    "ai.unsupported_providers",
                    {
                      n: new Set(setup.manifest.providers.filter(d => !d.ready).map(d => d.id)).size,
                      compatible: t("ai.compatible"),
                    },
                    new Set(setup.manifest.providers.filter(d => !d.ready).map(d => d.id)).size
                  )
                }}
              </p>
            </details>
          </Card>
          <p v-if="!draft.connections.length">{{ t("ai.no_connections") }}</p>
          <Card
            v-for="(c, i) in draft.connections"
            :id="'ai-connection-' + c.id"
            :key="c.id"
            class="grid grid-cols-1 gap-4 p-5"
            data-ai-connection
          >
            <h3 class="flex flex-wrap items-center gap-2">
              {{ c.name || t("ai.unnamed") }} <Badge variant="secondary">{{ providerName(c.provider) }}</Badge>
              <Badge v-if="revoked(c.id)" variant="destructive">{{ t("ai.disabled_badge") }}</Badge>
              <Badge v-else-if="!everSaved(c.id)" variant="outline">{{ t("ai.not_saved_badge") }}</Badge>
            </h3>
            <p v-if="where.anchor === 'ai-connection-' + c.id && error" role="alert">{{ error }}</p>
            <p v-if="revoked(c.id)" data-ai-revoked>
              {{ t("ai.revoked." + revokedStep(c)) }}
            </p>
            <ConnectionFields
              v-if="destination(c.provider) && descriptor(c.provider)"
              v-model="draft.connections[i]!"
              :destination="destination(c.provider)!"
              :descriptor="descriptor(c.provider)!"
              :saved="saved(c.id)"
              :local-allowed="setup.local"
              :locked="everSaved(c.id)"
              :revoked="revoked(c.id)"
              @credential="secret => update(api => api.secret(c.id, { version, secret }), 'ai.notices.key')"
            />
            <p v-else>{{ t("ai.unavailable") }}</p>
            <small
              >{{ t("ai.used_by") }}
              {{
                draft.profiles
                  .filter(p => p.connection === c.id)
                  .map(p => p.name)
                  .join(", ") || t("ai.used_by_none")
              }}</small
            >
            <div class="flex flex-wrap items-center gap-2">
              <template v-if="descriptor(c.provider)?.operations.includes('models')">
                <Button
                  size="sm"
                  variant="outline"
                  :disabled="!saved(c.id) || revoked(c.id) || !c.enabled"
                  @click="discover(c.id)"
                  >{{ t("ai.discover") }}</Button
                >
                <Button size="sm" variant="outline" :disabled="!saved(c.id)" @click="toggleModels(c.id)">{{
                  t(openLists.includes(c.id) ? "ai.hide_models" : "ai.cached")
                }}</Button>
              </template>
              <Button v-if="everSaved(c.id)" size="sm" variant="outline" @click="addConnection(c)">{{
                t("ai.copy_connection")
              }}</Button>
              <Button
                size="sm"
                variant="outline"
                :disabled="draft.profiles.some(p => p.connection === c.id)"
                @click="remove(draft.connections, i, everSaved(c.id))"
                >{{ t("ai.remove") }}</Button
              >
              <Button
                v-if="everSaved(c.id)"
                size="sm"
                variant="destructive-outline"
                :disabled="!saved(c.id) || revoked(c.id)"
                @click="disable(c)"
                >{{ t("ai.disable") }}</Button
              >
            </div>
            <small v-if="!saved(c.id)">{{ t("ai.connection_save_first") }}</small>
            <small v-else-if="revoked(c.id) || !c.enabled">{{ t("ai.discover_disabled") }}</small>
            <small v-if="draft.profiles.some(p => p.connection === c.id)">{{ t("ai.remove_in_use") }}</small>
            <template v-if="catalogs[c.id] && openLists.includes(c.id)">
              <p data-ai-catalog role="status">{{ catalogLine(catalogs[c.id]!, c.name) }}</p>
              <small v-if="catalogs[c.id]?.retryAt"
                >{{ t("ai.retry_at") }} {{ formatTime(catalogs[c.id]?.retryAt) }}</small
              >
              <ul v-if="catalogs[c.id]!.models.length" class="max-h-52 overflow-auto text-sm">
                <li v-for="m in catalogs[c.id]?.models" :key="m.id">
                  {{ m.id }} <small v-if="!m.available" class="!inline">{{ t("ai.unlisted") }}</small>
                  <small v-else-if="m.price" class="!inline">· {{ describeListedPrice(m, t) }}</small>
                </li>
              </ul>
              <Button
                v-if="catalogs[c.id]!.models.length < catalogs[c.id]!.total"
                variant="outline"
                @click="perform(api => list(api, c.id, catalogs[c.id]!.models.length))"
                >{{ t("ai.more") }}</Button
              >
            </template>
          </Card>
        </template>
        <template v-else-if="section === 'profiles'">
          <Card class="grid grid-cols-1 gap-3 p-5">
            <h3>{{ t("ai.profiles") }}</h3>
            <p>{{ t("ai.profiles_help") }}</p>
            <div class="flex flex-wrap items-center gap-2">
              <Button variant="outline" :disabled="!draft.connections.length" @click="addProfile()">{{
                t("ai.new_profile")
              }}</Button>
              <small v-if="!draft.connections.length">{{ t("ai.first") }}</small>
            </div>
          </Card>
          <Card
            v-for="(p, i) in draft.profiles"
            :id="'ai-profile-' + p.id"
            :key="p.id"
            class="grid min-w-0 grid-cols-1 gap-4 p-5"
            data-ai-profile
          >
            <h3>{{ p.name || t("ai.new_profile_title") }}</h3>
            <p v-if="where.anchor === 'ai-profile-' + p.id && error" role="alert">{{ error }}</p>
            <ProfileFields
              v-model="draft.profiles[i]!"
              :connections="draft.connections"
              :stopped="draft.connections.filter(c => !c.enabled || revoked(c.id)).map(c => c.id)"
              :providers="[...setup.manifest.providers, ...setup.manifest.protocols]"
              :destinations="setup.destinations"
              :catalog="catalogs[p.connection]"
              :min-score="view.legacy.minScore"
              @open="openModels(p.connection)"
            />
            <small>{{ t("ai.used_by") }} {{ usedBy(p).join(", ") || t("ai.used_by_none") }}</small>
            <ul v-if="profileTests(p).length" class="grid grid-cols-1 gap-1 text-sm" data-ai-evidence>
              <li v-for="row in profileTests(p)" :key="row.feature">
                <b>{{ t("ai.features." + testFeatureKey(row.feature)) }}</b> ·
                <template v-if="row.evidence">
                  {{ describeOutcome(row.evidence, t, te) }}
                  <small
                    >{{ formatTime(row.evidence.testedAt) }} · {{ formatDuration(row.evidence.latencyMs)
                    }}<template v-if="row.evidence.signals?.length">
                      · {{ row.evidence.signals.map(s => words("signals", s)).join(", ") }}</template
                    ><template v-if="row.evidence.attempts"> · {{ describeCost(row.evidence, t) }}</template
                    ><template v-if="row.evidence.servedModel">
                      · {{ t("ai.served", { model: row.evidence.servedModel }) }}</template
                    ></small
                  >
                </template>
                <template v-else>{{ t(matchesSaved(p) ? "ai.not_tested" : "ai.not_tested_changed") }}</template>
              </li>
            </ul>
            <small v-else-if="p.operation">{{ t("ai.no_feature_for_profile") }}</small>
            <ProfileOverrides
              v-if="matchesSaved(p)"
              :facts="view.facts?.[p.id] ?? {}"
              :dirty="dirty"
              :busy="busy"
              @set="(field, value, reason, done) => setOverride(p.id, field, value, reason, done)"
            />
            <div class="flex flex-wrap items-center gap-2">
              <Button variant="outline" @click="addProfile(p)">{{ t("ai.duplicate") }}</Button>
              <Button
                variant="outline"
                :disabled="usedBy(p).length > 0"
                @click="remove(draft.profiles, i, view.state.draft.profiles?.some(x => x.id === p.id) === true)"
                >{{ t("ai.remove") }}</Button
              >
              <small v-if="usedBy(p).length">{{ t("ai.remove_profile_in_use") }}</small>
            </div>
          </Card>
          <TestPanel
            v-if="draft.profiles.length"
            :requirements="setup.requirements"
            :unavailable="setup.unavailable"
            :candidates="options"
            :endpoint="endpointOf"
            :results="comparison"
            :tested="tested"
            :dirty="dirty"
            :busy="busy"
            @run="testProfiles"
            @costs="section = 'usage'"
          />
        </template>
        <template v-else-if="section === 'assignments'">
          <p>{{ t("ai.assignments_help") }}</p>
          <p>{{ t("ai.sensitive") }}</p>
          <label><Checkbox v-model="includeUnverified" /> {{ t("ai.include_unverified") }}</label>
          <template v-for="r in setup.requirements" :key="r.feature">
            <template v-if="r.feature === 'enrich'">
              <h3>{{ t("ai.enrichment") }}</h3>
              <p>{{ t("ai.enrichment_help") }}</p>
            </template>
            <Card
              :id="'ai-assignment-' + r.feature"
              :data-ai-enrichment="enrichment(r.feature) ? '' : undefined"
              class="grid grid-cols-1 gap-3 p-5"
              data-ai-assignment
            >
              <div>
                <h4 v-if="enrichment(r.feature)">{{ label(r.feature) }}</h4>
                <h3 v-else>{{ label(r.feature) }}</h3>
                <small>{{ t("ai.feature_help." + featureKey(r.feature)) }}</small>
              </div>
              <p v-if="where.anchor === 'ai-assignment-' + r.feature && error" role="alert">{{ error }}</p>
              <p v-for="p in disappeared(r.feature)" :key="p.id" role="status">
                {{ t("ai.model_disappeared", { model: p.model }) }}
              </p>
              <p v-if="setup.unavailable.includes(r.feature)">
                {{ t("ai.driver", { driver: view.legacy.driver }) }}
              </p>
              <label
                >{{ t("ai.mode")
                }}<FormSelect
                  :model-value="draft.assignments[r.feature]!.mode"
                  :options="[
                    ...(r.feature.startsWith('enrich.') ? [{ value: 'default', label: t('ai.use_default') }] : []),
                    { value: 'disabled', label: t('ai.disabled') },
                    { value: 'assigned', label: t('ai.assigned'), disabled: setup.unavailable.includes(r.feature) },
                  ]"
                  @update:model-value="changeMode(r.feature, $event)"
              /></label>
              <p v-if="draft.assignments[r.feature]!.mode === 'default'">
                {{
                  defaultProfile()
                    ? t("ai.uses_default_profile", { profile: defaultProfile()!.name })
                    : draft.assignments.enrich?.mode === "assigned"
                      ? t("ai.uses_default")
                      : t("ai.default_off")
                }}
              </p>
              <template v-if="draft.assignments[r.feature]!.mode === 'assigned'">
                <label
                  >{{ t("ai.profile")
                  }}<FormSelect
                    v-model="draft.assignments[r.feature]!.profile"
                    data-field="profile"
                    :options="[
                      { value: '', label: t('ai.choose'), disabled: true },
                      ...choices(r.feature).map(p => ({
                        value: p.id,
                        label: t('ai.profile_choice', {
                          name: p.name,
                          model: p.model,
                          status: words('status', verification(p, r.feature)),
                        }),
                      })),
                    ]"
                    @change="
                      draft.assignments[r.feature]!.data = [];
                      draft.assignments[r.feature]!.alternatives = [];
                    "
                /></label>
                <p v-if="!options(r.feature).length" data-ai-empty>
                  {{ t("ai.no_profile_for", { use: needs(r.operations) }) }}
                  <Button size="sm" variant="outline" class="ml-1" @click="section = 'profiles'">{{
                    t("ai.review.go", { tab: t("ai.profiles") })
                  }}</Button>
                </p>
                <p v-else-if="!choices(r.feature).length" data-ai-empty>{{ t("ai.no_tested_profile") }}</p>
                <template
                  v-for="p in options(r.feature).filter(x => x.id === draft?.assignments[r.feature]?.profile)"
                  :key="p.id"
                >
                  <p v-if="verification(p, r.feature) !== 'supported'" role="status" data-ai-untested>
                    {{ t("ai.default_untested", { status: words("status", verification(p, r.feature)) }) }}
                    <Button
                      size="sm"
                      variant="outline"
                      class="ml-1"
                      @click="go({ section: 'profiles', anchor: 'ai-test' })"
                      >{{ t("ai.review.go", { tab: t("ai.profiles") }) }}</Button
                    >
                  </p>
                </template>
                <template v-if="['invoice', 'odometer'].includes(r.feature)">
                  <p>{{ t("ai.alternatives") }}</p>
                  <label
                    v-for="p in choices(r.feature).filter(p => p.id !== draft?.assignments[r.feature]?.profile)"
                    :key="p.id"
                    ><Checkbox
                      :model-value="draft.assignments[r.feature]!.alternatives.includes(p.id)"
                      @update:model-value="
                        draft.assignments[r.feature]!.alternatives = toggled(
                          draft.assignments[r.feature]!.alternatives,
                          p.id,
                          $event === true
                        )
                      "
                    />
                    {{ p.name }}</label
                  >
                </template>
                <label v-if="enrichment(r.feature)"
                  >{{ t("ai.escalate")
                  }}<FormSelect
                    :model-value="draft.assignments[r.feature]!.alternatives[0] ?? ''"
                    :options="[
                      { value: '', label: t('ai.no_escalation') },
                      ...choices(r.feature)
                        .filter(p => p.id !== draft?.assignments[r.feature]?.profile)
                        .map(p => ({
                          value: p.id,
                          label: t('ai.profile_choice', {
                            name: p.name,
                            model: p.model,
                            status: words('status', verification(p, r.feature)),
                          }),
                        })),
                    ]"
                    @update:model-value="draft.assignments[r.feature]!.alternatives = $event ? [$event] : []"
                  /><small>{{ t("ai.escalate_help") }}</small></label
                >
                <div>
                  <p class="!font-medium !text-foreground">{{ t("ai.data") }}</p>
                  <small data-ai-data-rule>{{
                    t("ai.data_rules." + (enrichment(r.feature) ? "enrich" : featureKey(r.feature)))
                  }}</small>
                  <small v-if="!draft.assignments[r.feature]!.profile">{{ t("ai.data_blocked.no_profile") }}</small>
                </div>
                <div class="grid grid-cols-1 gap-2 sm:grid-cols-2" data-field="data">
                  <label v-for="k in r.data" :key="k"
                    ><Checkbox
                      :model-value="draft.assignments[r.feature]!.data.includes(k)"
                      :disabled="!!dataBlocked(r.feature, k) && !draft.assignments[r.feature]!.data.includes(k)"
                      @update:model-value="
                        draft.assignments[r.feature]!.data = toggled(
                          draft.assignments[r.feature]!.data,
                          k,
                          $event === true
                        )
                      "
                    />
                    {{ dataLabel(k) }}
                    <small v-if="draft.assignments[r.feature]!.profile && dataBlocked(r.feature, k)">{{
                      dataBlocked(r.feature, k)
                    }}</small></label
                  >
                </div>
                <template v-if="enrichment(r.feature)">
                  <p v-for="p in unboundedPhotos(r.feature)" :key="p.id" role="status">
                    {{ t("ai.photos_unbounded", { profile: p.name, model: p.model }) }}
                  </p>
                </template>
                <template v-else>
                  <p v-for="p in tokenPriced(r.feature)" :key="p.id" role="status" data-ai-token-priced>
                    {{ t("ai.token_priced", { profile: p.name, model: p.model }) }}
                  </p>
                </template>
              </template>
            </Card>
          </template>
        </template>
        <template v-else-if="section === 'usage'">
          <Card id="ai-budget" :key="loads" class="grid grid-cols-1 gap-3 p-5" data-ai-budget>
            <h3>{{ t("ai.budget") }}</h3>
            <p>{{ t("ai.micro") }}</p>
            <p v-if="where.anchor === 'ai-budget' && error" role="alert">{{ error }}</p>
            <p data-ai-counted>{{ t("ai.month_limit", { amount: formatMicros(view.spendMicros) }) }}</p>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <label
                >{{ t("ai.warn")
                }}<MoneyInput v-model="draft.warningMicros" :blank="0" field="warningMicros" /><small>{{
                  t("ai.warn_help")
                }}</small></label
              >
              <label
                >{{ t("ai.cap") }}<MoneyInput v-model="draft.monthlyMicros" :blank="0" field="monthlyMicros" /><small>{{
                  t("ai.cap_help")
                }}</small
                ><small
                  v-if="
                    view.state.activeRevision && (draft.monthlyMicros ?? 0) !== (view.state.active.monthlyMicros ?? 0)
                  "
                  data-ai-cap-published
                  >{{
                    view.state.active.monthlyMicros
                      ? t("ai.cap_published", { amount: formatMicros(view.state.active.monthlyMicros) })
                      : t("ai.cap_published_none")
                  }}</small
                ></label
              >
            </div>
            <h4>{{ t("ai.prices") }}</h4>
            <p>{{ t("ai.price_help") }}</p>
            <p v-if="!draft.connections.length">{{ t("ai.no_prices") }}</p>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <template v-for="c in draft.connections" :key="c.id">
                <label v-if="descriptor(c.provider)?.operations.includes('models')">
                  {{ t("ai.catalog_price", { connection: c.name }) }}
                  <MoneyInput
                    :model-value="c.prices?.['']?.request"
                    :placeholder="t('ai.price_unknown')"
                    @update:model-value="setPrice(c.id, '', $event)"
                  />
                </label>
                <fieldset
                  v-for="model in new Set(
                    draft.profiles.filter(p => p.connection === c.id && p.model).map(p => p.model)
                  )"
                  :key="model"
                  class="grid min-w-0 gap-2"
                >
                  <legend class="break-all font-medium">{{ c.name }} · {{ model }}</legend>
                  <label v-for="field in priceFields(c.id, model)" :key="field">
                    <template v-if="field === 'imageTokens'">
                      {{ t("ai.imageTokens") }}
                      <input
                        type="number"
                        min="1"
                        max="1048576"
                        :value="c.prices?.[model]?.imageTokens"
                        @change="
                          setPrice(
                            c.id,
                            model,
                            ($event.target as HTMLInputElement).value
                              ? ($event.target as HTMLInputElement).valueAsNumber
                              : undefined,
                            field
                          )
                        "
                      />
                    </template>
                    <template v-else>
                      {{ field === "request" ? t("ai.price", { connection: c.name, model }) : t("ai." + field) }}
                      <MoneyInput
                        :model-value="c.prices?.[model]?.[field]"
                        :placeholder="t('ai.price_unknown')"
                        @update:model-value="setPrice(c.id, model, $event, field)"
                      />
                    </template>
                  </label>
                </fieldset>
              </template>
            </div>
          </Card>
          <UsagePanel
            v-model:from="usageFilter.from"
            v-model:to="usageFilter.to"
            v-model:member="usageFilter.member"
            :rows="usage"
            :draft="draft"
            :members="members"
            :busy="busy"
            :loading="usageLoading"
            :error="usageError"
            @filter="reloadUsage"
          />
        </template>
        <Card v-else class="grid grid-cols-1 gap-3 p-5" data-ai-jobs>
          <h3>{{ t("ai.jobs") }}</h3>
          <p>{{ t("ai.job_help") }}</p>
          <div v-if="jobError" role="alert" class="flex items-center gap-2">
            {{ t("ai.failed") }}
            <Button variant="outline" size="sm" @click="client && readJob(client)">{{ t("global.retry") }}</Button>
          </div>
          <p v-else-if="jobLoading && !job" role="status">{{ t("global.loading") }}</p>
          <template v-if="job?.revision">
            <p role="status">
              {{ t("ai.job_progress", { ...job, status: words("status", job.status) }) }}
              <template v-if="job.failure"> · {{ words("status", job.failure) }}</template>
              <template v-if="job.retryAt"> · {{ t("ai.retry_at") }} {{ formatTime(job.retryAt) }}</template>
            </p>
            <progress
              v-if="job.processed + job.remaining"
              class="w-full"
              :aria-label="t('ai.jobs')"
              :max="job.processed + job.remaining"
              :value="job.processed"
            />
          </template>
          <div class="flex flex-wrap gap-2">
            <Button
              v-for="action in view.state.pendingRevision
                ? ['pause', 'resume', 'retry', 'cancel']
                : ['repair', 'rebuild']"
              :key="action"
              variant="outline"
              :disabled="!!jobBlocked"
              @click="command(action)"
              >{{ t("ai.job_actions." + action) }}</Button
            >
          </div>
          <p v-if="jobBlocked" data-ai-job-blocked>{{ jobBlocked }}</p>
        </Card>
      </fieldset>
      <!-- The bar floats over the foot of the page, so the room it keeps has to come last. -->
      <ActionBar
        class="order-last"
        :reviewing="!!(impact && draft)"
        :state="state"
        :busy="busy"
        :error="error"
        :notice="notice"
        :review-blocked="reviewBlocked"
        :save-blocked="badAmounts > 0 ? t('ai.money_blocked') : ''"
        :can-rollback="canRollback"
        :rollback-revision="view.state.previousRevision"
        :rollback-blocked="rollbackBlocked"
        :published="view.state.activeRevision"
        :pending="view.state.pendingRevision"
        @save="save"
        @review="plan()"
        @rollback="plan(true)"
      />
    </template>
    <EnrichLimitsCard />
  </section>
</template>
<style scoped>
  [data-ai-settings] {
    overflow-wrap: anywhere;
  }
  [data-ai-settings] :deep(label) {
    font-size: 0.875rem;
    font-weight: 500;
  }
  [data-ai-settings] :deep(input),
  [data-ai-settings] :deep(textarea) {
    display: block;
    width: 100%;
    min-height: 2.5rem;
    margin-top: 0.25rem;
    padding: 0.5rem 0.75rem;
    background: hsl(var(--background));
    color: inherit;
    @apply border border-solid border-input;
    border-radius: 0.375rem;
    font-size: 0.875rem;
  }
  [data-ai-settings] :deep(:is(input, textarea):focus-visible) {
    outline: 2px solid hsl(var(--ring));
    outline-offset: 2px;
  }
  [data-ai-settings] :deep([role="combobox"]) {
    margin-top: 0.25rem;
  }
  [data-ai-settings] :deep([role="checkbox"]) {
    vertical-align: middle;
    margin-right: 0.25rem;
  }
  [data-ai-settings] :deep(small),
  [data-ai-settings] :deep(p) {
    display: block;
    color: hsl(var(--muted-foreground));
    font-size: 0.875rem;
  }
  [data-ai-settings] :deep([aria-invalid="true"]) {
    border-color: hsl(var(--destructive));
    outline: 2px solid hsl(var(--destructive) / 0.4);
  }
  [data-ai-settings] :deep(p[role="alert"]) {
    color: hsl(var(--destructive-text));
  }
  [data-ai-settings] :deep(h3),
  [data-ai-settings] :deep(h4) {
    font-weight: 600;
  }
  [data-ai-settings] :deep(h4) {
    font-size: 0.875rem;
  }
  [data-ai-settings] :deep(summary) {
    cursor: pointer;
  }
  [data-ai-settings] :deep(td),
  [data-ai-settings] :deep(th) {
    text-align: left;
    padding: 0.5rem;
    border-bottom: 1px solid theme("colors.border");
    white-space: nowrap;
  }
</style>
