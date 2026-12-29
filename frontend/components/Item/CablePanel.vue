<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { proposeProfile } from "~/lib/cable-transfer";
  import CableBatchForm from "./CableBatchForm.vue";
  import CableComponentPicker from "./CableComponentPicker.vue";
  import CablePorts from "./CablePorts.vue";
  import CableScan from "./CableScan.vue";
  import CableTests from "./CableTests.vue";
  import WireStock from "./WireStock.vue";
  import type { CableDetail, CablesCatalog, CablesProfile, EntityOut } from "~/lib/api/types/data-contracts";
  import {
    cableUUID,
    endpoint,
    pathBetween,
    newProfile,
    removeEndpoint,
    templates,
    units,
    millimetres,
  } from "~/lib/cable-profile";
  const { t } = useI18n();
  const { optionLabel, length: displayLength } = useCableDisplay();
  const emit = defineEmits<{ refresh: []; converted: [rows: { id: string; name: string }[]] }>();
  function refreshItemAndProfile() {
    emit("refresh");
    void load();
  }
  const props = defineProps<{
    item: EntityOut;
    embedded?: boolean;
    current?: CableDetail | null;
    adaptive?: boolean;
    canSetup?: boolean;
    portsOnly?: boolean;
    readonly?: boolean;
  }>();
  const api = useUserApi();
  const catalog = ref<CablesCatalog>();
  const saved = ref<CableDetail>();
  const draft = ref<CablesProfile>();
  const message = ref("");
  const busy = ref(false);
  const ready = ref(false);
  const unit = ref<keyof typeof units>("mm");
  const length = ref<number | "">("");

  const fields = ["inputMinMv", "inputMaxMv", "outputMv", "cutoffMv", "fuseMa"] as const;
  const suggestion = computed(() => proposeProfile(props.item));
  const template = ref<keyof typeof templates>(suggestion.value.starter);
  const connectors = computed(() => catalog.value?.connectors ?? []);
  const describe = (key: string) => connectors.value.find(c => c.key === key)?.label ?? key;
  const panelVisible = ref(false);
  const loading = ref(false);
  const route = useRoute();
  const router = useRouter();
  let initial = "";
  function command() {
    if (!draft.value || busy.value || !ready.value) return;
    return {
      profile: { ...draft.value, lengthMm: millimetres(length.value, unit.value) },
      expectedRevision: saved.value?.revision ?? 0,
      requestKey: "",
    };
  }
  function changed() {
    return !!initial && JSON.stringify(command()) !== initial;
  }
  defineExpose({ panelVisible, command, changed });
  function showLoadFailure() {
    panelVisible.value = true;
    ready.value = false;
    message.value = t("cables.ui.load_details");
  }
  async function load() {
    let enabled = panelVisible.value || !!props.embedded || !!props.adaptive;
    loading.value = true;
    ready.value = false;
    try {
      if (props.embedded || props.portsOnly) {
        const defs = await api.items.cableCatalog();
        if (defs.error) {
          showLoadFailure();
          return;
        }
        catalog.value = defs.data;
        saved.value = props.current ?? undefined;
        ready.value = true;
        panelVisible.value = true;
        if (props.embedded) {
          const selected = window.history.state?.cableTemplate;
          if (typeof selected === "string" && Object.hasOwn(templates, selected))
            template.value = selected as keyof typeof templates;
          edit();
          initial = JSON.stringify(command());
        }
        return;
      }
      const group = await api.group.get(undefined, true);
      if (group.error) {
        if (enabled) showLoadFailure();
        return;
      }
      if (!group.data.cablesEnabled) {
        ready.value = false;
        panelVisible.value = false;
        message.value = "";
        return;
      }
      enabled = true;
      const [defs, detail] = await Promise.all([api.items.cableCatalog(), api.items.cableProfile(props.item.id)]);
      if (defs.error || (detail.error && detail.status !== 404)) {
        showLoadFailure();
        return;
      }
      panelVisible.value = true;
      catalog.value = defs.data;
      saved.value = detail.error ? undefined : detail.data;
      ready.value = true;
      message.value = "";
    } catch {
      if (enabled) showLoadFailure();
    } finally {
      loading.value = false;
    }
  }
  onMounted(load);
  const observedRevision = ref(0);
  const syncing = ref(false);
  const stale = computed(() => observedRevision.value > (saved.value?.revision ?? 0));
  // Tests and stock share a revision with the profile. Never advance a profile
  // write token without also obtaining the corresponding editable fields.
  async function observe(revision: number) {
    observedRevision.value = Math.max(observedRevision.value, revision);
    if (syncing.value || !stale.value) return;
    syncing.value = true;
    try {
      while (stale.value) {
        const requested = observedRevision.value;
        const itemID = props.item.id;
        const result = await api.items.cableProfile(itemID);
        if (
          result.error ||
          result.data.entityId !== itemID ||
          itemID !== props.item.id ||
          result.data.revision < requested
        ) {
          if (result.error && [401, 403, 404].includes(result.status)) showLoadFailure();
          return;
        }
        saved.value = result.data;
      }
    } finally {
      syncing.value = false;
    }
  }
  let draftRevision = 0;
  function edit() {
    if (stale.value || syncing.value) return;
    draftRevision = saved.value?.revision ?? 0;
    if (props.adaptive && !props.embedded) {
      void router.push({
        path: "/item/" + props.item.id + "/edit",
        query: { setup: "cable" },
        state: { itemReturn: route.fullPath, cableTemplate: template.value },
      });
      return;
    }
    draft.value = saved.value ? structuredClone(toRaw(saved.value.profile)) : newProfile(template.value);
    length.value = draft.value.lengthMm ?? "";
    unit.value = "mm";
    message.value = "";
  }
  function addEnd(p: CablesProfile) {
    let i = p.endpoints.length;
    while (p.endpoints.some(e => e.label === endpoint(i).label)) i++;
    p.endpoints.push(endpoint(i));
  }
  function removeEnd(profile: CablesProfile, id: string) {
    const count = profile.paths.filter(path => path.from === id || path.to === id).length;
    if (!count || window.confirm(t("detail_tabs.remove_paths", { count }))) removeEndpoint(profile, id);
  }
  function removeConfig(p: CablesProfile, id: string) {
    const count = p.paths.filter(path => path.configurationId === id).length;
    if (count && !window.confirm(t("detail_tabs.remove_paths", { count }))) return;
    p.configurations = p.configurations.filter(c => c.id !== id);
    p.paths = p.paths.filter(path => path.configurationId !== id);
  }
  const custom = reactive({ name: "", requirements: "", id: cableUUID() });
  async function defineConnector() {
    if (!custom.name.trim() || busy.value) return;
    busy.value = true;
    try {
      const result = await api.items.defineConnector({
        category: "connector",
        key: "custom." + custom.id,
        label: custom.name,
        requirements: custom.requirements,
        requestKey: custom.id,
        expectedRevision: 0,
        mate: "",
        unit: "",
        valueKind: "",
      });
      if (result.error) {
        message.value = "Could not create connector. Only collection owners can add definitions.";
        return;
      }
      catalog.value = result.data;
      message.value = custom.name + " added to the connector list.";
      Object.assign(custom, { name: "", requirements: "", id: cableUUID() });
    } finally {
      busy.value = false;
    }
  }
  let lastPayload = "",
    key = "";
  async function save() {
    if (!draft.value || busy.value) return;
    const profile = draft.value;
    profile.lengthMm = millimetres(length.value, unit.value);
    const expectedRevision = draftRevision;
    const serialized = JSON.stringify({ expectedRevision, profile });
    if (serialized !== lastPayload) {
      lastPayload = serialized;
      key = cableUUID();
    }
    busy.value = true;
    try {
      const result = await api.items.saveCable(props.item.id, { profile, expectedRevision, requestKey: key });
      if (result.error) {
        message.value =
          result.status === 409
            ? "Profile changed. Cancel and reload before editing."
            : "Could not save. Check lengths, unique labels, connections and components, then retry.";
        return;
      }
      saved.value = result.data;
      draft.value = undefined;
      message.value = "Cable profile saved.";
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <section
    v-if="panelVisible"
    data-cable
    class="mt-6 space-y-3 rounded-lg bg-card p-4 text-card-foreground shadow"
    :aria-label="$t('cables.ui.profile')"
  >
    <h2 :id="embedded ? undefined : 'cable-profile'" tabindex="-1" class="scroll-mt-24 text-lg font-semibold">
      <span aria-hidden="true">{{ $t("cables.ui.profile") }}</span><span class="sr-only">{{
        $t("cables.ui.profile_for", { name: item.name })
      }}</span>
    </h2>
    <CableScan v-if="ready && !draft && !portsOnly" />
    <p v-if="embedded && !current" class="text-sm">{{ $t("cables.ui.template") }} · {{ optionLabel(template) }}</p>
    <p role="status">{{ loading ? $t("global.loading") : message }}</p>
    <Button v-if="!ready && !loading" variant="outline" class="border-foreground/70" type="button" @click="load">{{
      $t("cables.ui.reload")
    }}</Button>
    <template v-else-if="ready && catalog && !draft">
      <CablePorts v-if="item.quantity === 1" :readonly="readonly" :item-id="item.id" :catalog="catalog" />
      <template v-if="!portsOnly">
        <div v-if="saved" class="space-y-1">
          <p>
            {{ optionLabel(saved.profile.kind) }} · {{ displayLength(saved.profile.lengthMm) }} ·
            {{ optionLabel(saved.profile.lengthEvidence) }}
          </p>
          <p v-for="e in saved.profile.endpoints" :key="e.id">
            {{ e.label }} · {{ describe(e.connector) }} · {{ optionLabel(e.termination) }} {{ e.subtype }}
            {{ e.details }}
          </p>
          <p v-for="path in saved.profile.paths" :key="path.id">
            {{ saved.profile.endpoints.find(e => e.id === path.from)?.label }}
            {{ { forward: "→", reverse: "←", both: "↔" }[path.direction] ?? "?" }}
            {{ saved.profile.endpoints.find(e => e.id === path.to)?.label }} · {{ optionLabel(path.kind) }}
            {{ path.protocols?.join(", ") }}
          </p>
          <WireStock
            v-if="saved.profile.kind === 'bulk_wire_spool'"
            :revision="saved.revision"
            :item-id="item.id"
            @observed="observe"
            @changed="refreshItemAndProfile"
          />
          <CableTests :item="item" :detail="saved" :catalog="catalog" @observed="observe" @changed="observe" />
        </div>
        <div v-else class="space-y-2">
          <p>
            {{ $t("cables.ui.item_summary", { name: item.name, count: item.quantity, price: item.purchasePrice }) }}
          </p>
          <p v-if="suggestion.evidence.length">
            {{
              suggestion.ambiguous
                ? $t("cables.ui.ambiguous_template")
                : suggestion.starter === "custom"
                  ? $t("cables.ui.hint_template")
                  : $t("cables.ui.possible_template", { name: optionLabel(suggestion.starter) })
            }}
            {{ suggestion.evidence.join(" / ") }}. {{ $t("cables.ui.check_ends") }}
          </p>
          <p>
            {{ item.quantity === 1 ? $t("cables.ui.profile_preserves") : $t("cables.ui.lot_preview") }}
          </p>
          <label class="cable-label"
            >{{ $t("cables.ui.template")
            }}<select v-model="template" class="cable-field">
              <option v-for="(_, name) in templates" :key="name" :value="name">{{ optionLabel(name) }}</option>
            </select></label
          >
        </div>
        <CableBatchForm
          v-if="(saved?.profile.kind ?? template) !== 'bulk_wire_spool' && !saved?.profile.configurations?.length"
          :item="item"
          :profile="saved?.profile"
          :template="template"
          @converted="rows => (adaptive ? emit('converted', rows) : refreshItemAndProfile())"
        />
        <div v-if="stale && !syncing" role="alert">
          {{ $t("cables.ui.load_details") }}
          <Button type="button" @click="observe(observedRevision)">{{ $t("global.retry") }}</Button>
        </div>
        <Button
          v-if="item.quantity === 1 && (!adaptive || canSetup)"
          :disabled="stale || syncing"
          type="button"
          variant="outline"
          class="border-foreground/70"
          @click="edit"
        >
          {{ saved ? $t("cables.ui.edit_profile") : $t("cables.ui.add_profile") }}
        </Button>
      </template>
    </template>
    <component
      :is="embedded ? 'div' : 'form'"
      v-else-if="ready && draft && catalog"
      data-cable-editor
      @submit.prevent="!embedded && save()"
    >
      <fieldset :disabled="busy">
        <label
          >Kind<select v-model="draft.kind">
            <option
              v-for="k in catalog.kinds"
              :key="k"
              :disabled="(k === 'bulk_wire_spool') !== (draft.kind === 'bulk_wire_spool')"
            >
              {{ k }}
            </option>
          </select></label
        >
        <template v-if="draft.kind !== 'bulk_wire_spool'">
          <details>
            <summary>Add a collection connector (owners)</summary>
            <label>Custom connector name<input v-model="custom.name" maxlength="200" /></label>
            <label>Compatibility requirements<input v-model="custom.requirements" maxlength="2048" /></label>
            <button type="button" :disabled="!custom.name.trim()" @click="defineConnector">
              Create collection connector
            </button>
          </details>
          <datalist id="cable-connectors">
            <option v-for="c in connectors" :key="c.key" :value="c.key">
              {{ c.label }} {{ c.aliases?.join(" ") }}
            </option>
          </datalist>
          <div class="grid gap-3 md:grid-cols-2">
            <fieldset v-for="e in draft.endpoints" :key="e.id" class="rounded border p-3">
              <legend>Endpoint {{ e.label }}</legend>
              <label>Label<input v-model="e.label" required /></label>
              <label
                >Connector · {{ describe(e.connector)
                }}<input
                  v-model="e.connector"
                  list="cable-connectors"
                  required
                  @change="['apple.watch', 'wireless.qi'].includes(e.connector) && (e.termination = 'contactless')"
              /></label>
              <p>{{ connectors.find(c => c.key === e.connector)?.requirements }}</p>
              <label
                >Termination<select v-model="e.termination" @change="e.termination !== 'captive' && (e.hostId = null)">
                  <option v-for="v in catalog.terminations" :key="v">{{ v }}</option>
                </select></label
              >
              <label
                >Role<select v-model="e.role">
                  <option v-for="v in catalog.roles" :key="v">{{ v }}</option>
                </select></label
              >
              <label>Subtype or keying<input v-model="e.subtype" /></label>
              <label>Observed details<input v-model="e.details" /></label>
              <label
                >Photo<select v-model="e.photoId">
                  <option :value="null">None</option>
                  <option
                    v-for="a in item.attachments?.filter(a => a.mimeType.startsWith('image/'))"
                    :key="a.id"
                    :value="a.id"
                  >
                    {{ a.title || a.path }}
                  </option>
                </select></label
              >
              <CableComponentPicker
                v-if="e.termination === 'captive'"
                v-model="e.hostId"
                :item-id="item.id"
                label="Host item"
                snapshot=""
                :required="false"
              />
              <button v-if="draft.endpoints.length > 2" type="button" @click="removeEnd(draft, e.id)">
                Remove endpoint and related paths
              </button>
            </fieldset>
          </div>
          <button type="button" @click="addEnd(draft)">Add endpoint</button>
          <fieldset v-for="c in draft.configurations" :key="c.id">
            <label>Configuration<input v-model="c.label" required /></label>
            <div v-for="(tip, n) in c.tips" :key="n">
              <label
                >Tip interface<select v-model="tip.interfaceId" required>
                  <option
                    v-for="e in draft.endpoints.filter(e => e.termination === 'tip_interface')"
                    :key="e.id"
                    :value="e.id"
                  >
                    {{ e.label }}
                  </option>
                </select></label
              >
              <CableComponentPicker
                :key="tip.interfaceId"
                v-model="tip.itemId"
                :item-id="item.id"
                label="Component"
                :snapshot="tip.snapshot"
                required
              />
              <button type="button" @click="c.tips.splice(n, 1)">Remove tip</button>
            </div>
            <button type="button" @click="c.tips.push({ interfaceId: '', snapshot: '' })">Add tip</button>
            <button type="button" @click="removeConfig(draft, c.id)">Remove configuration and related paths</button>
          </fieldset>
          <button type="button" @click="draft.configurations.push({ id: cableUUID(), label: '', tips: [] })">
            Add configuration
          </button>
          <fieldset v-for="(p, n) in draft.paths" :key="p.id" class="rounded border p-3">
            <legend>Path {{ n + 1 }}</legend>
            <label
              >From<select v-model="p.from">
                <option v-for="e in draft.endpoints" :key="e.id" :value="e.id">{{ e.label }}</option>
              </select></label
            >
            <label
              >To<select v-model="p.to">
                <option v-for="e in draft.endpoints" :key="e.id" :value="e.id">{{ e.label }}</option>
              </select></label
            >
            <label
              >Direction<select v-model="p.direction">
                <option v-for="v in ['unknown', 'forward', 'reverse', 'both']" :key="v">{{ v }}</option>
              </select></label
            >
            <label
              >Path type<select
                v-model="p.kind"
                @change="p.converter = p.kind === 'conversion' ? { details: '' } : null"
              >
                <option v-for="v in ['unknown', 'direct', 'conversion', 'contactless']" :key="v">{{ v }}</option>
              </select></label
            >
            <label
              >Configuration<select v-model="p.configurationId">
                <option :value="null">All</option>
                <option v-for="c in draft.configurations" :key="c.id" :value="c.id">{{ c.label }}</option>
              </select></label
            >
            <label
              >Protocols, comma separated<input
                :value="p.protocols?.join(', ')"
                @change="
                  p.protocols = ($event.target as HTMLInputElement).value
                    .split(',')
                    .map(s => s.trim())
                    .filter(Boolean)
                "
            /></label>
            <label>Mapping<input v-model="p.mapping" /></label>
            <label
              >Branch length (mm)<input
                type="number"
                min="1"
                :value="p.lengthMm"
                @input="p.lengthMm = Number(($event.target as HTMLInputElement).value) || null"
            /></label>
            <template v-if="p.converter">
              <label>Converter details<input v-model="p.converter.details" /></label>
              <label v-for="f in fields" :key="f"
                >{{ $t("detail_tabs." + f) }} ({{ f === "fuseMa" ? "mA" : "mV" }})<input
                  type="number"
                  min="0"
                  :value="p.converter[f]"
                  @input="
                    p.converter[f] =
                      ($event.target as HTMLInputElement).value === ''
                        ? null
                        : Number(($event.target as HTMLInputElement).value)
                  "
              /></label>
            </template>
            <div v-for="(ch, j) in p.channels" :key="j">
              <label>Signal<input v-model="ch.signal" required /></label>
              <label>Input role<input v-model="ch.inputRole" /></label>
              <label>Output role<input v-model="ch.outputRole" /></label>
              <label>Channel mapping<input v-model="ch.mapping" /></label>
              <button type="button" @click="p.channels.splice(j, 1)">Remove channel</button>
            </div>
            <button type="button" @click="p.channels.push({ signal: '', inputRole: '', outputRole: '', mapping: '' })">
              Add channel
            </button>
            <button type="button" @click="draft.paths.splice(n, 1)">Remove path</button>
          </fieldset>
          <button type="button" @click="draft.paths.push(pathBetween(draft.endpoints[0]!.id, draft.endpoints[1]!.id))">
            Add path
          </button>
        </template>
        <label
          >{{ draft.kind === "bulk_wire_spool" ? "Original spool length" : "Length"
          }}<input v-model.number="length" type="number" step="any" min="0" placeholder="Unknown"
        /></label>
        <label
          >Units<select v-model="unit">
            <option v-for="(_, u) in units" :key="u">{{ u }}</option>
          </select></label
        >
        <label
          >Length evidence<select v-model="draft.lengthEvidence">
            <option v-for="v in ['unknown', 'marked', 'measured', 'manufacturer', 'user_estimate']" :key="v">
              {{ v }}
            </option>
          </select></label
        >
        <label>Colors<input v-model="draft.colors" /></label>
        <label>Construction<input v-model="draft.construction" /></label>
        <label>Shielding<input v-model="draft.shielding" /></label>
        <label>Jacket<input v-model="draft.jacket" /></label>
        <label>Environment rating<input v-model="draft.environmentRating" /></label>
        <label><input v-model="draft.reserved" type="checkbox" /> Reserved</label>
        <template v-if="!embedded"
          ><button type="submit">Save cable profile</button>
          <button
            type="button"
            @click="
              draft = undefined;
              load();
            "
          >
            Cancel
          </button>
        </template>
      </fieldset>
    </component>
  </section>
</template>
<style scoped>
  [data-cable] {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  [data-cable] :deep(fieldset) {
    min-width: 0;
  }
  [data-cable-editor] :is(input:not([type="checkbox"]), select, button) {
    border: 1px solid hsl(var(--foreground) / 0.7);
    border-radius: 0.375rem;
    padding: 0.45rem 0.65rem;
    background: hsl(var(--background));
    max-width: 100%;
  }
  [data-cable-editor] label {
    display: flex;
    gap: 0.4rem;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    margin: 0.55rem 0;
  }
  [data-cable] fieldset {
    min-width: 0;
  }
  [data-cable-editor] button {
    margin: 0.4rem 0.4rem 0.4rem 0;
    cursor: pointer;
  }
  [data-cable-editor] button[type="submit"] {
    background: hsl(var(--primary));
    color: hsl(var(--primary-foreground));
  }
</style>
