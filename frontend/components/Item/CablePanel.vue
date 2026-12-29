<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import FormSelect from "~/components/Form/Select.vue";
  import { Button } from "~/components/ui/button";
  import { Checkbox } from "~/components/ui/checkbox";
  import { proposeProfile } from "~/lib/cable-transfer";
  import { knownAmount } from "~/lib/money";
  import CableBatchForm from "./CableBatchForm.vue";
  import CableComponentPicker from "./CableComponentPicker.vue";
  import CableConnectorPicker from "./CableConnectorPicker.vue";
  import CablePorts from "./CablePorts.vue";
  import CableScan from "./CableScan.vue";
  import CableTests from "./CableTests.vue";
  import CableUnknownText from "./CableUnknownText.vue";
  import WireStock from "./WireStock.vue";
  import { cableHistoryMessage } from "~/lib/request-error";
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
  const { optionLabel, connectorLabel, length: displayLength } = useCableDisplay();
  const emit = defineEmits<{
    refresh: [];
    converted: [rows: { id: string; name: string }[]];
  }>();
  function refreshItemAndProfile() {
    emit("refresh");
    void load();
  }
  const money = useMoney();
  const props = defineProps<{
    item: EntityOut;
    embedded?: boolean;
    current?: CableDetail | null;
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
  const describe = (key: string) => connectorLabel(key, connectors.value);
  const requirements = (key: string) => connectors.value.find(c => c.key === key)?.requirements;
  const photos = computed(() => props.item.attachments?.filter(a => a.mimeType.startsWith("image/")) ?? []);
  const unitKeys = Object.keys(units) as (keyof typeof units)[];
  const templateKeys = Object.keys(templates) as (keyof typeof templates)[];
  const outline = "h-auto min-h-9 whitespace-normal border-foreground/70";
  const panelVisible = ref(false);
  const loading = ref(false);
  const route = useRoute();
  const router = useRouter();
  let initial = "";
  function command() {
    if (!draft.value || busy.value || !ready.value) return;
    return {
      profile: {
        ...draft.value,
        lengthMm: millimetres(length.value, unit.value),
      },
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
      // The parent already resolved Cable Library access for this item.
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
      showLoadFailure();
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
  // By item, because a tip in the draft can already hold another item than the saved one.
  const tipNames = computed(
    () => new Map(saved.value?.profile.configurations.flatMap(c => c.tips.map(tip => [tip.itemId, tip.snapshot])))
  );
  let draftRevision = 0;
  function edit() {
    if (stale.value || syncing.value) return;
    draftRevision = saved.value?.revision ?? 0;
    if (!props.embedded) {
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
        message.value = "Could not add the connector. Only an owner of the collection can add one.";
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
      const result = await api.items.saveCable(props.item.id, {
        profile,
        expectedRevision,
        requestKey: key,
      });
      if (result.error) {
        const history = cableHistoryMessage(result.data);
        message.value = history
          ? t(history)
          : result.status === 409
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
    <h2
      v-if="!portsOnly"
      :id="embedded ? undefined : 'cable-profile'"
      tabindex="-1"
      class="scroll-mt-24 text-lg font-semibold"
    >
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
            {{ saved.profile.endpoints.find(e => e.id === path.to)?.label }} ·
            {{ optionLabel(path.kind) }}
            {{ path.protocols?.join(", ") }}
          </p>
          <WireStock
            v-if="saved.profile.kind === 'bulk_wire_spool'"
            :revision="saved.revision"
            :item-id="item.id"
            :price-known="item.purchasePriceKnown || !!item.purchasePrice"
            @observed="observe"
            @changed="refreshItemAndProfile"
          />
          <CableTests :item="item" :detail="saved" :catalog="catalog" @observed="observe" @changed="observe" />
        </div>
        <div v-else class="space-y-2">
          <p>
            {{
              $t("cables.ui.item_summary", {
                name: item.name,
                count: item.quantity,
                price: money(knownAmount(item.purchasePrice, item.purchasePriceKnown)),
              })
            }}
          </p>
          <p v-if="suggestion.evidence.length">
            {{
              suggestion.ambiguous
                ? $t("cables.ui.ambiguous_template")
                : suggestion.starter === "custom"
                  ? $t("cables.ui.hint_template")
                  : $t("cables.ui.possible_template", {
                      name: optionLabel(suggestion.starter),
                    })
            }}
            {{ suggestion.evidence.join(" / ") }}.
            {{ $t("cables.ui.check_ends") }}
          </p>
          <p>
            {{ item.quantity === 1 ? $t("cables.ui.profile_preserves") : $t("cables.ui.lot_preview") }}
          </p>
          <label class="cable-label"
            >{{ $t("cables.ui.template") }}
            <FormSelect
              v-model="template"
              class="border-foreground/70"
              :options="
                templateKeys.map(name => ({
                  value: name,
                  label: optionLabel(name),
                }))
              "
          /></label>
        </div>
        <CableBatchForm
          v-if="(saved?.profile.kind ?? template) !== 'bulk_wire_spool' && !saved?.profile.configurations?.length"
          :item="item"
          :profile="saved?.profile"
          :template="template"
          @converted="rows => emit('converted', rows)"
        />
        <div v-if="stale && !syncing" role="alert">
          {{ $t("cables.ui.load_details") }}
          <Button type="button" @click="observe(observedRevision)">{{ $t("global.retry") }}</Button>
        </div>
        <Button
          v-if="item.quantity === 1 && canSetup"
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
      @submit.prevent="!embedded && save()"
    >
      <fieldset :disabled="busy" class="min-w-0 space-y-4">
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label class="cable-label"
            >{{ $t("cables.ui.kind") }}
            <FormSelect
              v-model="draft.kind"
              class="border-foreground/70"
              :options="
                catalog.kinds.map(kind => ({
                  value: kind,
                  label: optionLabel(kind),
                  disabled: (kind === 'bulk_wire_spool') !== (draft?.kind === 'bulk_wire_spool'),
                }))
              "
          /></label>
        </div>
        <template v-if="draft.kind !== 'bulk_wire_spool'">
          <div class="grid gap-3 lg:grid-cols-2">
            <fieldset v-for="e in draft.endpoints" :key="e.id" class="min-w-0 space-y-3 rounded-md border p-3">
              <legend class="px-1 font-semibold">Endpoint {{ e.label }}</legend>
              <div class="grid gap-3 sm:grid-cols-2">
                <label class="cable-label">Label<input v-model="e.label" class="cable-field" required /></label>
                <div class="min-w-0 space-y-1.5">
                  <label class="cable-label"
                    >Connector
                    <CableConnectorPicker
                      v-model="e.connector"
                      aria-required="true"
                      :connectors="connectors"
                      @change="key => ['apple.watch', 'wireless.qi'].includes(key) && (e.termination = 'contactless')"
                  /></label>
                  <p v-if="requirements(e.connector)" class="text-sm text-muted-foreground">
                    {{ requirements(e.connector) }}
                  </p>
                </div>
                <label class="cable-label"
                  >Termination
                  <FormSelect
                    v-model="e.termination"
                    class="border-foreground/70"
                    :options="
                      catalog.terminations.map(value => ({
                        value,
                        label: optionLabel(value),
                      }))
                    "
                    @change="e.termination !== 'captive' && (e.hostId = null)"
                /></label>
                <label class="cable-label"
                  >Role
                  <FormSelect
                    v-model="e.role"
                    class="border-foreground/70"
                    :options="
                      catalog.roles.map(value => ({
                        value,
                        label: optionLabel(value),
                      }))
                    "
                /></label>
                <label class="cable-label">Subtype or keying<input v-model="e.subtype" class="cable-field" /></label>
                <label class="cable-label">Observed details<input v-model="e.details" class="cable-field" /></label>
                <label class="cable-label"
                  >Photo
                  <FormSelect
                    v-model="e.photoId"
                    class="border-foreground/70"
                    :options="[
                      { value: null, label: 'None' },
                      ...photos.map(photo => ({
                        value: photo.id,
                        label: photo.title || photo.path,
                      })),
                    ]"
                /></label>
                <CableComponentPicker
                  v-if="e.termination === 'captive'"
                  v-model="e.hostId"
                  :item-id="item.id"
                  label="Host item"
                  snapshot=""
                  :required="false"
                />
              </div>
              <Button
                v-if="draft.endpoints.length > 2"
                type="button"
                variant="outline"
                :class="outline"
                @click="removeEnd(draft, e.id)"
              >
                Remove endpoint and related paths
              </Button>
            </fieldset>
          </div>
          <Button type="button" variant="outline" :class="outline" @click="addEnd(draft)">Add endpoint</Button>
          <details class="rounded-md border p-3">
            <summary class="cable-disclosure">
              {{ $t("cables.ui.custom_connector") }}
            </summary>
            <p class="mt-2 text-sm text-muted-foreground">
              {{ $t("cables.ui.custom_connector_help") }}
            </p>
            <div class="mt-3 grid gap-3 sm:grid-cols-2">
              <label class="cable-label"
                >Custom connector name<input v-model="custom.name" class="cable-field" maxlength="200"
              /></label>
              <label class="cable-label"
                >Compatibility requirements<input v-model="custom.requirements" class="cable-field" maxlength="2048"
              /></label>
            </div>
            <Button
              type="button"
              variant="outline"
              :class="[outline, 'mt-3']"
              :disabled="!custom.name.trim()"
              @click="defineConnector"
            >
              Add connector
            </Button>
          </details>
          <fieldset v-for="c in draft.configurations" :key="c.id" class="min-w-0 space-y-3 rounded-md border p-3">
            <legend class="px-1 font-semibold">Configuration {{ c.label }}</legend>
            <div class="grid gap-3 sm:grid-cols-2">
              <label class="cable-label"
                >Configuration name<input v-model="c.label" class="cable-field" required
              /></label>
            </div>
            <div v-for="(tip, n) in c.tips" :key="n" class="space-y-3 border-t pt-3">
              <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                <label class="cable-label"
                  >Tip interface
                  <FormSelect
                    v-model="tip.interfaceId"
                    required
                    class="border-foreground/70"
                    :options="
                      draft.endpoints
                        .filter(e => e.termination === 'tip_interface')
                        .map(e => ({ value: e.id, label: e.label }))
                    "
                /></label>
                <CableComponentPicker
                  :key="tip.interfaceId"
                  v-model="tip.itemId"
                  :item-id="item.id"
                  label="Component"
                  :snapshot="tipNames.get(tip.itemId) ?? ''"
                  required
                />
              </div>
              <Button type="button" variant="outline" :class="outline" @click="c.tips.splice(n, 1)">Remove tip</Button>
            </div>
            <div class="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                :class="outline"
                @click="c.tips.push({ interfaceId: '', snapshot: '' })"
                >Add tip</Button
              >
              <Button type="button" variant="outline" :class="outline" @click="removeConfig(draft, c.id)"
                >Remove configuration and related paths</Button
              >
            </div>
          </fieldset>
          <Button
            type="button"
            variant="outline"
            :class="outline"
            @click="
              draft.configurations.push({
                id: cableUUID(),
                label: '',
                tips: [],
              })
            "
          >
            Add configuration
          </Button>
          <fieldset v-for="(p, n) in draft.paths" :key="p.id" class="min-w-0 space-y-3 rounded-md border p-3">
            <legend class="px-1 font-semibold">Path {{ n + 1 }}</legend>
            <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <label class="cable-label"
                >From
                <FormSelect
                  v-model="p.from"
                  class="border-foreground/70"
                  :options="
                    draft.endpoints.map(e => ({
                      value: e.id,
                      label: e.label,
                    }))
                  "
              /></label>
              <label class="cable-label"
                >To
                <FormSelect
                  v-model="p.to"
                  class="border-foreground/70"
                  :options="
                    draft.endpoints.map(e => ({
                      value: e.id,
                      label: e.label,
                    }))
                  "
              /></label>
              <label class="cable-label"
                >Direction
                <FormSelect
                  v-model="p.direction"
                  class="border-foreground/70"
                  :options="
                    ['unknown', 'forward', 'reverse', 'both'].map(value => ({
                      value,
                      label: optionLabel(value),
                    }))
                  "
              /></label>
              <label class="cable-label"
                >Path type
                <FormSelect
                  v-model="p.kind"
                  class="border-foreground/70"
                  :options="
                    ['unknown', 'direct', 'conversion', 'contactless'].map(value => ({
                      value,
                      label: optionLabel(value),
                    }))
                  "
                  @change="p.converter = p.kind === 'conversion' ? { details: '' } : null"
              /></label>
              <label class="cable-label"
                >Configuration
                <FormSelect
                  v-model="p.configurationId"
                  class="border-foreground/70"
                  :options="[
                    { value: null, label: 'All' },
                    ...draft.configurations.map(c => ({
                      value: c.id,
                      label: c.label,
                    })),
                  ]"
              /></label>
              <label class="cable-label"
                >Protocols, comma separated<input
                  class="cable-field"
                  :value="p.protocols?.join(', ')"
                  @change="
                    p.protocols = ($event.target as HTMLInputElement).value
                      .split(',')
                      .map(s => s.trim())
                      .filter(Boolean)
                  "
              /></label>
              <label class="cable-label">Mapping<input v-model="p.mapping" class="cable-field" /></label>
              <label class="cable-label"
                >Branch length (mm)<input
                  class="cable-field"
                  type="number"
                  min="1"
                  :value="p.lengthMm"
                  @input="p.lengthMm = Number(($event.target as HTMLInputElement).value) || null"
              /></label>
              <template v-if="p.converter">
                <label class="cable-label"
                  >Converter details<input v-model="p.converter.details" class="cable-field"
                /></label>
                <label v-for="f in fields" :key="f" class="cable-label"
                  >{{ $t("detail_tabs." + f) }} ({{ f === "fuseMa" ? "mA" : "mV" }})<input
                    class="cable-field"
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
            </div>
            <div v-for="(ch, j) in p.channels" :key="j" class="space-y-3 border-t pt-3">
              <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                <label class="cable-label">Signal<input v-model="ch.signal" class="cable-field" required /></label>
                <label class="cable-label">Input role<input v-model="ch.inputRole" class="cable-field" /></label>
                <label class="cable-label">Output role<input v-model="ch.outputRole" class="cable-field" /></label>
                <label class="cable-label">Channel mapping<input v-model="ch.mapping" class="cable-field" /></label>
              </div>
              <Button type="button" variant="outline" :class="outline" @click="p.channels.splice(j, 1)"
                >Remove channel</Button
              >
            </div>
            <div class="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                :class="outline"
                @click="
                  p.channels.push({
                    signal: '',
                    inputRole: '',
                    outputRole: '',
                    mapping: '',
                  })
                "
              >
                Add channel
              </Button>
              <Button type="button" variant="outline" :class="outline" @click="draft.paths.splice(n, 1)"
                >Remove path</Button
              >
            </div>
          </fieldset>
          <Button
            type="button"
            variant="outline"
            :class="outline"
            @click="draft.paths.push(pathBetween(draft.endpoints[0]!.id, draft.endpoints[1]!.id))"
          >
            Add path
          </Button>
        </template>
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label class="cable-label"
            >{{ draft.kind === "bulk_wire_spool" ? "Original spool length" : "Length"
            }}<input v-model.number="length" class="cable-field" type="number" step="any" min="0" placeholder="Unknown"
          /></label>
          <label class="cable-label"
            >Units
            <FormSelect
              v-model="unit"
              class="border-foreground/70"
              :options="unitKeys.map(value => ({ value, label: value }))"
          /></label>
          <label class="cable-label"
            >Length evidence
            <FormSelect
              v-model="draft.lengthEvidence"
              class="border-foreground/70"
              :options="
                ['unknown', 'marked', 'measured', 'manufacturer', 'user_estimate'].map(value => ({
                  value,
                  label: optionLabel(value),
                }))
              "
          /></label>
          <label class="cable-label">Colors<input v-model="draft.colors" class="cable-field" /></label>
          <CableUnknownText v-model="draft.construction" label="Construction" />
          <CableUnknownText v-model="draft.shielding" label="Shielding" />
          <label class="cable-label">Jacket<input v-model="draft.jacket" class="cable-field" /></label>
          <label class="cable-label"
            >Environment rating<input v-model="draft.environmentRating" class="cable-field"
          /></label>
        </div>
        <label class="cable-label"><Checkbox v-model="draft.reserved" /> Reserved</label>
        <div v-if="!embedded" class="flex flex-wrap gap-2">
          <Button type="submit">Save cable profile</Button>
          <Button
            type="button"
            variant="outline"
            :class="outline"
            @click="
              draft = undefined;
              load();
            "
          >
            Cancel
          </Button>
        </div>
      </fieldset>
    </component>
  </section>
</template>
<style scoped>
  [data-cable] {
    min-width: 0;
    overflow-wrap: anywhere;
  }
</style>
