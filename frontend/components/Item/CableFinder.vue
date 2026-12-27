<script setup lang="ts">
  import CableComponentPicker from "./CableComponentPicker.vue";
  import type {
    CableQuery,
    CablesCatalog,
    CablesSocket,
    CablesSuggestions,
    DevicePort,
  } from "~/lib/api/types/data-contracts";
  const props = defineProps<{ catalog: CablesCatalog; query: CableQuery }>();
  const api = useUserApi();
  const route = useRoute();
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
  const open = ref(false);
  let generation = 0;
  const connector = (key: string) => props.catalog.connectors.find(c => c.key === key)?.label ?? key;
  for (const side of keys) {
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
          message.value = "Could not load ports.";
          return;
        }
        ports[side] = res.data.ports.filter(p => !res.data.links.some(l => l.portId === p.id && !l.disconnectedAt));
        if (side === "source" && id === startDevice && ports[side].some(p => p.id === startPort))
          sockets.source.portId = startPort;
      }
    );
  }
  const startDevice = typeof route.query.sourceDevice === "string" ? route.query.sourceDevice : null;
  const startPort = typeof route.query.sourcePort === "string" ? route.query.sourcePort : null;
  if (startDevice && startPort) {
    open.value = true;
    deviceMode.source = true;
    sockets.source.deviceId = startDevice;
  }
  watch(
    [sockets, deviceMode, intermediates, input, output, () => props.query],
    () => {
      generation++;
      results.value = undefined;
      busy.value = false;
      message.value = "";
    },
    { deep: true }
  );
  async function find() {
    if (busy.value || missingPort.value) return;
    const ticket = ++generation;
    busy.value = true;
    message.value = "";
    results.value = undefined;
    const q = props.query;
    try {
      const res = await api.items.findCables({
        ...sockets,
        intermediates: intermediates.value,
        inputMv: input.value || null,
        outputMv: output.value || null,
        protocol: q.protocol,
        signals: q.signals ?? [],
        requirements: q.requirements ?? [],
        minimumMm: q.minimumMm ?? 0,
        includeUnknown: q.includeUnknown,
      });
      if (ticket !== generation) return;
      if (res.error) {
        message.value =
          res.status === 409 ? "A selected port is in use." : "Could not evaluate these ports and filters.";
        return;
      }
      results.value = res.data;
      if (!res.data.routes.length)
        message.value = "No available route meets these requirements. Check direction, connector fit and evidence.";
    } finally {
      if (ticket === generation) busy.value = false;
    }
  }
</script>
<template>
  <details class="rounded-lg border p-4" :open="open" @toggle="open = ($event.target as HTMLDetailsElement).open">
    <summary>Compatibility finder</summary>
    <form v-if="open" class="space-y-3" @submit.prevent="find">
      <p>
        Use available inventory with the minimum length, protocol, signals, evidence requirements and unknown setting
        from the library filters below. A match does not certify electrical safety.
      </p>
      <div class="grid gap-4 md:grid-cols-2">
        <fieldset v-for="side in keys" :key="side" class="grid gap-2">
          <legend class="font-semibold">{{ side === "source" ? "Source" : "Destination" }}</legend>
          <label><input v-model="deviceMode[side]" type="checkbox" /> Use a saved {{ side }} port</label>
          <template v-if="deviceMode[side]">
            <CableComponentPicker
              v-model="sockets[side].deviceId"
              item-id=""
              :label="side + ' device'"
              snapshot=""
              required
            />
            <label
              >{{ side }} port<select v-model="sockets[side].portId" required>
                <option :value="null">Choose an available port</option>
                <option v-for="p in ports[side]" :key="p.id" :value="p.id">
                  {{ p.label || "Unspecified" }} · {{ connector(p.connector) }} · {{ p.role }}
                </option>
              </select></label
            >
          </template>
          <template v-else>
            <label
              >{{ side }} connector<select v-model="sockets[side].connector">
                <option v-for="c in catalog.connectors" :key="c.key" :value="c.key">{{ c.label }}</option>
              </select></label
            >
            <label
              >{{ side }} termination<select v-model="sockets[side].termination">
                <option v-for="t in catalog.terminations" :key="t">{{ t }}</option>
              </select></label
            >
            <label>Keying or dimensions<input v-model.trim="sockets[side].subtype" /></label>
            <label
              >Polarity<select v-model="sockets[side].polarity">
                <option value="">Unknown</option>
                <option value="positive">Positive</option>
                <option value="negative">Negative</option>
              </select></label
            >
          </template>
        </fieldset>
      </div>
      <div class="flex flex-wrap items-end gap-2">
        <label
          >Additional items<select v-model.number="intermediates">
            <option :value="0">Single cable</option>
            <option :value="1">Up to two items</option>
            <option :value="2">Up to three items</option>
          </select></label
        >
        <label>Input (mV)<input v-model.number="input" type="number" min="1" /></label>
        <label>Output (mV)<input v-model.number="output" type="number" min="1" /></label>
        <button type="submit" :disabled="busy || missingPort">Find compatible cables</button>
      </div>
      <p role="status">{{ busy ? "Checking available paths…" : message }}</p>
      <p v-if="results?.truncated">Candidate limit reached. Some paths were not evaluated.</p>
      <section v-for="confidence in ['verified', 'claimed', 'unknown']" :key="confidence">
        <h3 v-if="results?.routes.some(r => r.confidence === confidence)" class="font-semibold">
          {{
            confidence === "verified"
              ? "Verified requirements"
              : confidence === "claimed"
                ? "Documented or claimed"
                : "Unknown or insufficient evidence"
          }}
        </h3>
        <article
          v-for="(result, i) in results?.routes.filter(r => r.confidence === confidence)"
          :key="i"
          class="my-2 rounded border p-3"
        >
          <ol class="list-inside list-decimal">
            <li v-for="leg in result.segments" :key="leg.id">
              <NuxtLink :to="'/item/' + leg.id" class="underline">{{ leg.name }}</NuxtLink> · {{ leg.from.label }} ({{
                connector(leg.from.connector)
              }}) → {{ leg.to.label }} ({{ connector(leg.to.connector) }}) ·
              {{ leg.lengthMm == null ? "Unknown length" : leg.lengthMm + " mm" }} ·
              {{ leg.location || "Location unknown" }}
              <span v-if="leg.configuration">
                · Configuration {{ leg.configuration.label }}
                <template v-for="tip in leg.configuration.tips" :key="tip.interfaceId">
                  <NuxtLink v-if="tip.itemId" :to="'/item/' + tip.itemId" class="underline">
                    · Required tip {{ tip.snapshot }}</NuxtLink
                  >
                </template></span
              >
            </li>
          </ol>
          <p>{{ result.reasons.join(" · ") }}</p>
        </article>
      </section>
    </form>
  </details>
</template>
