<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { toggled } from "~/lib/form-select";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { Badge } from "~/components/ui/badge";
  import ConnectionFields from "~/components/AI/ConnectionFields.vue";
  import ProfileFields from "~/components/AI/ProfileFields.vue";
  import EnrichLimitsCard from "~/components/Enrich/LimitsCard.vue";
  import type {
    AiAdministration,
    AiSetup,
    AiSettings,
    AiProfile,
    AiPrice,
    AiUsage,
    AiJobProgress,
    AiCatalog,
    AiImpact,
    AiEvidence,
    AiCatalogEntry,
    AIVersion,
  } from "~/lib/api/types/data-contracts";
  import type { TResponse } from "~/lib/requests";
  import type { AISettingsAPI } from "~/lib/api/classes/ai";
  import { collectionRequestError } from "~/composables/use-collection-members";

  definePageMeta({ middleware: ["auth"] });
  const { t } = useI18n();
  useHead({ title: computed(() => "HomeBox | " + t("ai.title")) });
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi(null);
  type Client = ReturnType<AISettingsAPI["forGroup"]>;
  const tabs = ["overview", "connections", "profiles", "assignments", "usage", "jobs"] as const;
  const section = ref<(typeof tabs)[number]>("overview");
  const view = ref<AiAdministration>();
  const setup = ref<AiSetup>();
  const draft = ref<AiSettings>();
  const version = computed(() => view.value?.state.version ?? 0);
  const baseline = ref("");
  const dirty = computed(() => draft.value && JSON.stringify(draft.value) !== baseline.value);
  const usage = ref<AiUsage[]>([]);
  const job = ref<AiJobProgress>();
  const includeUnverified = ref(true);
  const catalogs = ref<Record<string, AiCatalog>>({});
  const impact = ref<AiImpact>();
  const approved = ref<string[]>([]);
  const clear = ref(false);
  const confirmDisabled = ref(false);
  const busy = ref(false);
  const error = ref("");
  const notice = ref("");
  const provider = ref("");
  const consent = ref(false);
  const compare = ref<string[]>([]);
  const comparison = ref<AiEvidence[]>([]);
  const feature = ref("search");
  const field = ref("vision");
  const value = ref("");
  const reason = ref("");
  const from = ref(""),
    to = ref(""),
    principal = ref("");
  let controller: AbortController | undefined;
  let client: Client | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function formatTime(unix?: number) {
    return unix ? new Date(unix * 1000).toLocaleString() : t("ai.never");
  }
  function amount(n: number) {
    return new Intl.NumberFormat(undefined, {
      style: "currency",
      currency: "USD",
      maximumFractionDigits: 6,
    }).format(n / 1000000);
  }
  function label(key: string) {
    return t("ai.features." + key);
  }
  // A cost is the provider's own figure, an estimate from a price, or unknown.
  // Unknown is never shown as free.
  function costLabel(e: AiEvidence) {
    if (e.unknownCost && !e.costMicros) return t("ai.unknown");
    const source = e.reportedCost ? "reported" : "estimated";
    return t(`ai.cost_${e.unknownCost ? "partial_" : ""}${source}`, { amount: amount(e.costMicros) });
  }
  // The reason a test failed, in fixed words. Provider text is never shown.
  function outcome(e: AiEvidence) {
    const parts = [t("ai.status." + e.status)];
    if (e.httpStatus) parts.push(t("ai.http_status", { status: e.httpStatus }));
    if (e.detail) parts.push(t("ai.detail." + e.detail));
    return parts.join(" · ");
  }
  function listedPrice(m: AiCatalogEntry) {
    const p = m.price;
    if (!p) return "";
    const parts = (
      [
        ["rate_input", p.inputPerMillion],
        ["rate_output", p.outputPerMillion],
        ["rate_request", p.request],
      ] as const
    )
      .filter(([, rate]) => rate)
      .map(([key, rate]) => t("ai." + key, { amount: amount(rate!) }));
    if (!parts.length) parts.push(t("ai.rate_free"));
    if (p.imageInput || p.generation || p.opaque) parts.push(t("ai.rate_unmetered"));
    return parts.join(" · ");
  }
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
        mode: "disabled",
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
    if (r.error || r.fromCache)
      throw new Error(r.status === 409 ? t("ai.conflict") : collectionRequestError(r, t("ai.failed")));
    return r.data;
  }
  async function perform(fn: (c: Client) => Promise<void>) {
    const c = client;
    if (!c || busy.value) return;
    busy.value = true;
    error.value = "";
    notice.value = "";
    try {
      await fn(c);
    } catch (e) {
      if (c === client) error.value = e instanceof Error ? e.message : t("ai.failed");
    } finally {
      if (c === client) busy.value = false;
    }
  }
  async function load(c: Client) {
    const [state, options, report, costs] = await Promise.all([c.state(), c.setup(), c.job(), c.usage()]);
    if (client !== c) return;
    setup.value = cleanResponse(options);
    view.value = cleanResponse(state);
    draft.value = normalize(view.value.state.draft);
    baseline.value = JSON.stringify(draft.value);
    job.value = cleanResponse(report);
    usage.value = cleanResponse(costs) ?? [];
    provider.value =
      setup.value.destinations.find(d => d.id === "openrouter")?.id ?? setup.value.destinations[0]?.id ?? "";
    impact.value = undefined;
    consent.value = false;
    approved.value = [];
    clear.value = false;
    confirmDisabled.value = false;
    compare.value = [];
    catalogs.value = {};
    comparison.value = [];
    schedule(c);
  }
  function schedule(c: Client) {
    clearTimeout(timer);
    if (client !== c) return;
    if (!view.value?.state.pendingRevision && !Object.values(catalogs.value).some(cat => cat.running)) return;
    timer = setTimeout(async () => {
      if (client !== c) return;
      try {
        if (!busy.value && view.value?.state.pendingRevision) {
          const next = cleanResponse(await c.job());
          if (client !== c) return;
          job.value = next;
          if (next.status === "complete" && !dirty.value) {
            await load(c);
            return;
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
      error.value = "";
      notice.value = "";
      section.value = "overview";
      includeUnverified.value = true;
      catalogs.value = {};
      comparison.value = [];
      impact.value = undefined;
      reason.value = "";
      principal.value = "";
      job.value = undefined;
      usage.value = [];
      field.value = "vision";
      value.value = "";
      from.value = "";
      to.value = "";
      consent.value = false;
      compare.value = [];
      approved.value = [];
      clear.value = false;
      confirmDisabled.value = false;
      if (!gid || !user || offline) {
        error.value = t("ai.session");
        return;
      }
      controller = new AbortController();
      client = api.ai.forGroup(gid, controller.signal);
      void perform(load);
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
      consent.value = false;
    },
    { deep: true }
  );
  function update(action: (c: Client) => Promise<TResponse<AIVersion>>) {
    return perform(async c => {
      cleanResponse(await action(c));
      if (c !== client) return;
      await load(c);
      if (c === client) notice.value = t("ai.saved");
    });
  }
  function setPrice(connection: string, model: string, event: Event) {
    const c = draft.value?.connections.find(row => row.id === connection);
    if (!c) return;
    const el = event.target as HTMLInputElement;
    c.prices = { ...c.prices, [model]: { request: el.valueAsNumber } as AiPrice };
    if (!el.value) c.prices = Object.fromEntries(Object.entries(c.prices).filter(([name]) => name !== model));
  }
  function addConnection() {
    const d = destination(provider.value);
    if (!d || !draft.value) return;
    draft.value.connections.push({
      id: id(),
      name: descriptor(d.id)?.name ?? d.id,
      provider: d.id,
      endpoint: d.endpoint,
      source: d.source,
      account: "",
      local: false,
      prices: {},
      enabled: true,
      allow: [],
      deny: [],
      timeout: 25,
      attempts: 1,
      concurrency: 1,
      credentialVersion: 0,
    });
  }
  async function list(c: Client, key: string, offset = 0) {
    const revision = version.value;
    const cat = cleanResponse(await c.models(key, true, offset));
    if (client !== c || revision !== version.value) return;
    cat.models ??= [];
    if (offset) cat.models = [...(catalogs.value[key]?.models ?? []), ...cat.models];
    catalogs.value[key] = cat;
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
      const result = cleanResponse(
        await c.refresh(key, {
          draft: true,
          force: true,
        })
      );
      if (c !== client) return;
      await list(c, key);
      if (c !== client) return;
      notice.value = t(result.queued ? "ai.queued" : "ai.coalesced");
      schedule(c);
    });
  }
  function addProfile(p?: AiProfile) {
    const s = draft.value;
    if (!s || !s.connections.length) return;
    const copy = p
      ? { ...p, id: id(), name: t("ai.copy", { name: p.name }) }
      : ({
          id: id(),
          name: "",
          connection: s.connections[0]!.id,
          model: "",
          operation: "",
          daily: 0,
        } as AiProfile);
    s.profiles.push(copy);
  }
  function matchesSaved(p: AiProfile) {
    return JSON.stringify(view.value?.state.draft.profiles?.find(x => x.id === p.id)) === JSON.stringify(p);
  }
  function verification(p: AiProfile, f: string) {
    if (!matchesSaved(p)) return "unknown";
    const e = view.value?.evidence?.find(x => x.feature === f && x.profile === p.id);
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
  function availableData(f: string, k: string) {
    const a = draft.value?.assignments[f];
    if (!a) return false;
    return [a.profile, ...a.alternatives].every(id => {
      const p = draft.value?.profiles.find(p => p.id === id);
      const g = destination(draft.value?.connections.find(c => c.id === p?.connection)?.provider ?? "");
      return g?.data.includes(k) && (k !== "photos" || f !== "tags" || p?.vision);
    });
  }
  function testProfiles(ids: string[], task: string) {
    return perform(async c => {
      const input = {
        feature: task,
        profiles: ids,
        consent: consent.value,
        version: version.value,
      };
      const result =
        ids.length === 1 ? [cleanResponse(await c.probe(ids[0]!, input))] : cleanResponse(await c.compare(input));
      if (client !== c) return;
      comparison.value = result;
      consent.value = false;
      // A test is a paid request, so the totals move without a reload.
      const [latest, rows] = await Promise.all([c.state(), fetchUsage(c)]);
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
      usage.value = rows;
    });
  }
  function plan(rollback = false) {
    return perform(async c => {
      const p = cleanResponse(await c.plan({ version: version.value, rollback }));
      if (c !== client) return;
      approved.value = [];
      clear.value = false;
      confirmDisabled.value = false;
      impact.value = p;
      await nextTick();
      document.getElementById("ai-impact")?.focus();
    });
  }
  function publish() {
    const p = impact.value;
    if (!p || dirty.value) return;
    return update(c =>
      c.apply(
        {
          version: p.version,
          digest: p.digest,
          approve: approved.value,
          clear: clear.value,
        },
        p.rollback
      )
    );
  }
  function command(action: string) {
    return update(c => c.command({ key: id(), version: version.value, action }));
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
  function auditOverride(profile: string, reset = false) {
    return update(c =>
      c.override(profile, {
        version: version.value,
        field: field.value,
        value: reset ? "" : value.value,
        reason: reason.value,
      })
    );
  }
  async function fetchUsage(c: Client) {
    return (
      cleanResponse(await c.usage(from.value || undefined, to.value || undefined, principal.value || undefined)) ?? []
    );
  }
  function reloadUsage() {
    return perform(async c => {
      const rows = await fetchUsage(c);
      if (c === client) usage.value = rows;
    });
  }
  const latest = computed(() =>
    Math.max(0, ...(view.value?.evidence ?? []).filter(e => e.status === "supported").map(e => e.testedAt))
  );
  const canPublish = computed(
    () =>
      impact.value &&
      !impact.value.blocked.length &&
      (!impact.value.disabled.length || confirmDisabled.value) &&
      (!impact.value.purge.length || clear.value) &&
      impact.value.flows.every(f => !f.changed || approved.value.includes(f.digest))
  );
  const chosen = computed(() => (provider.value ? destination(provider.value) : undefined));
  const saved = (key: string) => !dirty.value && view.value?.state.draft.connections?.some(c => c.id === key) === true;
</script>
<template>
  <section data-ai-settings class="grid min-w-0 gap-4">
    <AppPageHeader
      :level="2"
      :title="t('ai.title')"
      :back="{ to: '/collection/tools', label: t('collection.tabs.tools') }"
      class="mb-0"
    >
      <template #description>{{ t("ai.summary") }}</template>
      <template #actions>
        <Button variant="outline" :disabled="busy || !tenant" @click="perform(load)">{{ t("ai.reload") }}</Button>
      </template>
    </AppPageHeader>
    <Card class="grid gap-4 p-4 md:p-6">
      <template v-if="view && setup">
        <div class="grid grid-cols-2 gap-3 rounded-md bg-muted/60 p-3 lg:grid-cols-4">
          <div>
            <small>{{ t("ai.active") }}</small><b>{{ view.state.activeRevision || t("ai.legacy") }}</b>
          </div>
          <div>
            <small>{{ t("ai.draft") }}</small><b
              >{{ version }} {{ dirty ? t("ai.unsaved") : view.state.pendingRevision ? t("ai.pending") : "" }}</b
            >
          </div>
          <div>
            <small>{{ t("ai.last_test") }}</small><b>{{ formatTime(latest) }}</b>
          </div>
          <div data-ai-month>
            <small>{{ t("ai.month") }}</small><b>{{ amount(view.costMicros) }}</b>
            <small v-if="view.estimatedMicros">{{
              t("ai.month_estimated", { amount: amount(view.estimatedMicros) })
            }}</small>
            <small v-if="view.unknownCostRequests">{{
              t("ai.month_unknown", { count: view.unknownCostRequests }, view.unknownCostRequests)
            }}</small>
          </div>
        </div>
        <p v-if="draft?.monthlyMicros || draft?.warningMicros || view.spendMicros !== view.costMicros">
          <small>{{ t("ai.month_limit", { amount: amount(view.spendMicros) }) }}</small>
        </p>
        <p v-if="blockedFeatures.length" role="status">
          {{ t("ai.needs_review", { features: blockedFeatures.join(", ") }) }}
        </p>
        <p v-if="view.warning" role="alert">{{ t("ai.warning") }}</p>
        <div class="flex flex-wrap gap-2">
          <Button :disabled="busy || !dirty" @click="update(c => c.save({ version, draft: draft! }))">{{
            t("ai.save")
          }}</Button>
          <Button
            variant="outline"
            :disabled="busy || !!dirty || !version || !!view.state.pendingRevision"
            @click="plan()"
            >{{ t("ai.plan") }}</Button
          >
          <Button
            v-if="view.state.previousRevision && view.state.previousUntil > Date.now() / 1000"
            variant="outline"
            :disabled="busy || !!dirty || !!view.state.pendingRevision"
            @click="plan(true)"
            >{{ t("ai.rollback") }}</Button
          >
        </div>
      </template>
      <p v-if="error" class="text-destructive" role="alert">{{ error }}</p>
      <p v-else-if="busy || notice" role="status">
        {{ busy ? t("ai.working") : notice }}
      </p>
    </Card>
    <EnrichLimitsCard />
    <Card v-if="impact" id="ai-impact" tabindex="-1" class="grid gap-3 p-5">
      <h3>{{ t(impact.rollback ? "ai.rollback" : "ai.plan") }}</h3>
      <p v-if="impact.blocked.length" role="alert">{{ t("ai.blocked") }} {{ impact.blocked.join(", ") }}</p>
      <p v-if="impact.disabled.length">{{ t("ai.will_disable") }} {{ impact.disabled.map(label).join(", ") }}</p>
      <label v-if="impact.disabled.length"><Checkbox v-model="confirmDisabled" /> {{ t("ai.confirm_disabled") }}</label>
      <p v-if="impact.rebuild.length">{{ t("ai.rebuild") }} {{ impact.rebuild.map(label).join(", ") }}</p>
      <p>{{ t("ai.sensitive") }}</p>
      <label v-for="f in impact.flows" :key="f.digest" class="flex items-start gap-3 border-t pt-3">
        <Checkbox
          v-if="f.changed"
          class="mt-0.5"
          :model-value="approved.includes(f.digest)"
          @update:model-value="approved = toggled(approved, f.digest, $event === true)"
        />
        <span
          >{{ f.changed ? t("ai.approve") : t("ai.unchanged") }} · {{ label(f.feature) }} · {{ f.model
          }}<small>{{ f.endpoint }}</small
          ><small>{{ f.data.map(k => t("ai.fields." + k)).join(", ") }}</small></span
        >
      </label>
      <label v-if="impact.purge.length"
        ><Checkbox v-model="clear" /> {{ t("ai.purge") }} {{ impact.purge.map(label).join(", ") }}</label
      >
      <div class="flex flex-wrap gap-2">
        <Button :disabled="busy || !canPublish" @click="publish">{{ t("ai.apply") }}</Button><Button
          variant="outline"
          @click="impact = undefined"
          >{{ t("ai.cancel") }}</Button
        >
      </div>
    </Card>
    <template v-if="view && setup && draft">
      <nav :aria-label="t('ai.title')" class="flex flex-wrap gap-1">
        <Button
          v-for="tab in tabs"
          :key="tab"
          size="sm"
          :variant="section === tab ? 'default' : 'outline'"
          :aria-pressed="section === tab"
          @click="section = tab"
          >{{ t("ai." + tab) }}</Button
        >
      </nav>
      <fieldset :disabled="busy" class="grid min-w-0 gap-4">
        <Card v-if="section === 'overview'" class="grid gap-4 p-5">
          <h3>{{ t("ai.current") }}</h3>
          <div
            v-for="r in setup.requirements"
            :key="r.feature"
            class="flex flex-wrap items-start justify-between gap-2 border-t pt-3"
          >
            <div>
              {{ label(r.feature)
              }}<small v-if="setup.unavailable.includes(r.feature)">{{
                t("ai.driver", { driver: view.legacy.driver })
              }}</small>
              <template v-if="!view.state.activeRevision">
                <p v-for="route in view.legacy.routes.filter(x => x.feature === r.feature)" :key="route.model">
                  {{ route.model }} · {{ route.origin || route.provider }}
                  <small
                    >{{ route.source }} · {{ route.credential }} ·
                    {{ t(route.vision ? "ai.images" : "ai.text") }}
                    {{ route.available ? "" : t("ai.unavailable") }}</small
                  >
                </p>
              </template>
              <template v-else
                ><p
                  v-for="p in view.state.active.profiles?.filter(
                    x => x.id === view?.state.active.assignments?.[r.feature]?.profile
                  )"
                  :key="p.id"
                >
                  {{ p.name }} · {{ p.model
                  }}<small>{{ view.state.active.connections.find(c => c.id === p.connection)?.endpoint }}</small>
                </p></template
              >
            </div>
            <Badge variant="secondary">{{
              view.state.activeRevision
                ? t("ai." + (view.state.active.assignments?.[r.feature]?.mode || "disabled"))
                : t(view.legacy.routes.some(x => x.feature === r.feature && x.available) ? "ai.legacy" : "ai.disabled")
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
            :disabled="!!view.blocked.length || !!dirty"
            @click="
              draft = normalize(view.migration);
              section = 'profiles';
            "
            >{{ t("ai.import") }}</Button
          >
          <details>
            <summary>{{ t("ai.history") }}</summary>
            <p v-for="(a, index) in view.history" :key="index">
              {{ formatTime(a.at) }} · {{ a.actor }} · {{ a.action }} #{{ a.revision }} · {{ a.changes }} ·
              {{ a.result }}
            </p>
          </details>
        </Card>
        <template v-else-if="section === 'connections'">
          <Card class="grid gap-3 p-5">
            <h3>{{ t("ai.connections") }}</h3>
            <p>{{ t("ai.connection_help") }}</p>
            <div class="flex flex-wrap items-end gap-3">
              <label class="min-w-0 flex-1"
                >{{ t("ai.destination")
                }}<FormSelect
                  v-model="provider"
                  :options="
                    setup.destinations.map(d => ({
                      value: d.id,
                      label: d.id === 'openai' ? t('ai.compatible') : (descriptor(d.id)?.name ?? d.id),
                    }))
                  "
              /></label>
              <Button :disabled="!chosen || !descriptor(provider)?.ready" @click="addConnection">{{
                t("ai.add_connection")
              }}</Button>
            </div>
            <details>
              <summary>{{ t("ai.catalog") }}</summary>
              <p v-for="d in [...setup.manifest.providers, ...setup.manifest.protocols]" :key="d.id + String(d.custom)">
                {{ d.name }} · {{ d.custom ? t("ai.protocol") : d.protocol }} ·
                {{ d.ready ? d.operations.join(", ") : d.reason }}
              </p>
            </details>
          </Card>
          <Card v-for="(c, i) in draft.connections" :key="c.id" class="grid gap-4 p-5">
            <h3>
              {{ c.name }} <Badge variant="secondary">{{ c.provider }}</Badge>
            </h3>
            <ConnectionFields
              v-if="destination(c.provider) && descriptor(c.provider)"
              v-model="draft.connections[i]!"
              :destination="destination(c.provider)!"
              :descriptor="descriptor(c.provider)!"
              :saved="saved(c.id)"
              :local-allowed="setup.local"
              :locked="!!view.state.draft.connections?.some(x => x.id === c.id)"
              @credential="secret => update(api => api.secret(c.id, { version, secret }))"
            />
            <p v-else>{{ t("ai.unavailable") }}</p>
            <small
              >{{ t("ai.used_by") }}
              {{
                draft.profiles
                  .filter(p => p.connection === c.id)
                  .map(p => p.name)
                  .join(", ") || "—"
              }}</small
            >
            <div class="flex flex-wrap items-center gap-2">
              <Button
                size="sm"
                variant="outline"
                :disabled="!saved(c.id) || !descriptor(c.provider)?.operations.includes('models')"
                @click="discover(c.id)"
                >{{ t("ai.discover") }}</Button
              >
              <Button size="sm" variant="outline" :disabled="!saved(c.id)" @click="perform(api => list(api, c.id))">{{
                t("ai.cached")
              }}</Button>
              <Button
                size="sm"
                variant="outline"
                :disabled="draft.profiles.some(p => p.connection === c.id)"
                @click="draft.connections.splice(i, 1)"
                >{{ t("ai.remove") }}</Button
              >
              <small v-if="c.credentialVersion">{{ t("ai.disable_warning") }}</small>
              <Button
                size="sm"
                variant="destructive"
                :disabled="!saved(c.id) || view.state.disabled?.includes(c.id)"
                @click="update(api => api.disable(c.id, { version }))"
                >{{ t("ai.disable") }}</Button
              >
            </div>
            <template v-if="catalogs[c.id]">
              <p>
                {{ catalogs[c.id]?.status || t("ai.never") }} ·
                {{ catalogs[c.id]?.running ? t("ai.working") : catalogs[c.id]?.stale ? t("ai.stale") : t("ai.fresh") }}
                · {{ formatTime(catalogs[c.id]?.lastSuccess) }} · {{ catalogs[c.id]?.total }} {{ t("ai.models") }}
              </p>
              <small v-if="catalogs[c.id]?.retryAt"
                >{{ t("ai.retry_at") }} {{ formatTime(catalogs[c.id]?.retryAt) }}</small
              >
              <div class="max-h-52 overflow-auto">
                <p v-for="m in catalogs[c.id]?.models" :key="m.id">
                  {{ m.id }} {{ m.available ? "" : t("ai.unlisted") }}
                  <small v-if="m.available && m.price">{{ listedPrice(m) }}</small>
                </p>
              </div>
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
          <Card class="grid min-w-0 gap-3 p-5">
            <h3>{{ t("ai.probes") }}</h3>
            <p>{{ t("ai.probe_help") }}</p>
            <label
              >{{ t("ai.task")
              }}<FormSelect
                v-model="feature"
                :options="setup.requirements.map(r => ({ value: r.feature, label: label(r.feature) }))"
                @change="
                  compare = [];
                  consent = false;
                "
            /></label>
            <label v-for="p in options(feature)" :key="p.id"
              ><Checkbox
                :model-value="compare.includes(p.id)"
                @update:model-value="
                  compare = toggled(compare, p.id, $event === true);
                  consent = false;
                "
              />
              {{ p.name }} · {{ p.model }} · {{ draft.connections.find(c => c.id === p.connection)?.endpoint }}</label
            >
            <label><Checkbox v-model="consent" /> {{ t("ai.consent") }}</label>
            <div class="flex flex-wrap gap-2">
              <Button :disabled="!consent || !compare.length || !!dirty" @click="testProfiles(compare, feature)">{{
                t(compare.length > 1 ? "ai.compare" : "ai.probe")
              }}</Button>
              <Button variant="outline" :disabled="!draft.connections.length" @click="addProfile()">{{
                t("ai.new_profile")
              }}</Button>
            </div>
            <p v-if="!draft.connections.length">{{ t("ai.first") }}</p>
            <p v-for="e in comparison" :key="e.profile" data-ai-result>
              {{ draft.profiles.find(p => p.id === e.profile)?.name }} · {{ outcome(e) }} ·
              <template v-if="e.signals?.length">{{ e.signals.join(", ") }} · </template>
              <template v-if="e.dimensions">{{ e.dimensions }}D · </template>{{ e.latencyMs }} ms · {{ e.attempts }}
              {{ t("ai.attempts") }}
              <template v-if="e.attempts">
                · {{ e.inputTokens }} / {{ e.outputTokens }} {{ t("ai.tokens") }} · {{ costLabel(e) }}
              </template>
              <template v-if="e.servedModel"> · {{ t("ai.served", { model: e.servedModel }) }}</template>
            </p>
          </Card>
          <Card v-for="(p, i) in draft.profiles" :key="p.id" class="grid min-w-0 gap-4 p-5">
            <h3>{{ p.name || t("ai.new_profile") }}</h3>
            <ProfileFields
              v-model="draft.profiles[i]!"
              :connections="draft.connections"
              :providers="[...setup.manifest.providers, ...setup.manifest.protocols]"
              :destinations="setup.destinations"
              :catalog="catalogs[p.connection]"
              :min-score="view.legacy.minScore"
              @open="openModels(p.connection)"
            />
            <small
              >{{ t("ai.used_by") }}
              {{
                setup.requirements
                  .filter(r =>
                    [
                      draft?.assignments[r.feature]?.profile,
                      ...(draft?.assignments[r.feature]?.alternatives ?? []),
                    ].includes(p.id)
                  )
                  .map(r => label(r.feature))
                  .join(", ") || "—"
              }}</small
            >
            <template v-if="matchesSaved(p)">
              <p v-for="e in view.evidence?.filter(e => e.profile === p.id)" :key="e.feature">
                {{ label(e.feature) }} · {{ outcome(e) }} · {{ e.signals?.join(", ") }} · {{ formatTime(e.testedAt) }}
                <small v-if="e.testedAt"
                  >{{ t("ai.test_details", { revision: e.revision, latency: e.latencyMs }) }}
                  {{ e.dimensions ? e.dimensions + "D" : "" }}
                  <template v-if="e.attempts"> · {{ costLabel(e) }}</template>
                  <template v-if="e.servedModel"> · {{ t("ai.served", { model: e.servedModel }) }}</template></small
                >
              </p>
            </template>
            <details v-if="matchesSaved(p)">
              <summary>{{ t("ai.facts") }}</summary>
              <p v-for="(fact, k) in view.facts?.[p.id]" :key="k">
                {{ k }} · {{ fact.value }} · {{ fact.source }} · {{ formatTime(fact.at) }} {{ fact.reason }}
                {{ fact.upstream }}
              </p>
              <div class="grid gap-2 py-2 sm:grid-cols-2">
                <label
                  >{{ t("ai.fact")
                  }}<FormSelect
                    v-model="field"
                    :options="
                      [
                        'vision',
                        'binary',
                        'tools',
                        'reasoning',
                        'structuredOutput',
                        'deprecated',
                        'contextLength',
                        'inputLimit',
                        'outputLimit',
                        'inputPerMillionMicros',
                        'outputPerMillionMicros',
                        'requestMicros',
                        'effectiveDate',
                      ].map(f => ({ value: f, label: f }))
                    "
                /></label>
                <label>{{ t("ai.value") }}<input v-model="value" /></label>
                <label class="sm:col-span-2">{{ t("ai.reason") }}<input v-model="reason" /></label>
                <Button variant="outline" :disabled="!!dirty || !reason || !value" @click="auditOverride(p.id)">{{
                  t("ai.override")
                }}</Button>
                <Button variant="outline" :disabled="!!dirty || !reason" @click="auditOverride(p.id, true)">{{
                  t("ai.reset")
                }}</Button>
              </div>
            </details>
            <div class="flex flex-wrap gap-2">
              <Button variant="outline" @click="addProfile(p)">{{ t("ai.duplicate") }}</Button>
              <Button
                variant="outline"
                :disabled="
                  Object.values(draft.assignments).some(a => a.profile === p.id || a.alternatives.includes(p.id))
                "
                @click="draft.profiles.splice(i, 1)"
                >{{ t("ai.remove") }}</Button
              >
            </div>
          </Card>
        </template>
        <template v-else-if="section === 'assignments'">
          <p>{{ t("ai.sensitive") }}</p>
          <label><Checkbox v-model="includeUnverified" /> {{ t("ai.include_unverified") }}</label>
          <Card v-for="r in setup.requirements" :key="r.feature" class="grid gap-3 p-5">
            <h3>{{ label(r.feature) }}</h3>
            <p v-for="p in disappeared(r.feature)" :key="p.id" role="status">
              {{ t("ai.model_disappeared", { model: p.model }) }}
            </p>
            <small>{{ r.operations.join(" / ") }} · {{ r.required.join(", ") }}</small>
            <p v-if="setup.unavailable.includes(r.feature)">
              {{ t("ai.driver", { driver: view.legacy.driver }) }}
            </p>
            <label
              >{{ t("ai.mode")
              }}<FormSelect
                :model-value="draft.assignments[r.feature]!.mode"
                :options="[
                  { value: 'disabled', label: t('ai.disabled') },
                  { value: 'assigned', label: t('ai.assigned'), disabled: setup.unavailable.includes(r.feature) },
                ]"
                @update:model-value="changeMode(r.feature, $event)"
            /></label>
            <template v-if="draft.assignments[r.feature]!.mode === 'assigned'">
              <label
                >{{ t("ai.profile")
                }}<FormSelect
                  v-model="draft.assignments[r.feature]!.profile"
                  :options="[
                    { value: '', label: t('ai.choose'), disabled: true },
                    ...choices(r.feature).map(p => ({
                      value: p.id,
                      label: `${p.name} · ${p.model} · ${verification(p, r.feature)}`,
                    })),
                  ]"
                  @change="
                    draft.assignments[r.feature]!.data = [];
                    draft.assignments[r.feature]!.alternatives = [];
                  "
              /></label>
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
              <p>{{ t("ai.data") }}</p>
              <div class="grid gap-2 sm:grid-cols-2">
                <label v-for="k in r.data" :key="k"
                  ><Checkbox
                    :model-value="draft.assignments[r.feature]!.data.includes(k)"
                    :disabled="!availableData(r.feature, k) && !draft.assignments[r.feature]!.data.includes(k)"
                    @update:model-value="
                      draft.assignments[r.feature]!.data = toggled(
                        draft.assignments[r.feature]!.data,
                        k,
                        $event === true
                      )
                    "
                  />
                  {{ t("ai.fields." + k) }}</label
                >
              </div>
            </template>
          </Card>
        </template>
        <template v-else-if="section === 'usage'">
          <Card class="grid gap-3 p-5">
            <h3>{{ t("ai.budget") }}</h3>
            <p>{{ t("ai.micro") }}</p>
            <p>{{ t("ai.price_help") }}</p>
            <template v-for="c in draft.connections" :key="c.id">
              <label v-if="descriptor(c.provider)?.operations.includes('models')">
                {{ c.name }} · {{ t("ai.catalog_price") }}
                <input
                  type="number"
                  min="0"
                  max="1000000000"
                  :value="c.prices?.['']?.request"
                  @change="setPrice(c.id, '', $event)"
                />
              </label>
              <label
                v-for="model in new Set(draft.profiles.filter(p => p.connection === c.id && p.model).map(p => p.model))"
                :key="model"
              >
                {{ c.name }} · {{ model }} · {{ t("ai.price") }}
                <input
                  type="number"
                  min="0"
                  max="1000000000"
                  :value="c.prices?.[model]?.request"
                  @change="setPrice(c.id, model, $event)"
                />
              </label>
            </template>
            <label>{{ t("ai.warn") }}<input v-model.number="draft.warningMicros" type="number" min="0" /></label>
            <label>{{ t("ai.cap") }}<input v-model.number="draft.monthlyMicros" type="number" min="0" /></label>
            <small>{{ t("ai.month_limit", { amount: amount(view.spendMicros) }) }}</small>
          </Card>
          <Card class="grid min-w-0 gap-3 p-5">
            <h3>{{ t("ai.usage") }}</h3>
            <div class="flex flex-wrap items-end gap-3">
              <label>{{ t("ai.from") }}<input v-model="from" type="date" /></label>
              <label>{{ t("ai.to") }}<input v-model="to" type="date" /></label>
              <label>{{ t("ai.principal") }}<input v-model="principal" /></label>
              <Button variant="outline" @click="reloadUsage">{{ t("ai.filter") }}</Button>
            </div>
            <div v-if="usage.length" class="overflow-auto">
              <table class="w-full text-sm">
                <thead>
                  <tr>
                    <th
                      v-for="k in [
                        'day',
                        'task',
                        'profile',
                        'reserved',
                        'attempts',
                        'retries',
                        'errors',
                        'latency',
                        'tokens',
                        'cost',
                        'estimated',
                        'unknown_requests',
                      ]"
                      :key="k"
                    >
                      {{ t("ai." + k) }}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(u, i) in usage" :key="i">
                    <td>{{ u.day }}</td>
                    <td>{{ u.feature }}</td>
                    <td>
                      {{ draft.profiles.find(p => p.id === u.profile)?.name || u.profile }}
                    </td>
                    <td>{{ u.reserved }}</td>
                    <td>{{ u.attempts }}</td>
                    <td>{{ u.retries }}</td>
                    <td>{{ u.errors }}</td>
                    <td>{{ u.latencyMs }}</td>
                    <td>{{ u.inputTokens }} / {{ u.outputTokens }}</td>
                    <td>{{ amount(u.costMicros) }}</td>
                    <td>{{ amount(u.estimatedMicros) }}</td>
                    <td>{{ u.unknownCost + u.unsettled }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-else>{{ t("ai.no_usage") }}</p>
          </Card>
        </template>
        <Card v-else class="grid gap-3 p-5">
          <h3>{{ t("ai.jobs") }}</h3>
          <p>{{ t("ai.job_help") }}</p>
          <template v-if="job?.revision">
            <p role="status">
              {{ t("ai.progress", { ...job }) }} · {{ job.failure }}
              {{ job.retryAt ? formatTime(job.retryAt) : "" }}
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
              :disabled="!!dirty || (!view.state.pendingRevision && !view.canRebuild)"
              @click="command(action)"
              >{{ t("ai." + action) }}</Button
            >
          </div>
        </Card>
      </fieldset>
    </template>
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
    border: 1px solid hsl(var(--input));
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
  [data-ai-settings] p {
    display: block;
    color: hsl(var(--muted-foreground));
    font-size: 0.875rem;
  }
  [data-ai-settings] p[role="alert"] {
    color: hsl(var(--destructive));
  }
  [data-ai-settings] h3 {
    font-weight: 600;
  }
  [data-ai-settings] summary {
    cursor: pointer;
  }
  [data-ai-settings] td,
  [data-ai-settings] th {
    text-align: left;
    padding: 0.5rem;
    border-bottom: 1px solid hsl(var(--border));
    white-space: nowrap;
  }
</style>
