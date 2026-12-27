<script setup lang="ts">
  import type {
    CableCounts,
    CablePage,
    CableQuery,
    CablesCatalog,
    CablesRequirement,
    EntitySummary,
  } from "~/lib/api/types/data-contracts";
  import { downloadCableCSV } from "~/lib/cable-transfer";
  import { emptyQuery, parseCableQuery, requirement } from "~/lib/cable-search";
  import { describeResult } from "~/lib/cable-tests";
  import { useFlatLocations } from "~/composables/use-location-helpers";
  import LocationSelector from "~/components/Location/Selector.vue";
  import CableSelection from "~/components/Item/CableSelection.vue";
  import CableScan from "~/components/Item/CableScan.vue";
  import CableFinder from "~/components/Item/CableFinder.vue";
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
  const query = ref(emptyQuery());
  const locations = useFlatLocations();
  const location = ref<EntitySummary | null>(null);
  const phrase = ref("");
  const warnings = ref<string[]>([]);
  const message = ref("");
  const busy = ref(false);
  const ends = ["from", "to"] as const;
  const lengths = ["minimumMm", "maximumMm"] as const;
  const fields = ["width", "height", "refreshMhz", "depthBits"] as const;
  let generation = 0;
  let initialFilters = route.query.filters;
  let controller: AbortController | undefined;
  const definition = (r: CablesRequirement) => catalog.value?.properties.find(p => p.key === r.property);
  const connector = (key: string) => catalog.value?.connectors.find(c => c.key === key)?.label ?? key;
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
    page.value = undefined;
  }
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
  async function search(offset = 0, restore?: CableQuery) {
    controller?.abort();
    const request = new AbortController();
    controller = request;
    busy.value = true;
    message.value = "";
    const body = restore ?? { ...query.value, offset, locationId: location.value?.id ?? query.value.locationId };
    let response;
    try {
      response = await api.items.searchCables(body, request.signal);
    } catch (error) {
      if (request.signal.aborted) return;
      throw error;
    } finally {
      if (controller === request) {
        controller = undefined;
        busy.value = false;
      }
    }
    if (request.signal.aborted) return;
    if (response.error) {
      message.value = "Could not search. Check your filters and collection access.";
      page.value = undefined;
      return;
    }
    page.value = response.data;
    const applied = response.data.applied;
    if (restore) {
      query.value = {
        ...applied,
        from: { ...applied.from },
        to: { ...applied.to },
        signals: [...(applied.signals ?? [])],
        requirements: (applied.requirements ?? []).map(r => ({
          ...r,
          members: [...(r.members ?? [])],
          ...(r.mode && { mode: { ...r.mode } }),
        })),
      };
    }
    const shared = { ...applied, rankText: "" };
    await router.replace({ query: { filters: JSON.stringify(shared) } });
  }
  watch(
    [tenant, session],
    async ([group, user]) => {
      const ticket = ++generation;
      controller?.abort();
      controller = undefined;
      busy.value = false;
      reset();
      page.value = undefined;
      counts.value = undefined;
      catalog.value = undefined;
      if (!group || !user) return;
      api = useUserApi(group);
      const [defs, stats] = await Promise.all([api.items.cableCatalog(), api.items.cableCounts()]);
      if (ticket !== generation) return;
      if (defs.error) {
        message.value = "Cable Library is unavailable in this collection.";
        return;
      }
      catalog.value = defs.data;
      if (!stats.error) counts.value = stats.data;
      const filter = initialFilters;
      initialFilters = undefined;
      if (typeof filter === "string") {
        try {
          const parsed = JSON.parse(filter);
          if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error();
          await search(0, { ...emptyQuery(), ...parsed, rankText: "" });
          return;
        } catch {
          message.value = "Unable to read shared filters.";
          return;
        }
      }
      await search();
    },
    { immediate: true }
  );
  onUnmounted(() => {
    generation++;
    controller?.abort();
  });
