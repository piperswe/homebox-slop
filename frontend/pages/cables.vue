<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import BaseContainer from "~/components/Base/Container.vue";
  import AppFeatureOff from "~/components/App/FeatureOff.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";
  import type {
    CableCounts,
    CablePage,
    CableQuery,
    CablesCatalog,
    CablesRequirement,
    EntitySummary,
  } from "~/lib/api/types/data-contracts";
  import { downloadCableCSV } from "~/lib/cable-transfer";
  import {
    copyQuery,
    emptyQuery,
    filterCount,
    forInventory,
    parseCableQuery,
    requirement,
    type CableQueryWarning,
  } from "~/lib/cable-search";
  import { TabsContent, TabsRoot } from "reka-ui";
  import DetailTabList from "~/components/Detail/TabList.vue";
  import FormLengthField from "~/components/Form/LengthField.vue";
  import type { DetailTab } from "~/composables/use-detail-tabs";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import MdiFilterVariant from "~icons/mdi/filter-variant";
  import MdiMagnify from "~icons/mdi/magnify";
  import { useFlatLocations } from "~/composables/use-location-helpers";
  import { useLocationStore } from "~~/stores/locations";
  import LocationSelector from "~/components/Location/Selector.vue";
  import CableSelection from "~/components/Item/CableSelection.vue";
  import CableConnectorPicker from "~/components/Item/CableConnectorPicker.vue";
  import CableKeyChoice from "~/components/Item/CableKeyChoice.vue";
  import CableScan from "~/components/Item/CableScan.vue";
  import { knownKeys } from "~/lib/cable-tests";
  import { toggled } from "~/lib/form-select";
  import CableObservations from "~/components/Item/CableObservations.vue";
  import CableFinder from "~/components/Item/CableFinder.vue";
  import { onBeforeCollectionSwitch } from "~/composables/use-collections";
  const { t } = useI18n();
  usePageTitle(() => t("cables.settings.title"));
  const { optionLabel, propertyLabel, connectorLabel, length, remaining } = useCableDisplay();
  definePageMeta({ middleware: ["auth"] });
  const { session } = useGarageContext();
  // Track the same collection used by the API headers, including same-tab switches.
  const preferences = useViewPreferences();
  const tenant = computed(() => preferences.value.collectionId);
  let api = useUserApi();
  const route = useRoute();
  const router = useRouter();
  const catalog = ref<CablesCatalog>();
  const counts = ref<CableCounts>();
  const page = ref<CablePage>();
  const selected = ref<string[]>([]);
  watch(page, () => {
    selected.value = [];
  });
  /** The filters in the form, which count from the next search on. */
  const query = ref(emptyQuery());
  /** The search the list is for. */
  const applied = ref(emptyQuery());
  /** The last search that was sent, which the list is for once it is answered. */
  let asked = emptyQuery();
  const filters = computed(() => filterCount(applied.value));

  const tabs = computed<DetailTab[]>(() => [
    { id: "cables", label: "cables.ui.tab_cables" },
    { id: "finder", label: "cables.ui.finder" },
  ]);
  const { selectedTab, selectTab } = useDetailTabs(tabs, "cables");
  // A link for a port, from before the finder had a tab.
  if (route.query.tab === undefined && (route.query.sourcePort || route.query.destinationPort)) {
    void router.replace({ query: { ...route.query, tab: "finder" } });
  }
  // An address written while a tab opens would undo that.
  let opening: Promise<unknown> | undefined;
  function openTab(tab: string | number) {
    // The port of a link is for the finder, and would open it again.
    const done = tab === "cables" && withoutPorts() ? router.push({ query: withoutPorts() }) : selectTab(tab);
    // One click can ask twice, and the second time there is nothing left to do.
    opening = Promise.all([opening, done]);
  }
  /** The address without the ports of a link, if it has any. */
  function withoutPorts() {
    const { tab, sourcePort, sourceDevice, destinationPort, destinationDevice, ...rest } = route.query;
    return sourcePort || destinationPort ? rest : undefined;
  }
  const scanning = ref(false);
  const scanPanel = useId();
  const filtersOpen = ref(false);
  const filterPanel = useId();
  const resultsHeading = useTemplateRef<HTMLElement>("resultsHeading");
  const locations = useFlatLocations();
  const locationStore = useLocationStore();
  /** The location of a search made elsewhere or earlier, which may since be archived or deleted. */
  const locationName = computed(() => {
    const id = query.value.locationId;
    return (
      locations.value.find(l => l.id === id)?.treeString ??
      locationStore.locationsWithArchived.find(l => l.id === id)?.name ??
      (locationStore.tree ? t("cables.ui.unavailable_location") : "…")
    );
  });
  const location = ref<EntitySummary | null>(null);
  const phrase = ref("");
  const warnings = ref<CableQueryWarning[]>([]);
  const warningText = computed(() =>
    warnings.value
      .map(warning => {
        if (warning.kind === "unrecognized") return warning.text;
        if (warning.kind === "choose_two") return t("cables.ui.choose_two");
        return t("cables.ui." + warning.kind, { name: warning.name });
      })
      .join(", ")
  );
  const message = ref("");
  const busy = ref(false);
  const ends = ["from", "to"] as const;
  const fields = ["width", "height", "refreshMhz", "depthBits"] as const;
  let generation = 0;
  /** The filters in the address that were dealt with, by reading them or by writing them. */
  let known: unknown;
  let controller: AbortController | undefined;
  const definition = (r: CablesRequirement) => catalog.value?.properties.find(p => p.key === r.property);
  function operators(r: CablesRequirement) {
    const kind = definition(r)?.kind;
    return [
      ...(kind === "number"
        ? ["gte", "lte", "eq", "gt", "lt", "ne"]
        : kind === "range" || kind === "set"
          ? ["contains"]
          : ["eq", "ne"]),
      "unknown",
      "unsupported",
    ];
  }
  function setProperty(i: number, key: string) {
    const p = catalog.value?.properties.find(p => p.key === key);
    if (!p) return;
    const r = requirement(key, p.unit ?? "");
    r.comparator = operators(r)[0]!;
    if (p.kind === "mode") r.mode = { width: 3840, height: 2160, refreshMhz: 60000, chroma: "", hdr: "" };
    query.value.requirements[i] = r;
  }
  function changeOperator(r: CablesRequirement) {
    if (["unknown", "unsupported"].includes(r.comparator)) {
      r.mode = null;
      r.keyValue = null;
      r.numberValue = null;
      r.boolValue = null;
      r.members = [];
    } else if (definition(r)?.kind === "mode" && !r.mode)
      r.mode = { width: 3840, height: 2160, refreshMhz: 60000, chroma: "", hdr: "" };
  }
  function parse() {
    if (!catalog.value) return;
    const result = parseCableQuery(phrase.value, catalog.value.connectors, locations.value);
    query.value = result.query;
    warnings.value = result.warnings;
    location.value = null;
  }
  function changeInventory() {
    query.value = forInventory(query.value, query.value.stock);
    refine();
  }
  const nameField = useId();
  const phraseHint = useId();
  const directionHint = useId();
  const unknownHint = useId();
  function reset() {
    query.value = emptyQuery();
    location.value = null;
    phrase.value = "";
    warnings.value = [];
    message.value = "";
  }
  function numberInput(event: Event) {
    const input = event.target as HTMLInputElement;
    return input.value === "" ? null : input.valueAsNumber;
  }
  function listInput(event: Event) {
    return (event.target as HTMLInputElement).value
      .split(",")
      .map(s => s.trim())
      .filter(Boolean);
  }
  /** Searches with the filters in the form, and then shows the list. */
  async function apply() {
    const asked = filtersOpen.value;
    if ((await search()) && asked) {
      filtersOpen.value = false;
      await nextTick();
      resultsHeading.value?.focus();
    }
  }

  /** Changes only what is beside the list. Filters that were not applied yet stay in the form. */
  function refine() {
    const { text, sort, stock } = query.value;
    const base = stock === asked.stock ? asked : forInventory(asked, stock);
    void search(0, { ...base, text, sort, offset: 0 });
  }

  /** `body` is a search to repeat. The form stays as it is, with what was not applied yet. */
  async function search(offset = 0, body?: CableQuery) {
    controller?.abort();
    const request = new AbortController();
    controller = request;
    busy.value = true;
    message.value = "";
    body ??= { ...query.value, offset, locationId: location.value?.id ?? query.value.locationId };
    asked = body = copyQuery(body);
    let response;
    try {
      response = await api.items.searchCables(body, request.signal);
    } catch (error) {
      if (request.signal.aborted) return;
      asked = applied.value;
      throw error;
    } finally {
      if (controller === request) {
        controller = undefined;
        busy.value = false;
      }
    }
    if (request.signal.aborted) return;
    if (response.error) {
      message.value = t("cables.ui.search_error");
      page.value = undefined;
      asked = applied.value;
      return;
    }
    page.value = response.data;
    asked = applied.value = response.data.applied;
    const shared = JSON.stringify({ ...applied.value, rankText: "" });
    await opening;
    if (request.signal.aborted) return;
    const { query: address, hash } = router.currentRoute.value;
    known = shared;
    await router.replace({ query: { ...address, filters: shared }, hash });
    return true;
  }
  /** Asks again for the list, which can still be on its way for other filters than the ones on screen. */
  const refresh = () => void search(0, asked);
  /** Searches with the filters in the address, or with none. */
  async function searchAddress() {
    const filter = (known = route.query.filters);
    let body;
    if (typeof filter === "string") {
      try {
        const parsed = JSON.parse(filter);
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error();
        const empty = emptyQuery();
        const from = { ...empty.from, ...parsed.from };
        const to = { ...empty.to, ...parsed.to };
        body = copyQuery({ ...empty, ...parsed, from, to, rankText: "" });
      } catch {
        message.value = t("cables.ui.invalid_filters");
        return;
      }
    }
    reset();
    // The form has the filters at once, because a search from beside the list starts from it.
    if (body) query.value = copyQuery(body);
    await search(0, body);
  }
  // Back and Forward bring other filters than the ones on screen.
  watch(
    () => route.query.filters,
    filter => {
      if (!catalog.value || filter === known) return;
      location.value = null;
      void searchAddress();
    }
  );
  // Filters, places and ports belong to one collection. The page is loaded anew with this address after a switch.
  onBeforeCollectionSwitch(async () => {
    controller?.abort();
    known = undefined;
    const { filters: _, ...rest } = withoutPorts() ?? route.query;
    await router.replace({ query: rest });
    return true;
  });
  const nuxt = useNuxtApp();
  const blocked = ref<"off" | "denied" | "failed" | null>(null);

  /** The server refuses with a 403 both when the library is off and when it is on but not for this user. */
  async function whyRefused(group: string) {
    const response = await api.group.get(group, true).catch(() => null);
    if (!response || response.error || response.fromCache || response.data?.id !== group) return "failed";
    if (typeof response.data.cablesEnabled !== "boolean") return "failed";
    return response.data.cablesEnabled ? "denied" : "off";
  }

  let loadedOnce = false;
  async function load() {
    const group = tenant.value;
    const ticket = ++generation;
    controller?.abort();
    controller = undefined;
    busy.value = false;
    reset();
    asked = applied.value = emptyQuery();
    page.value = undefined;
    counts.value = undefined;
    catalog.value = undefined;
    blocked.value = null;
    if (!group || !session.value) return;
    api = await nuxt.runWithContext(() => useUserApi(group));
    const responses = await Promise.all([api.items.cableCatalog(), api.items.cableCounts()]).catch(() => null);
    if (ticket !== generation) return;
    const [defs, stats] = responses ?? [];
    if (!defs || defs.error) {
      const reason = defs?.status === 403 ? await whyRefused(group) : "failed";
      if (ticket === generation) blocked.value = reason;
      return;
    }
    catalog.value = defs.data;
    if (stats && !stats.error) counts.value = stats.data;
    // Filters belong to the collection that was open when the address was made.
    if (loadedOnce) await search();
    else {
      loadedOnce = true;
      await searchAddress();
    }
  }
  watch([tenant, session], () => void load(), { immediate: true });
  // An answer must not bring the reader of another page back.
  onBeforeRouteLeave(() => controller?.abort());
  onUnmounted(() => {
    generation++;
    controller?.abort();
  });
  const cableDestination = useCableDestination();
