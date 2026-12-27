<script setup lang="ts">
  import type {
    CableConnections,
    CablesCatalog,
    DevicePort,
    ConnectionCommand,
    CableDetail,
  } from "~/lib/api/types/data-contracts";
  import { cableUUID } from "~/lib/cable-profile";
  import CableComponentPicker from "./CableComponentPicker.vue";
  const props = defineProps<{ itemId: string; catalog: CablesCatalog }>();
  const api = useUserApi();
  const data = ref<CableConnections>();
  const draft = ref<DevicePort>();
  const target = ref<DevicePort>();
  const cable = ref<string | null>(null);
  const detail = ref<CableDetail>();
  const endpoint = ref("");
  const configuration = ref("");
  const notes = ref("");
  const message = ref("");
  const busy = ref(false);
  const open = ref(false);
  let ticket = 0;
  watch(cable, async id => {
    const n = ++ticket;
    detail.value = undefined;
    endpoint.value = "";
    configuration.value = "";
    if (!id) return;
    const res = await api.items.cableProfile(id);
    if (n !== ticket) return;
    if (res.error || !res.data.profile.endpoints.length) {
      message.value = "Select an item with finished cable endpoints.";
      return;
    }
    detail.value = res.data;
    message.value = "";
  });
  async function toggle(e: Event) {
    open.value = (e.target as HTMLDetailsElement).open;
    if (!open.value) return;
    const res = await api.items.cableConnections(props.itemId);
    if (res.error) message.value = "Could not load connections.";
    else data.value = res.data;
  }
  function edit(port?: DevicePort) {
    target.value = undefined;
    draft.value = port
      ? structuredClone(toRaw(port))
      : {
          id: cableUUID(),
          label: "",
          connector: "unknown",
          termination: "receptacle",
          role: "unknown",
          details: "",
          claims: [],
          position: "",
          subtype: "",
          revision: 0,
        };
  }
  function connect(port: DevicePort) {
    draft.value = undefined;
    target.value = port;
    cable.value = null;
    notes.value = "";
  }
  let previous = "",
    key = "";
  async function send(command: Partial<ConnectionCommand> & { action: string }) {
    if (busy.value) return;
    const raw = JSON.stringify(command);
    if (previous !== raw) {
      previous = raw;
      key = cableUUID();
    }
    busy.value = true;
    message.value = "";
    try {
      const result = await api.items.changeConnection(props.itemId, {
        requestKey: key,
        expectedRevision: 0,
        notes: "",
        ...command,
      });
      if (result.error) {
        message.value =
          result.status === 409
            ? "Port, endpoint or tip unavailable. Reopen connections to refresh."
            : "Could not save this change.";
        return;
      }
      data.value = result.data;
      draft.value = undefined;
      target.value = undefined;
      previous = "";
      message.value = "Connections updated.";
    } finally {
      busy.value = false;
    }
  }
  const limits = [
    { property: "power.voltage", label: "Maximum voltage", unit: "mV" },
    { property: "power.current", label: "Maximum current", unit: "mA" },
    { property: "power.rating", label: "Rated power", unit: "mW" },
    { property: "usb.rate", label: "Maximum USB data rate", unit: "bit/s" },
    { property: "ethernet.link", label: "Maximum Ethernet link rate", unit: "bit/s" },
  ];
  function setLimit(property: string, unit: string, value: string) {
    if (!draft.value) return;
    const claims = draft.value.claims ?? [];
    const others = claims.filter(o => o.property !== property);
    if (value)
      others.push({
        property,
        unit,
        source: "user",
        status: "supported",
        outcome: "not_attempted",
        notes: "",
        members: [],
        numberValue: Number(value),
      });
    draft.value.claims = others;
  }
  function setPolarity(value: string) {
    if (!draft.value) return;
    draft.value.claims = (draft.value.claims ?? []).filter(c => c.property !== "power.polarity");
    if (value)
      draft.value.claims.push({
        source: "user",
        property: "power.polarity",
        status: "supported",
        outcome: "not_attempted",
        notes: "",
        members: [],
        unit: "",
        keyValue: value,
      });
  }
  function finderQuery(port: DevicePort) {
    return ["device", "sink", "input", "power_input"].includes(port.role)
      ? { destinationPort: port.id, destinationDevice: props.itemId }
      : { sourcePort: port.id, sourceDevice: props.itemId };
  }
  const hasHistory = (id: string) => data.value?.links.some(l => l.portId === id);
  const occupied = (id: string) => data.value?.links.some(l => l.portId === id && !l.disconnectedAt);
