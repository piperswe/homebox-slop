<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import CableComponentPicker from "./CableComponentPicker.vue";
  import CableConnectorPicker from "./CableConnectorPicker.vue";
  import type {
    CableQuery,
    CablesCatalog,
    CablesSocket,
    CablesSuggestions,
    DevicePort,
  } from "~/lib/api/types/data-contracts";
  const { t } = useI18n();
  const { optionLabel, propertyLabel, connectorLabel, length } = useCableDisplay();
  const props = defineProps<{
    catalog: CablesCatalog;
    query: CableQuery;
    requiredItem?: { id: string; name: string };
    revision?: number;
    /** On a tab of its own, where there is nothing to fold away. */
    expanded?: boolean;
  }>();
  const api = useUserApi();
  const route = useRoute();
  const reasonKeys = new Map([
    ["Documented connector and path match", "connector_match"],
    ["Requested capabilities verified on each selected path", "verified_match"],
    ["Length unknown", "unknown_length"],
    ["Unknown connector", "unknown_connector"],
    ["Target device not specified", "target_unspecified"],
    ["Unconfirmed keyed geometry", "keying_unconfirmed"],
    ["Unknown termination", "unknown_termination"],
    ["Receiver fit not established", "receiver_fit"],
    ["Termination requires manual fit check", "manual_fit"],
    ["Module host acceptance unknown", "module_acceptance"],
    ["Dimensions or pinout unknown", "unknown_dimensions"],
    ["Polarity unknown", "unknown_polarity"],
    ["Cable polarity unknown", "unknown_cable_polarity"],
    ["No confirmed mating rule", "mating_rule"],
    ["Direction unknown", "unknown_direction"],
    ["Path type unknown", "unknown_path"],
    ["Coupling not documented", "undocumented_coupling"],
    ["Specify a module protocol", "module_protocol"],
    ["Protocol continuity unknown", "protocol_continuity"],
    ["Output voltage unknown", "unknown_voltage"],
    ["Converter limits or operating conditions unknown", "unknown_converter_limits"],
  ]);
  function reasonLabel(reason: string) {
    const key = reasonKeys.get(reason);
    return key ? t("cables.ui." + key) : propertyLabel(reason, props.catalog.properties);
  }
  const keys = ["source", "destination"] as const;
  type Side = (typeof keys)[number];
  const socket = (): CablesSocket => ({
    connector: "usb.c",
    termination: "receptacle",
    role: "unknown",
    subtype: "",
    polarity: "",
    deviceId: null,
    portId: null,
  });
  const sockets = reactive({ source: socket(), destination: socket() });
  const ports = reactive<Record<Side, DevicePort[]>>({ source: [], destination: [] });
  const deviceMode = reactive({ source: false, destination: false });
  const intermediates = ref(0);
  const input = ref<number | "">("");
  const output = ref<number | "">("");
  const results = ref<CablesSuggestions>();
  const busy = ref(false);
  const missingPort = computed(() =>
    keys.some(side => deviceMode[side] && !ports[side].some(port => port.id === sockets[side].portId))
  );
  const message = ref("");
  const open = ref(!!props.expanded);
  let generation = 0;
  const connector = (key: string) => connectorLabel(key, props.catalog.connectors);
  for (const side of keys) {
    let wanted: string | undefined;
    watch(
      () => deviceMode[side],
      enabled => {
        if (!enabled) sockets[side] = socket();
      }
    );
    watch(
      () => sockets[side].deviceId,
      async (id, _, onCleanup) => {
        let current = true;
        onCleanup(() => {
          current = false;
        });
        ports[side] = [];
        sockets[side].portId = null;
        if (!id) return;
        const res = await api.items.cableConnections(id);
        if (!current) return;
        if (res.error) {
          message.value = t("cables.ui.load_ports");
          return;
        }
        ports[side] = res.data.ports.filter(p => !res.data.links.some(l => l.portId === p.id && !l.disconnectedAt));
        choosePort();
      }
    );
    const choosePort = () => {
      if (wanted) sockets[side].portId = ports[side].some(p => p.id === wanted) ? wanted : null;
      wanted = undefined;
    };
    // A link can name a port, and Back can return to such a link.
    watch(
      [() => route.query[`${side}Device`], () => route.query[`${side}Port`]],
      ([device, port]) => {
        if (typeof device !== "string" || !device || typeof port !== "string" || !port) return;
        open.value = true;
        wanted = port;
        deviceMode[side] = true;
        if (sockets[side].deviceId === device && ports[side].length) choosePort();
        else sockets[side].deviceId = device;
      },
      { immediate: true }
    );
  }
  /** What is asked for beside the fields of this form. */
  const shared = computed(() => {
    const { protocol, signals, requirements, minimumMm, includeUnknown } = props.query;
    return {
      protocol,
      signals: signals ?? [],
      requirements: requirements ?? [],
      minimumMm: minimumMm ?? 0,
      includeUnknown,
    };
  });
  function outdate() {
    generation++;
    results.value = undefined;
    busy.value = false;
    message.value = "";
  }
  watch([sockets, deviceMode, intermediates, input, output, () => props.revision], outdate, { deep: true });
  // The list of cables can answer again with the same filters, which changes nothing here.
  watch(() => JSON.stringify(shared.value), outdate);
  /** The filters of the list of cables that count here too. */
  const used = computed(() => {
    const q = props.query;
    return [
      q.minimumMm && t("cables.ui.at_least", { length: length(q.minimumMm) }),
      q.protocol && `${t("cables.ui.protocol")}: ${q.protocol}`,
      q.signals?.length && `${t("cables.ui.signals")}: ${q.signals.join(", ")}`,
      ...(q.requirements ?? []).map(r => propertyLabel(r.property, props.catalog.properties)),
      q.includeUnknown && t("cables.ui.include_unknown"),
    ].filter(Boolean);
  });
  async function find() {
    if (busy.value || missingPort.value) return;
    const ticket = ++generation;
    busy.value = true;
    message.value = "";
    results.value = undefined;
    try {
      const res = await api.items.findCables({
        ...sockets,
        requiredItemId: props.requiredItem?.id,
        intermediates: intermediates.value,
        inputMv: input.value || null,
        outputMv: output.value || null,
        ...shared.value,
      });
      if (ticket !== generation) return;
      if (res.error) {
        message.value = res.status === 409 ? t("cables.ui.port_in_use") : t("cables.ui.evaluate_ports");
        return;
      }
      results.value = res.data;
      if (!res.data.routes.length) message.value = t("cables.ui.no_route");
    } finally {
      if (ticket === generation) busy.value = false;
    }
  }
  const cableDestination = useCableDestination();