</script>
<template>
  <BaseContainer data-library class="space-y-4 sm:space-y-5">
    <AppPageHeader :title="$t('cables.settings.title')" class="mb-0">
      <template v-if="counts" #description>
        {{ $t("cables.ui.profiles", { count: counts.profiles }) }} ·
        {{ $t("cables.ui.candidates", { count: counts.candidates }) }} ·
        {{ $t("cables.ui.untested", { count: counts.untested }) }} ·
        {{ $t("cables.ui.installed_count", { count: counts.installed }) }} ·
        {{ $t("cables.ui.failure_count", { count: counts.recentFailures }) }}
      </template>
      <template v-if="catalog" #actions>
        <Button variant="outline" :aria-expanded="scanning" :aria-controls="scanPanel" @click="scanning = !scanning">
          <MdiBarcodeScan aria-hidden="true" />
          {{ $t("cables.ui.scan_or_enter") }}
        </Button>
      </template>
    </AppPageHeader>
    <AppFeatureOff v-if="tenant && blocked === 'off'" :feature="$t('cables.settings.title')" :collection="tenant" />
    <p v-else-if="blocked === 'denied'" class="rounded-lg border bg-card p-4">{{ $t("cables.ui.no_access") }}</p>
    <div v-else-if="blocked === 'failed'" role="alert" class="flex flex-wrap items-center gap-3">
      <p>{{ $t("cables.ui.load_failed") }}</p>
      <Button variant="outline" @click="load()">{{ $t("garage.retry") }}</Button>
    </div>
    <template v-if="catalog">
      <section
        v-show="scanning"
        :id="scanPanel"
        :aria-label="$t('cables.ui.intake')"
        class="rounded-lg bg-card p-4 text-card-foreground shadow sm:p-5"
      >
        <CableScan :active="scanning" />
      </section>
      <TabsRoot
        :model-value="selectedTab"
        :unmount-on-hide="false"
        activation-mode="manual"
        class="space-y-4"
        @update:model-value="openTab"
      >
        <DetailTabList :tabs="tabs" :selected="selectedTab" :label="$t('cables.settings.title')" @select="openTab" />
        <TabsContent value="cables" class="space-y-4">
          <section
            class="space-y-4 rounded-lg bg-card p-4 text-card-foreground shadow"
            :aria-label="$t('cables.ui.search_filters')"
          >
            <form class="flex flex-wrap items-end gap-3" @submit.prevent="refine">
              <div class="min-w-0 basis-full sm:flex-1 sm:basis-60">
                <label class="cable-label" :for="nameField">{{ $t("cables.ui.name_search") }}</label>
                <div class="mt-1.5 flex gap-2">
                  <input :id="nameField" v-model="query.text" class="cable-field" type="search" maxlength="512" />
                  <Button
                    type="submit"
                    variant="outline"
                    size="icon"
                    class="size-10 shrink-0 border-foreground/70"
                    :aria-label="$t('cables.ui.search_by_name')"
                  >
                    <MdiMagnify />
                  </Button>
                </div>
              </div>
              <label class="cable-label grow sm:grow-0 sm:basis-44"
                >{{ $t("cables.ui.inventory")
                }}<FormSelect
                  v-model="query.stock"
                  class="border-foreground/70"
                  :options="[
                    { value: false, label: $t('cables.ui.finished') },
                    { value: true, label: $t('cables.ui.wire_stock') },
                  ]"
                  @change="changeInventory"
              /></label>
              <label class="cable-label grow sm:grow-0 sm:basis-40"
                >{{ $t("cables.ui.sort")
                }}<FormSelect
                  v-model="query.sort"
                  class="border-foreground/70"
                  :options="
                    ['name', 'length', 'location', 'recent', 'rate'].map(s => ({ value: s, label: optionLabel(s) }))
                  "
                  @change="refine"
              /></label>
              <Button
                type="button"
                variant="outline"
                class="h-10 border-foreground/70"
                :aria-expanded="filtersOpen"
                :aria-controls="filterPanel"
                @click="filtersOpen = !filtersOpen"
              >
                <MdiFilterVariant aria-hidden="true" />
                {{ filters ? $t("cables.ui.filters_count", { count: filters }) : $t("cables.ui.filters") }}
              </Button>
            </form>
            <div v-show="filtersOpen" :id="filterPanel" class="space-y-4 border-t pt-4">
              <form class="grid items-end gap-2 sm:grid-cols-[minmax(0,1fr)_auto]" @submit.prevent="parse">
                <label class="cable-label grow"
                  >{{ $t("cables.ui.describe")
                  }}<input
                    v-model="phrase"
                    class="cable-field"
                    placeholder="USB-C to USB-C, 40 Gbps and 100 W, under 2m"
                    required
                    maxlength="512"
                    :aria-describedby="phraseHint"
                /></label>
                <Button type="submit" variant="outline" class="h-10 border-foreground/70">{{
                  $t("cables.ui.interpret")
                }}</Button>
              </form>
              <p :id="phraseHint" class="text-sm text-muted-foreground">{{ $t("cables.ui.phrase_help") }}</p>
              <p v-if="query.locationId" class="text-sm">
                {{
                  $t(query.subtree ? "cables.ui.with_subtree" : "cables.ui.with_location", {
                    name: locationName,
                  })
                }}
              </p>
              <p v-if="warnings.length" role="alert">{{ $t("cables.ui.unrecognized") }} · {{ warningText }}</p>
              <form class="space-y-4 border-t pt-4" @submit.prevent="apply">
                <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                  <label class="cable-label"
                    >{{ $t("cables.ui.asset_id")
                    }}<input
                      class="cable-field"
                      type="number"
                      min="1"
                      :value="query.asset || ''"
                      @input="query.asset = numberInput($event) ?? 0"
                  /></label>
                  <label class="cable-label"
                    >{{ $t("cables.ui.availability")
                    }}<FormSelect
                      v-model="query.availability"
                      class="border-foreground/70"
                      :options="[
                        { value: '', label: $t('cables.ui.all') },
                        { value: 'available', label: optionLabel('available') },
                        { value: 'installed', label: optionLabel('installed') },
                      ]"
                  /></label>
                  <template v-if="!query.stock">
                    <label v-for="side in ends" :key="side" class="cable-label"
                      >{{ $t(side === "from" ? "cables.ui.connector_a" : "cables.ui.connector_b")
                      }}<CableConnectorPicker
                        v-model="query[side].connector"
                        :connectors="catalog.connectors"
                        :any="$t('cables.ui.any')"
                    /></label>
                    <label class="cable-label"
                      >{{ $t("cables.ui.kind")
                      }}<FormSelect
                        v-model="query.kind"
                        class="border-foreground/70"
                        :options="[
                          { value: '', label: $t('cables.ui.any') },
                          ...catalog.kinds
                            .filter(k => k !== 'bulk_wire_spool')
                            .map(k => ({ value: k, label: optionLabel(k) })),
                        ]"
                    /></label>
                    <label class="cable-label"
                      >{{ $t("cables.ui.ends_linked")
                      }}<FormSelect
                        v-model="query.pathKind"
                        class="border-foreground/70"
                        :options="[
                          { value: '', label: $t('cables.ui.any') },
                          ...['direct', 'conversion', 'contactless', 'unknown'].map(k => ({
                            value: k,
                            label: optionLabel(k),
                          })),
                        ]"
                    /></label>
                  </template>
                  <FormLengthField v-else v-model="query.remainingMm" :label="$t('cables.ui.remaining_at_least')" />
                  <FormLengthField v-model="query.minimumMm" :label="$t('cables.ui.minimum_length')" />
                  <FormLengthField v-model="query.maximumMm" :label="$t('cables.ui.maximum_length')" />
                  <label class="cable-label"
                    >{{ $t("cables.ui.construction")
                    }}<input
                      v-model="query.construction"
                      class="cable-field"
                      :placeholder="$t('cables.ui.construction_hint')"
                  /></label>
                </div>
                <details class="rounded-md border bg-background p-3">
                  <summary class="cable-disclosure">{{ $t("cables.ui.advanced") }}</summary>
                  <div class="grid gap-3 py-3 sm:grid-cols-2">
                    <template v-if="!query.stock">
                      <fieldset v-for="side in ends" :key="side" class="min-w-0 space-y-2">
                        <legend>{{ side === "from" ? "A" : "B" }}</legend>
                        <label class="cable-label"
                          >{{ $t("cables.ui.termination")
                          }}<FormSelect
                            v-model="query[side].termination"
                            class="border-foreground/70"
                            :options="[
                              { value: '', label: $t('cables.ui.any') },
                              ...catalog.terminations.map(termination => ({
                                value: termination,
                                label: optionLabel(termination),
                              })),
                            ]"
                        /></label>
                        <label class="cable-label"
                          >{{ $t("cables.ui.role")
                          }}<FormSelect
                            v-model="query[side].role"
                            class="border-foreground/70"
                            :options="[
                              { value: '', label: $t('cables.ui.any') },
                              ...catalog.roles.map(role => ({ value: role, label: optionLabel(role) })),
                            ]"
                        /></label>
                        <label class="cable-label"
                          >{{ $t("cables.ui.subtype") }}<input v-model="query[side].subtype" class="cable-field"
                        /></label>
                      </fieldset>
                      <label class="cable-label"
                        >{{ $t("cables.ui.protocol") }}<input v-model="query.protocol" class="cable-field"
                      /></label>
                      <label class="cable-label"
                        >{{ $t("cables.ui.signals")
                        }}<input
                          class="cable-field"
                          :value="query.signals.join(', ')"
                          @change="query.signals = listInput($event)"
                      /></label>
                    </template>
                    <LocationSelector v-model="location" @update:model-value="query.locationId = $event?.id ?? null" />
                    <Button
                      v-if="query.locationId && !location"
                      type="button"
                      variant="outline"
                      class="h-auto min-h-9 min-w-0 whitespace-normal break-words border-foreground/70"
                      @click="query.locationId = null"
                    >
                      {{
                        $t("cables.ui.clear_location", {
                          name: locationName,
                        })
                      }}
                    </Button>
                    <label class="cable-label"
                      ><Checkbox v-model="query.subtree" /> {{ $t("cables.ui.subtree") }}</label
                    >
                    <label class="cable-label"
                      >{{ $t("cables.ui.ranking")
                      }}<input v-model="query.rankText" class="cable-field" :placeholder="$t('cables.ui.ranking_hint')"
                    /></label>
                  </div>
                </details>
                <div class="flex flex-wrap gap-4">
                  <label v-if="!query.stock" class="cable-label"
                    ><Checkbox v-model="query.requireTip" /> {{ $t("cables.ui.require_tip") }}</label
                  >
                  <label v-if="!query.stock" class="cable-label"
                    ><Checkbox v-model="query.directional" :aria-describedby="directionHint" />
                    {{ $t("cables.ui.directional") }}</label
                  >
                  <label class="cable-label"
                    ><Checkbox v-model="query.includeUnknown" :aria-describedby="unknownHint" />
                    {{ $t("cables.ui.include_unknown") }}</label
                  >
                  <label class="cable-label"
                    ><Checkbox v-model="query.includeArchived" /> {{ $t("cables.ui.include_archived") }}</label
                  >
                  <label class="cable-label"
                    ><Checkbox v-model="query.includeSold" /> {{ $t("cables.ui.include_sold") }}</label
                  >
                </div>
                <div class="space-y-1 text-sm text-muted-foreground">
                  <p v-if="!query.stock" :id="directionHint">{{ $t("cables.ui.directional_hint") }}</p>
                  <p :id="unknownHint">{{ $t("cables.ui.include_unknown_hint") }}</p>
                </div>
                <fieldset
                  v-for="(r, i) in query.requirements"
                  :key="i"
                  class="grid min-w-0 items-end gap-2 rounded border p-3 sm:grid-cols-2 lg:grid-cols-4"
                >
                  <legend>{{ $t("cables.ui.requirement", { number: i + 1 }) }}</legend>
                  <label class="cable-label"
                    >{{ $t("cables.ui.capability")
                    }}<FormSelect
                      class="border-foreground/70"
                      :model-value="r.property"
                      :options="
                        catalog.properties.map(p => ({
                          value: p.key,
                          label: propertyLabel(p.key, catalog?.properties),
                        }))
                      "
                      @update:model-value="setProperty(i, $event)"
                  /></label>
                  <label class="cable-label"
                    >{{ $t("cables.ui.evidence")
                    }}<FormSelect
                      v-model="r.evidence"
                      class="border-foreground/70"
                      :options="
                        ['verified', 'claimed', 'certified', 'marker', 'any'].map(e => ({
                          value: e,
                          label: optionLabel(e),
                        }))
                      "
                  /></label>
                  <label class="cable-label"
                    >{{ $t("cables.ui.comparison")
                    }}<FormSelect
                      v-model="r.comparator"
                      class="border-foreground/70"
                      :options="operators(r).map(op => ({ value: op, label: optionLabel(op) }))"
                      @change="changeOperator(r)"
                  /></label>
                  <template v-if="!['unknown', 'unsupported'].includes(r.comparator)">
                    <label v-if="['number', 'range'].includes(definition(r)?.kind ?? '')" class="cable-label"
                      >{{ $t("cables.ui.value_unit", { unit: r.unit })
                      }}<input v-model.number="r.numberValue" class="cable-field" type="number" required
                    /></label>
                    <label v-else-if="definition(r)?.kind === 'boolean'" class="cable-label"
                      >{{ $t("cables.ui.value")
                      }}<FormSelect
                        v-model="r.boolValue"
                        class="border-foreground/70"
                        required
                        :options="[
                          { value: true, label: $t('global.yes') },
                          { value: false, label: $t('global.no') },
                        ]"
                    /></label>
                    <label v-else-if="definition(r)?.kind === 'set'" class="cable-label"
                      >{{ $t("cables.ui.members")
                      }}<input
                        class="cable-field"
                        :value="r.members.join(', ')"
                        required
                        @change="r.members = listInput($event)"
                    /></label>
                    <template v-else-if="r.mode">
                      <label v-for="f in fields" :key="f" class="cable-label"
                        >{{ $t("cables.ui." + f)
                        }}<input
                          class="cable-field"
                          :value="r.mode[f]"
                          type="number"
                          min="1"
                          :required="f !== 'depthBits'"
                          @input="r.mode[f] = numberInput($event)!"
                      /></label>
                      <label class="cable-label">HDR<input v-model="r.mode.hdr" class="cable-field" /></label
                      ><label class="cable-label"
                        >{{ $t("cables.ui.chroma") }}<input v-model="r.mode.chroma" class="cable-field"
                      /></label>
                    </template>
                    <CableKeyChoice
                      v-else-if="knownKeys[r.property]"
                      :key="r.property"
                      v-model="r.keyValue"
                      :label="$t('cables.ui.value')"
                      :known="knownKeys[r.property]!"
                    />
                    <label v-else class="cable-label"
                      >{{ $t("cables.ui.value") }}<input v-model="r.keyValue" class="cable-field" required
                    /></label>
                  </template>
                  <Button
                    type="button"
                    variant="outline"
                    class="border-foreground/70"
                    @click="query.requirements.splice(i, 1)"
                    >{{ $t("cables.ui.remove_requirement") }}</Button
                  >
                </fieldset>
                <div class="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    class="border-foreground/70"
                    @click="setProperty(query.requirements.length, 'data.negotiated')"
                  >
                    {{ $t("cables.ui.add_requirement") }}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    class="border-foreground/70"
                    @click="
                      reset();
                      apply();
                    "
                  >
                    {{ $t("cables.ui.reset") }}
                  </Button>
                  <Button type="submit" :disabled="busy">{{ $t("cables.ui.search") }}</Button>
                </div>
              </form>
            </div>
          </section>
          <p role="status" class="text-sm">{{ busy ? $t("cables.ui.searching") : message }}</p>
          <section v-if="page" class="space-y-3">
            <h2 ref="resultsHeading" tabindex="-1" class="text-lg font-semibold focus-visible:outline-none">
              {{ $t("cables.ui.results", { count: page.total }) }}
              <span v-if="page.applied.rankText && !page.ranked">· {{ $t("cables.ui.deterministic") }}</span>
            </h2>
            <p v-if="!page.items.length" class="rounded-lg bg-card p-4 text-card-foreground shadow">
              {{ $t(page.total ? "cables.ui.empty_page" : "cables.ui.empty") }}
            </p>
            <div v-if="page.items.length" class="flex flex-wrap items-center gap-3">
              <label class="cable-label"
                ><Checkbox
                  :model-value="selected.length === page.items.length"
                  @update:model-value="selected = $event === true ? page.items.map(row => row.item.id) : []"
                />
                {{ $t("cables.ui.select_page") }}</label
              >
              <Button
                type="button"
                variant="outline"
                class="h-auto min-h-9 whitespace-normal border-foreground/70"
                @click="downloadCableCSV(page.items)"
              >
                {{ $t("cables.ui.download") }}
              </Button>
            </div>
            <CableSelection
              v-if="selected.length"
              :items="page.items.filter(row => selected.includes(row.item.id)).map(row => row.item)"
              @refresh="refresh"
            />
            <div class="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
              <article
                v-for="row in page.items"
                :key="row.item.id"
                class="min-w-0 space-y-2 break-words rounded-lg bg-card p-4 text-card-foreground shadow"
              >
                <div class="flex items-center gap-3">
                  <Checkbox
                    :model-value="selected.includes(row.item.id)"
                    :aria-label="$t('cables.ui.select_item', { name: row.item.name })"
                    @update:model-value="selected = toggled(selected, row.item.id, $event === true)"
                  />
                  <img
                    v-if="row.item.imageId"
                    class="size-14 rounded object-cover"
                    :src="
                      api.authURL(
                        '/entities/' + row.item.id + '/attachments/' + (row.item.thumbnailId || row.item.imageId)
                      )
                    "
                    alt=""
                  />
                  <NuxtLink
                    :to="cableDestination(row.item.id, row.kind === 'bulk_wire_spool' ? 'stock' : undefined)"
                    class="min-w-0 font-semibold underline"
                    >{{ row.item.name }} · #{{ row.item.assetId }}</NuxtLink
                  >
                </div>
                <p>
                  {{ optionLabel(row.kind) }} ·
                  {{ row.endpoints.map(e => connectorLabel(e.connector, catalog?.connectors)).join(" / ") }} ·
                  {{ length(row.lengthMm) }}
                </p>
                <p v-if="row.kind === 'bulk_wire_spool'">
                  {{ remaining(row.remainingMm) }}
                </p>
                <p>
                  {{ row.item.location?.name || row.item.parent?.name || $t("cables.ui.no_location") }} ·
                  {{
                    row.sold
                      ? optionLabel("sold")
                      : row.item.archived
                        ? optionLabel("archived")
                        : row.installed
                          ? optionLabel("installed")
                          : row.reserved
                            ? optionLabel("reserved")
                            : row.tipUnavailable
                              ? $t("cables.ui.tip_missing")
                              : optionLabel("available")
                  }}
                </p>
                <div v-if="row.configuration">
                  <p>{{ $t("cables.ui.configuration", { name: row.configuration.label }) }}</p>
                  <ul>
                    <li v-for="tip in row.configuration.tips" :key="tip.interfaceId">
                      {{ $t("cables.ui.required_tip") }} ·
                      <NuxtLink v-if="tip.itemId" :to="cableDestination(tip.itemId, 'tip')" class="underline">{{
                        tip.snapshot || $t("cables.ui.view_tip")
                      }}</NuxtLink>
                      <span v-else>{{ $t("cables.ui.unavailable") }}</span>
                    </li>
                  </ul>
                </div>
                <p v-if="row.match.missing.length">
                  {{
                    $t("cables.ui.missing", {
                      properties: row.match.missing.map(key => propertyLabel(key, catalog?.properties)).join(", "),
                    })
                  }}
                </p>
                <p v-if="row.lastTest">{{ $t("cables.ui.last_test", { date: fmtDate(row.lastTest) }) }}</p>
                <p v-if="!row.evidence.length">{{ $t("cables.ui.no_evidence") }}</p>
                <CableObservations v-else :row="row" :properties="catalog?.properties" />
              </article>
            </div>
            <nav
              v-if="page.applied.offset > 0 || page.total > page.applied.limit"
              :aria-label="$t('cables.ui.pages')"
              class="flex gap-3"
            >
              <Button
                type="button"
                variant="outline"
                class="border-foreground/70"
                :disabled="busy || !page.applied.offset"
                @click="search(0, { ...page.applied, offset: Math.max(0, page.applied.offset - page.applied.limit) })"
              >
                {{ $t("cables.ui.previous") }}
              </Button>
              <Button
                type="button"
                variant="outline"
                class="border-foreground/70"
                :disabled="busy || page.applied.offset + page.applied.limit >= page.total"
                @click="search(0, { ...page.applied, offset: page.applied.offset + page.applied.limit })"
              >
                {{ $t("cables.ui.next") }}
              </Button>
            </nav>
          </section>
        </TabsContent>
        <TabsContent value="finder">
          <CableFinder :catalog="catalog" :query="applied" expanded />
        </TabsContent>
      </TabsRoot>
    </template>
  </BaseContainer>
</template>