</script>
<template>
  <details class="my-2 rounded border p-3" @toggle="toggle">
    <summary>Device ports and connections</summary>
    <p role="status">{{ message }}</p>
    <div v-if="open && data" class="space-y-2">
      <div v-for="p in data.ports" :key="p.id" class="flex flex-wrap items-center gap-2">
        <strong>{{ p.label || "Unspecified port" }}</strong> {{ p.connector }} · {{ p.termination }} · {{ p.role }}
        {{ p.position }}
        <span v-if="occupied(p.id)">In use</span>
        <template v-else>
          <button type="button" @click="connect(p)">Connect cable</button>
          <button type="button" @click="edit(p)">Edit port</button>
          <NuxtLink class="underline" :to="{ path: '/cables', query: finderQuery(p) }">Find a cable</NuxtLink>
        </template>
      </div>
      <button type="button" @click="edit()">Add port</button>
      <form v-if="draft" @submit.prevent="send({ action: 'save_port', port: draft })">
        <fieldset :disabled="busy" class="grid gap-2 sm:grid-cols-2">
          <label>Port label<input v-model.trim="draft.label" maxlength="255" placeholder="Unspecified port" /></label>
          <label
            >Port connector<select v-model="draft.connector">
              <option v-for="c in catalog.connectors" :key="c.key" :value="c.key">{{ c.label }}</option>
            </select></label
          >
          <label
            >Port termination<select v-model="draft.termination">
              <option v-for="v in catalog.terminations" :key="v">{{ v }}</option>
            </select></label
          >
          <label
            >Port role<select v-model="draft.role">
              <option v-for="v in catalog.roles" :key="v">{{ v }}</option>
            </select></label
          >
          <label>Position<input v-model.trim="draft.position" maxlength="255" /></label>
          <label>Keying or dimensions<input v-model.trim="draft.subtype" maxlength="255" /></label>
          <label>Port details<input v-model.trim="draft.details" maxlength="2048" /></label>
          <label
            >Documented polarity<select
              :value="draft.claims?.find(c => c.property === 'power.polarity')?.keyValue ?? ''"
              @change="setPolarity(($event.target as HTMLSelectElement).value)"
            >
              <option value="">Unknown</option>
              <option value="positive">Positive</option>
              <option value="negative">Negative</option>
            </select></label
          >
          <fieldset>
            <legend>Documented limits</legend>
            <p>Leave unknown limits blank. Port ratings can exclude routes but cannot verify a cable.</p>
            <label v-for="limit in limits" :key="limit.property">
              {{ limit.label }} ({{ limit.unit }})
              <input
                type="number"
                min="1"
                step="1"
                max="9007199254740991"
                :value="draft.claims?.find(o => o.property === limit.property)?.numberValue ?? ''"
                @input="setLimit(limit.property, limit.unit, ($event.target as HTMLInputElement).value)"
              />
            </label>
          </fieldset>
          <button type="submit">Save port</button>
          <p v-if="hasHistory(draft.id)">
            This port is kept for connection history. You can edit it or reconnect a cable.
          </p>
          <button v-else-if="draft.revision" type="button" @click="send({ action: 'delete_port', port: draft })">
            Remove unused port
          </button>
          <button type="button" @click="draft = undefined">Cancel</button>
        </fieldset>
      </form>
      <form
        v-if="target"
        @submit.prevent="
          send({
            action: 'connect',
            portId: target.id,
            endpointId: endpoint,
            expectedRevision: target.revision,
            configurationId: configuration || null,
            notes,
          })
        "
      >
        <fieldset :disabled="busy" class="grid gap-2 sm:grid-cols-2">
          <legend>Record an existing connection to {{ target.label || target.connector }}</legend>
          <CableComponentPicker v-model="cable" :item-id="itemId" label="Cable item" snapshot="" required />
          <label v-if="detail"
            >Connected endpoint<select v-model="endpoint" required>
              <option value="">Choose end</option>
              <option v-for="end in detail.profile.endpoints" :key="end.id" :value="end.id">
                {{ end.label }} · {{ end.connector }}
              </option>
            </select></label
          >
          <label v-if="detail?.profile.configurations?.length"
            >Installed configuration<select v-model="configuration" required>
              <option value="">Choose configuration</option>
              <option v-for="c in detail.profile.configurations" :key="c.id" :value="c.id">{{ c.label }}</option>
            </select></label
          >
          <label>Connection notes<input v-model="notes" maxlength="2048" /></label>
          <button type="submit" :disabled="!endpoint">Record connection</button>
          <button type="button" @click="target = undefined">Cancel</button>
        </fieldset>
      </form>
      <div v-for="link in data.links" :key="link.id">
        <p>{{ link.snapshot }} · {{ new Date(link.connectedAt).toLocaleString() }}</p>
        <span v-if="link.disconnectedAt">Disconnected {{ new Date(link.disconnectedAt).toLocaleString() }}</span>
        <button
          v-else
          type="button"
          :disabled="busy"
          @click="send({ action: 'disconnect', linkId: link.id, expectedRevision: link.revision })"
        >
          Disconnect
        </button>
      </div>
    </div>
  </details>
</template>