</script>
<template>
  <component
    :is="expanded ? 'section' : 'details'"
    :class="expanded ? 'rounded-lg bg-card p-4 text-card-foreground shadow sm:p-5' : 'rounded border p-3'"
    :aria-label="expanded ? $t('cables.ui.finder') : undefined"
    :open="expanded ? undefined : open"
    @toggle="expanded || (open = ($event.target as HTMLDetailsElement).open)"
  >
    <summary v-if="!expanded" class="cable-disclosure">{{ $t("cables.ui.finder") }}</summary>
    <p v-if="requiredItem" class="mt-2">{{ $t("detail_tabs.require_item", { name: requiredItem.name }) }}</p>
    <form v-if="open" class="space-y-4" :class="{ 'mt-4 border-t pt-4': !expanded }" @submit.prevent="find">
      <p class="text-sm text-muted-foreground">
        {{ $t("cables.ui.finder_help") }}
      </p>
      <p v-if="expanded" class="text-sm" data-testid="finder-filters">
        {{
          used.length ? $t("cables.ui.finder_uses", { filters: used.join(" · ") }) : $t("cables.ui.finder_uses_none")
        }}
      </p>
      <div class="grid gap-4 md:grid-cols-2">
        <fieldset v-for="side in keys" :key="side" class="grid min-w-0 gap-2 rounded-md border p-3">
          <legend class="font-semibold">{{ $t("cables.ui." + side) }}</legend>
          <label class="cable-label"><Checkbox v-model="deviceMode[side]" /> {{ $t("cables.ui.saved_" + side) }}</label>
          <template v-if="deviceMode[side]">
            <CableComponentPicker
              v-model="sockets[side].deviceId"
              item-id=""
              :label="$t('cables.ui.' + side + '_device')"
              snapshot=""
              required
            />
            <label class="cable-label"
              >{{ $t("cables.ui." + side + "_port")
              }}<FormSelect
                v-model="sockets[side].portId"
                class="border-foreground/70"
                required
                :options="[
                  { value: null, label: $t('cables.ui.choose_port') },
                  ...ports[side].map(p => ({
                    value: p.id,
                    label: `${p.label || $t('cables.ui.unspecified')} · ${connector(p.connector)} · ${optionLabel(p.role)}`,
                  })),
                ]"
            /></label>
          </template>
          <template v-else>
            <label class="cable-label"
              >{{ $t("cables.ui." + side + "_connector")
              }}<CableConnectorPicker v-model="sockets[side].connector" :connectors="catalog.connectors"
            /></label>
            <label class="cable-label"
              >{{ $t("cables.ui." + side + "_termination")
              }}<FormSelect
                v-model="sockets[side].termination"
                class="border-foreground/70"
                :options="
                  catalog.terminations.map(termination => ({ value: termination, label: optionLabel(termination) }))
                "
            /></label>
            <label class="cable-label"
              >{{ $t("cables.ui.keying") }}<input v-model.trim="sockets[side].subtype" class="cable-field"
            /></label>
            <label class="cable-label"
              >{{ $t("cables.ui.polarity")
              }}<FormSelect
                v-model="sockets[side].polarity"
                class="border-foreground/70"
                :options="[
                  { value: '', label: optionLabel('unknown') },
                  { value: 'positive', label: optionLabel('positive') },
                  { value: 'negative', label: optionLabel('negative') },
                ]"
            /></label>
          </template>
        </fieldset>
      </div>
      <div class="grid items-end gap-2 sm:grid-cols-3 xl:grid-cols-[repeat(3,minmax(0,1fr))_auto]">
        <label class="cable-label"
          >{{ $t("cables.ui.additional")
          }}<FormSelect
            v-model="intermediates"
            class="border-foreground/70"
            :options="[
              { value: 0, label: $t('cables.ui.single_cable') },
              { value: 1, label: $t('cables.ui.two_items') },
              { value: 2, label: $t('cables.ui.three_items') },
            ]"
        /></label>
        <label class="cable-label"
          >{{ $t("cables.ui.input") }}<input v-model.number="input" class="cable-field" type="number" min="1"
        /></label>
        <label class="cable-label"
          >{{ $t("cables.ui.output") }}<input v-model.number="output" class="cable-field" type="number" min="1"
        /></label>
        <Button :variant="expanded ? 'default' : 'outline'" type="submit" :disabled="busy || missingPort">{{
          $t("cables.ui.find_compatible")
        }}</Button>
      </div>
      <p role="status">{{ busy ? $t("cables.ui.checking_paths") : message }}</p>
      <p v-if="results?.truncated">{{ $t("cables.ui.truncated") }}</p>
      <section v-for="confidence in ['verified', 'claimed', 'unknown']" :key="confidence">
        <h3 v-if="results?.routes.some(r => r.confidence === confidence)" class="font-semibold">
          {{ $t("cables.ui.confidence_" + confidence) }}
        </h3>
        <article
          v-for="(result, i) in results?.routes.filter(r => r.confidence === confidence)"
          :key="i"
          class="my-2 break-words rounded border p-3"
        >
          <ol class="list-inside list-decimal">
            <li v-for="leg in result.segments" :key="leg.id">
              <strong v-if="requiredItem?.id === leg.id">{{ $t("detail_tabs.this_item") }} · </strong>
              <NuxtLink :to="cableDestination(leg.id, 'compatibility')" class="underline">{{ leg.name }}</NuxtLink> ·
              {{ leg.from.label }} ({{ connector(leg.from.connector) }}) → {{ leg.to.label }} ({{
                connector(leg.to.connector)
              }}) · {{ length(leg.lengthMm) }} ·
              {{ leg.location || $t("cables.ui.no_location") }}
              <span v-if="leg.configuration">
                · {{ $t("cables.ui.configuration", { name: leg.configuration.label }) }}
                <template v-for="tip in leg.configuration.tips" :key="tip.interfaceId">
                  <NuxtLink v-if="tip.itemId" :to="cableDestination(tip.itemId, 'tip')" class="underline">
                    · {{ $t("cables.ui.required_tip") }} · {{ tip.snapshot }}</NuxtLink
                  >
                </template></span
              >
            </li>
          </ol>
          <p>{{ result.reasons.map(reasonLabel).join(" · ") }}</p>
        </article>
      </section>
    </form>
  </component>
</template>
