<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Button } from "~/components/ui/button";
  import { useI18n } from "vue-i18n";
  import type {
    CableConnections,
    CablesCatalog,
    DevicePort,
    ConnectionCommand,
    CableDetail,
  } from "~/lib/api/types/data-contracts";
  import { cableUUID } from "~/lib/cable-profile";
  import CableComponentPicker from "./CableComponentPicker.vue";
  import CableConnectorPicker from "./CableConnectorPicker.vue";
  const { t } = useI18n();
  const { optionLabel, connectorLabel } = useCableDisplay();
  const emit = defineEmits<{ changed: [] }>();
  const props = defineProps<{ itemId: string; readonly?: boolean; catalog: CablesCatalog }>();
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
    if (res.error) message.value = t("cables.ui.load_connections");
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
      emit("changed");
      draft.value = undefined;
      target.value = undefined;
      previous = "";
      message.value = "Connections saved.";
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
    <summary class="cable-disclosure">{{ $t("cables.ui.ports") }}</summary>
    <p role="status">{{ message }}</p>
    <div v-if="open && data" class="space-y-2">
      <div v-for="p in data.ports" :key="p.id" class="flex flex-wrap items-center gap-2">
        <strong>{{ p.label || $t("cables.ui.unspecified_port") }}</strong>
        {{ connectorLabel(p.connector, catalog.connectors) }} · {{ optionLabel(p.termination) }} ·
        {{ optionLabel(p.role) }}
        {{ p.position }}
        <span v-if="occupied(p.id)">{{ $t("cables.ui.in_use") }}</span>
        <template v-else>
          <Button
            v-if="!readonly"
            type="button"
            variant="outline"
            class="h-auto min-h-9 whitespace-normal border-foreground/70"
            @click="connect(p)"
            >{{ $t("cables.ui.connect") }}</Button
          >
          <Button
            v-if="!readonly"
            type="button"
            variant="outline"
            class="h-auto min-h-9 whitespace-normal border-foreground/70"
            @click="edit(p)"
            >{{ $t("cables.ui.edit_port") }}</Button
          >
          <NuxtLink class="underline" :to="{ path: '/cables', query: { tab: 'finder', ...finderQuery(p) } }">{{
            $t("cables.ui.find_cable")
          }}</NuxtLink>
        </template>
      </div>
      <Button
        v-if="!readonly"
        type="button"
        variant="outline"
        class="h-auto min-h-9 whitespace-normal border-foreground/70"
        @click="edit()"
        >{{ $t("cables.ui.add_port") }}</Button
      >
      <form v-if="draft && !readonly" @submit.prevent="send({ action: 'save_port', port: draft })">
        <fieldset :disabled="busy" class="mt-2 grid gap-x-4 gap-y-3 sm:grid-cols-2">
          <label class="cable-label"
            >Port label<input
              v-model.trim="draft.label"
              class="cable-field"
              maxlength="255"
              placeholder="Unspecified port"
          /></label>
          <label class="cable-label"
            >Port connector<CableConnectorPicker v-model="draft.connector" :connectors="catalog.connectors"
          /></label>
          <label class="cable-label"
            >Port termination<FormSelect
              v-model="draft.termination"
              class="border-foreground/70"
              :options="catalog.terminations.map(v => ({ value: v, label: optionLabel(v) }))"
          /></label>
          <label class="cable-label"
            >Port role<FormSelect
              v-model="draft.role"
              class="border-foreground/70"
              :options="catalog.roles.map(v => ({ value: v, label: optionLabel(v) }))"
          /></label>
          <label class="cable-label"
            >Position<input v-model.trim="draft.position" class="cable-field" maxlength="255"
          /></label>
          <label class="cable-label"
            >Keying or dimensions<input v-model.trim="draft.subtype" class="cable-field" maxlength="255"
          /></label>
          <label class="cable-label"
            >Port details<input v-model.trim="draft.details" class="cable-field" maxlength="2048"
          /></label>
          <label class="cable-label"
            >Documented polarity<FormSelect
              class="border-foreground/70"
              :model-value="draft.claims?.find(c => c.property === 'power.polarity')?.keyValue ?? ''"
              :options="[
                { value: '', label: 'Unknown' },
                { value: 'positive', label: 'Positive' },
                { value: 'negative', label: 'Negative' },
              ]"
              @update:model-value="setPolarity($event)"
          /></label>
          <fieldset class="grid gap-3 sm:col-span-full sm:grid-cols-2 lg:grid-cols-3">
            <legend class="font-medium">Documented limits</legend>
            <p class="col-span-full text-sm text-muted-foreground">
              Leave unknown limits blank. Port ratings can exclude routes but cannot verify a cable.
            </p>
            <label v-for="limit in limits" :key="limit.property" class="cable-label">
              {{ limit.label }} ({{ limit.unit }})
              <input
                class="cable-field"
                type="number"
                min="1"
                step="1"
                max="9007199254740991"
                :value="draft.claims?.find(o => o.property === limit.property)?.numberValue ?? ''"
                @input="setLimit(limit.property, limit.unit, ($event.target as HTMLInputElement).value)"
              />
            </label>
          </fieldset>
          <p v-if="hasHistory(draft.id)" class="col-span-full text-sm text-muted-foreground">
            This port is kept for connection history. You can edit it or reconnect a cable.
          </p>
          <div class="col-span-full flex flex-wrap gap-2">
            <Button type="submit">Save port</Button>
            <Button
              v-if="draft.revision && !hasHistory(draft.id)"
              type="button"
              variant="destructive-outline"
              class="h-auto min-h-9 whitespace-normal border-foreground/70"
              @click="send({ action: 'delete_port', port: draft })"
            >
              Remove unused port
            </Button>
            <Button
              type="button"
              variant="outline"
              class="h-auto min-h-9 whitespace-normal border-foreground/70"
              @click="draft = undefined"
              >Cancel</Button
            >
          </div>
        </fieldset>
      </form>
      <form
        v-if="target && !readonly"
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
        <fieldset :disabled="busy" class="mt-2 grid gap-x-4 gap-y-3 sm:grid-cols-2">
          <legend>
            Record an existing connection to {{ target.label || connectorLabel(target.connector, catalog.connectors) }}
          </legend>
          <CableComponentPicker v-model="cable" :item-id="itemId" label="Cable item" snapshot="" required />
          <label v-if="detail" class="cable-label"
            >Connected endpoint<FormSelect
              v-model="endpoint"
              class="border-foreground/70"
              required
              :options="[
                { value: '', label: 'Choose end' },
                ...detail.profile.endpoints.map(end => ({
                  value: end.id,
                  label: `${end.label} · ${connectorLabel(end.connector, catalog.connectors)}`,
                })),
              ]"
          /></label>
          <label v-if="detail?.profile.configurations?.length" class="cable-label"
            >Installed configuration<FormSelect
              v-model="configuration"
              class="border-foreground/70"
              required
              :options="[
                { value: '', label: 'Choose configuration' },
                ...detail.profile.configurations.map(c => ({ value: c.id, label: c.label })),
              ]"
          /></label>
          <label class="cable-label"
            >Connection notes<input v-model="notes" class="cable-field" maxlength="2048"
          /></label>
          <div class="col-span-full flex flex-wrap gap-2">
            <Button type="submit" :disabled="!endpoint">Record connection</Button>
            <Button
              type="button"
              variant="outline"
              class="h-auto min-h-9 whitespace-normal border-foreground/70"
              @click="target = undefined"
              >Cancel</Button
            >
          </div>
        </fieldset>
      </form>
      <div v-for="link in data.links" :key="link.id">
        <p>{{ link.snapshot }} · {{ fmtDate(link.connectedAt, "human", "datetime") }}</p>
        <span v-if="link.disconnectedAt">{{
          $t("cables.ui.disconnected", { date: fmtDate(link.disconnectedAt, "human", "datetime") })
        }}</span>
        <Button
          v-else-if="!readonly"
          type="button"
          variant="outline"
          class="h-auto min-h-9 whitespace-normal border-foreground/70"
          :disabled="busy"
          @click="send({ action: 'disconnect', linkId: link.id, expectedRevision: link.revision })"
        >
          {{ $t("cables.ui.disconnect") }}
        </Button>
      </div>
    </div>
  </details>
</template>