</script>
<template>
  <main data-library class="mx-auto max-w-screen-2xl space-y-5 p-4">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">Cable Library</h1>
      <CableScan v-if="catalog" />
    </header>
    <p v-if="counts" class="text-sm text-muted-foreground">
      {{ counts.profiles }} profiles · {{ counts.candidates }} possible unprofiled items ·
      {{ counts.untested }} awaiting tests · {{ counts.installed }} active links · {{ counts.recentFailures }} failures
      or errors in 30 days
    </p>
    <template v-if="catalog">
      <CableFinder :catalog="catalog" :query="query" />
      <form class="flex flex-wrap items-end gap-2" @submit.prevent="parse">
        <label class="grow"
          >Describe a cable<input
            v-model="phrase"
            placeholder="USB-C to USB-C, 40 Gbps and 100 W, under 2m"
            required
            maxlength="512"
        /></label>
        <button type="submit">Interpret filters</button>
      </form>
      <p v-if="query.locationId">
        Location · {{ locations.find(l => l.id === query.locationId)?.treeString ?? query.locationId
        }}{{ query.subtree ? " and nested containers" : "" }}
      </p>
      <p v-if="warnings.length" role="alert">Review unrecognized terms before searching · {{ warnings.join(", ") }}</p>
      <form class="space-y-4 rounded-lg border p-4" @submit.prevent="search()">
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label
            >Inventory<select
              v-model="query.stock"
              @change="
                query.kind = '';
                query.from = emptyQuery().from;
                query.to = emptyQuery().to;
                query.protocol = '';
                query.signals = [];
                query.pathKind = '';
                query.directional = false;
                query.requireTip = false;
                query.minimumMm = null;
                query.maximumMm = null;
                query.remainingMm = null;
              "
            >
              <option :value="false">Finished cables</option>
              <option :value="true">Wire stock</option>
            </select></label
          >
          <label>Name, model or description<input v-model="query.text" type="search" /></label>
          <label
            >Asset ID<input
              type="number"
              min="1"
              :value="query.asset || ''"
              @input="query.asset = numberInput($event) ?? 0"
          /></label>
          <label
            >Availability<select v-model="query.availability">
              <option value="">All</option>
              <option value="available">Available</option>
              <option value="installed">Installed</option>
            </select></label
          >
          <template v-if="!query.stock">
            <label v-for="side in ends" :key="side"
              >{{ side === "from" ? "Connector A" : "Connector B"
              }}<select v-model="query[side].connector">
                <option value="">Any</option>
                <option v-for="c in catalog.connectors" :key="c.key" :value="c.key">{{ c.label }}</option>
              </select></label
            >
            <label
              >Kind<select v-model="query.kind">
                <option value="">Any</option>
                <option v-for="k in catalog.kinds.filter(k => k !== 'bulk_wire_spool')" :key="k">{{ k }}</option>
              </select></label
            >
            <label
              >Path type<select v-model="query.pathKind">
                <option value="">Any</option>
                <option v-for="k in ['direct', 'conversion', 'contactless', 'unknown']" :key="k">{{ k }}</option>
              </select></label
            >
          </template>
          <label v-else
            >Remaining at least (mm)<input
              type="number"
              min="0"
              :value="query.remainingMm"
              @input="query.remainingMm = numberInput($event)"
          /></label>
          <label v-for="key in lengths" :key="key"
            >{{ key === "minimumMm" ? "Minimum" : "Maximum" }} length (mm)<input
              type="number"
              min="0"
              :value="query[key]"
              @input="query[key] = numberInput($event)"
          /></label>
          <label>Construction<input v-model="query.construction" placeholder="active, passive…" /></label>
          <label
            >Sort by<select v-model="query.sort">
              <option v-for="s in ['name', 'length', 'location', 'recent', 'rate']" :key="s">{{ s }}</option>
            </select></label
          >
        </div>
        <details>
          <summary>Endpoint details, location and ranking</summary>
          <div class="grid gap-3 py-3 sm:grid-cols-2">
            <template v-if="!query.stock">
              <fieldset v-for="side in ends" :key="side">
                <legend>{{ side === "from" ? "A" : "B" }}</legend>
                <label
                  >Termination<select v-model="query[side].termination">
                    <option value="">Any</option>
                    <option v-for="t in catalog.terminations" :key="t">{{ t }}</option>
                  </select></label
                >
                <label
                  >Role<select v-model="query[side].role">
                    <option value="">Any</option>
                    <option v-for="role in catalog.roles" :key="role">{{ role }}</option>
                  </select></label
                >
                <label>Subtype<input v-model="query[side].subtype" /></label>
              </fieldset>
              <label>Required protocol<input v-model="query.protocol" /></label>
              <label
                >Channel signals, comma separated<input
                  :value="query.signals.join(', ')"
                  @change="query.signals = listInput($event)"
              /></label>
            </template>
            <LocationSelector v-model="location" @update:model-value="query.locationId = $event?.id ?? null" />
            <button v-if="query.locationId && !location" type="button" @click="query.locationId = null">
              Clear location {{ locations.find(l => l.id === query.locationId)?.treeString ?? query.locationId }}
            </button>
            <label><input v-model="query.subtree" type="checkbox" /> Include nested containers</label>
            <label
              >Optional embedding ranking (not shared)<input
                v-model="query.rankText"
                placeholder="Only eligible results are ranked"
            /></label>
          </div>
        </details>
        <div class="flex flex-wrap gap-4">
          <label v-if="!query.stock"
            ><input v-model="query.requireTip" type="checkbox" /> Require an available detachable tip</label
          >
          <label v-if="!query.stock"><input v-model="query.directional" type="checkbox" /> Require A → B</label>
          <label><input v-model="query.includeUnknown" type="checkbox" /> Include unknown capabilities</label>
          <label><input v-model="query.includeArchived" type="checkbox" /> Include archived</label>
          <label><input v-model="query.includeSold" type="checkbox" /> Include sold</label>
        </div>
        <fieldset
          v-for="(r, i) in query.requirements"
          :key="i"
          class="grid gap-2 rounded border p-3 sm:grid-cols-2 lg:grid-cols-5"
        >
          <legend>Requirement {{ i + 1 }}</legend>
          <label
            >Capability<select :value="r.property" @change="setProperty(i, ($event.target as HTMLSelectElement).value)">
              <option v-for="p in catalog.properties" :key="p.key" :value="p.key">{{ p.label }}</option>
            </select></label
          >
          <label
            >Evidence<select v-model="r.evidence">
              <option v-for="e in ['verified', 'claimed', 'certified', 'marker', 'any']" :key="e">{{ e }}</option>
            </select></label
          >
          <label
            >Comparison<select v-model="r.comparator" @change="changeOperator(r)">
              <option v-for="op in operators(r)" :key="op">{{ op }}</option>
            </select></label
          >
          <template v-if="!['unknown', 'unsupported'].includes(r.comparator)">
            <label v-if="['number', 'range'].includes(definition(r)?.kind ?? '')"
              >Value ({{ r.unit }})<input v-model.number="r.numberValue" type="number" required
            /></label>
            <label v-else-if="definition(r)?.kind === 'boolean'"
              >Value<select v-model="r.boolValue" required>
                <option :value="true">Yes</option>
                <option :value="false">No</option>
              </select></label
            >
            <label v-else-if="definition(r)?.kind === 'set'"
              >Members<input :value="r.members.join(', ')" required @change="r.members = listInput($event)"
            /></label>
            <template v-else-if="r.mode">
              <label v-for="f in fields" :key="f"
                >{{ f
                }}<input
                  :value="r.mode[f]"
                  type="number"
                  min="1"
                  :required="f !== 'depthBits'"
                  @input="r.mode[f] = numberInput($event)!"
              /></label>
              <label>HDR<input v-model="r.mode.hdr" /></label><label>Chroma<input v-model="r.mode.chroma" /></label>
            </template>
            <label v-else>Value<input v-model="r.keyValue" required /></label>
          </template>
          <button type="button" @click="query.requirements.splice(i, 1)">Remove requirement</button>
        </fieldset>
        <div class="flex flex-wrap gap-2">
          <button type="button" @click="setProperty(query.requirements.length, 'data.negotiated')">
            Add requirement
          </button>
          <button
            type="button"
            @click="
              reset();
              search();
            "
          >
            Reset
          </button>
          <button type="submit" :disabled="busy">Search cables</button>
        </div>
      </form>
    </template>
    <p role="status">{{ busy ? "Searching…" : message }}</p>
    <template v-if="page">
      <p>
        {{ page.total }} results <span v-if="page.applied.rankText && !page.ranked">· Using deterministic order</span>
      </p>
      <p v-if="!page.total">
        No cable matched all filters. Review the requirements or look for unprofiled items in inventory.
      </p>
      <label v-if="page.items.length"
        ><input
          type="checkbox"
          :checked="selected.length === page.items.length"
          @change="selected = selected.length === page.items.length ? [] : page.items.map(row => row.item.id)"
        />
        Select this page</label
      >
      <button v-if="page.items.length" type="button" class="underline" @click="downloadCableCSV(page.items)">
        Download this page as summary CSV
      </button>
      <CableSelection
        v-if="selected.length"
        :items="page.items.filter(row => selected.includes(row.item.id)).map(row => row.item)"
        @refresh="search(0, page.applied)"
      />
      <div class="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
        <article v-for="row in page.items" :key="row.item.id" class="space-y-2 rounded-lg border p-4">
          <div class="flex items-center gap-3">
            <input v-model="selected" type="checkbox" :value="row.item.id" :aria-label="'Select ' + row.item.name" />
            <img
              v-if="row.item.imageId"
              class="size-14 rounded object-cover"
              :src="
                api.authURL('/entities/' + row.item.id + '/attachments/' + (row.item.thumbnailId || row.item.imageId))
              "
              alt=""
            />
            <NuxtLink :to="'/item/' + row.item.id" class="font-semibold underline"
              >{{ row.item.name }} · #{{ row.item.assetId }}</NuxtLink
            >
          </div>
          <p>
            {{ row.kind }} · {{ row.endpoints.map(e => connector(e.connector)).join(" / ") }} ·
            {{ row.lengthMm == null ? "Unknown length" : row.lengthMm + " mm" }}
          </p>
          <p v-if="row.kind === 'bulk_wire_spool'">
            Remaining · {{ row.remainingMm == null ? "Unknown" : row.remainingMm + " mm" }}
          </p>
          <p>
            {{ row.item.location?.name || row.item.parent?.name || "No location" }} ·
            {{
              row.sold
                ? "Sold"
                : row.item.archived
                  ? "Archived"
                  : row.installed
                    ? "Installed"
                    : row.reserved
                      ? "Reserved"
                      : row.tipUnavailable
                        ? "Base only · required tip unavailable"
                        : "Available"
            }}
          </p>
          <div v-if="row.configuration">
            <p>Configuration · {{ row.configuration.label }}</p>
            <ul>
              <li v-for="tip in row.configuration.tips" :key="tip.interfaceId">
                Required tip ·
                <NuxtLink v-if="tip.itemId" :to="'/item/' + tip.itemId" class="underline">{{
                  tip.snapshot || "View tip"
                }}</NuxtLink>
                <span v-else>Unavailable</span>
              </li>
            </ul>
          </div>
          <p v-if="row.match.missing.length">Unknown · {{ row.match.missing.join(", ") }}</p>
          <p v-if="row.lastTest">Last test · {{ new Date(row.lastTest).toLocaleDateString() }}</p>
          <p v-if="!row.evidence.length">No evidence recorded</p>
          <details v-else>
            <summary>{{ row.evidence.length }} observations</summary>
            <p v-for="e in row.evidence" :key="e.id">
              {{ row.match.assertions.includes(e.id) ? "Matched · " : "" }}{{ describeResult(e) }} · {{ e.observedAt }}
              {{ e.conditions }}
            </p>
          </details>
        </article>
      </div>
      <nav aria-label="Cable pages" class="flex gap-3">
        <button
          :disabled="busy || !page.applied.offset"
          @click="search(0, { ...page.applied, offset: Math.max(0, page.applied.offset - page.applied.limit) })"
        >
          Previous
        </button>
        <button
          :disabled="busy || page.applied.offset + page.applied.limit >= page.total"
          @click="search(0, { ...page.applied, offset: page.applied.offset + page.applied.limit })"
        >
          Next
        </button>
      </nav>
    </template>
  </main>
</template>
<style scoped>
  [data-library] :is(input:not([type="checkbox"]), select, button) {
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    padding: 0.55rem;
    background: var(--background);
    min-width: 0;
    max-width: 100%;
  }
  [data-library] label:not(:has(input[type="checkbox"])) {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.875rem;
  }
  [data-library] :is(button, summary) {
    cursor: pointer;
  }
  [data-library] button[type="submit"] {
    background: var(--primary);
    color: var(--primary-foreground);
  }
  [data-library] button:disabled {
    opacity: 0.5;
    cursor: default;
  }
</style>
