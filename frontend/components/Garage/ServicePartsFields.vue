<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import FitmentReadings from "~/components/Garage/FitmentReadings.vue";
  import {
    GarageInstallationActionKind as FitAction,
    type EntitySummary,
    type InstallationView,
    type ServicePartAction,
  } from "~/lib/api/types/data-contracts";
  import type { ServiceLineDraft } from "~/lib/garage-service";

  const props = defineProps<{ tenant: string; itemId: string; day: string; allowFit: boolean; current: boolean }>();
  const line = defineModel<ServiceLineDraft>({ required: true });
  const { t } = useI18n();
  const api = useUserApi();
  const query = ref("");
  const items = ref<EntitySummary[]>([]);
  const installed = ref<InstallationView[]>([]);
  const expanded = ref(!!line.value.stock?.length || !!line.value.partActions?.length);
  const rememberedParts = new Map<string, EntitySummary>();
  const loading = ref(false);
  const historyLoaded = ref(false);
  const historyFailed = ref(false);
  const inventoryFailed = ref(false);
  const historyRetry = ref(0);
  const inventoryRetry = ref(0);

  const existingParts = computed(() => items.value.filter(item => item.quantity === 1 && item.id !== props.itemId));
  const roleHistory = computed(() => installed.value.filter(item => (item.roleId ?? "") === line.value.roleId));
  const targets = computed(() =>
    roleHistory.value.filter(
      row => props.day && String(row.start.date) <= props.day && (!row.end || String(row.end.date) >= props.day)
    )
  );
  const selectedTarget = computed(() => line.value.physicalTarget?.installationId ?? "");
  const unavailableTarget = computed(
    () => !!selectedTarget.value && !targets.value.some(row => row.id === selectedTarget.value)
  );

  function removals(action: ServicePartAction) {
    return roleHistory.value.filter(row => {
      if (row.end || !props.day) return false;
      const start = String(row.start.date);
      return (
        start < props.day ||
        (start === props.day &&
          row.start.order < action.order &&
          (!row.start.time || !action.time || row.start.time <= action.time))
      );
    });
  }

  const removalUnavailable = (action: ServicePartAction) =>
    action.kind === FitAction.RemovePart &&
    !!action.installationId &&
    historyLoaded.value &&
    !removals(action).some(row => row.id === action.installationId);

  watchEffect(
    () => {
      line.value.partSelectionInvalid =
        line.value.partActions?.some(
          action =>
            removalUnavailable(action) ||
            (action.kind === FitAction.RemovePart && (!action.installationId || historyFailed.value)) ||
            (action.kind === FitAction.FitPart && !action.newPart && !action.partId)
        ) ?? false;
    },
    { flush: "sync" }
  );

  function fitOptions(action: ServicePartAction) {
    const id = action.partId;
    if (!id || existingParts.value.some(item => item.id === id)) return existingParts.value;
    return [rememberedParts.get(id) ?? { id, name: id }, ...existingParts.value];
  }

  function partChanged(action: ServicePartAction) {
    const selectedPart = existingParts.value.find(item => item.id === action.partId);
    if (selectedPart) rememberedParts.set(selectedPart.id, selectedPart);
    if (action.partId === action.adapterId || props.itemId === action.adapterId) action.adapterId = undefined;
  }

  watch(
    [query, expanded, () => props.current, () => props.itemId, () => props.tenant, inventoryRetry],
    async ([text, open, allowed, item, tenant], previous, cleanup) => {
      loading.value = false;
      inventoryFailed.value = false;
      if (item !== previous?.[3] || tenant !== previous?.[4]) {
        items.value = [];
        rememberedParts.clear();
      }
      if (!open || !allowed) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      loading.value = true;
      try {
        const inventory = await garageRequest(
          api.items.getAll({ q: text, pageSize: 40, isLocation: false, live: 1 }, tenant, controller.signal),
          controller.signal
        );
        if (!inventory || controller.signal.aborted || !props.current) return;
        inventoryFailed.value = inventory.error || !!inventory.fromCache;
        if (!inventoryFailed.value) {
          items.value = inventory.data.items.filter(option => !option.archived);
          for (const action of line.value.partActions ?? []) {
            const selectedPart = items.value.find(option => option.id === action.partId);
            if (selectedPart) rememberedParts.set(selectedPart.id, selectedPart);
          }
        }
      } catch {
        if (!controller.signal.aborted && props.current) inventoryFailed.value = true;
      } finally {
        if (!controller.signal.aborted) loading.value = false;
      }
    },
    { immediate: true, flush: "sync" }
  );

  watch(
    [expanded, () => props.current, () => props.itemId, () => props.tenant, () => props.allowFit, historyRetry],
    async ([open, allowed, item, tenant, allowFit], previous, cleanup) => {
      if (item !== previous?.[2] || tenant !== previous?.[3] || !allowed || !allowFit) {
        installed.value = [];
        historyLoaded.value = false;
        historyFailed.value = false;
      }
      if (!open || !allowed || !allowFit) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      historyFailed.value = false;
      const matches: InstallationView[] = [];
      try {
        let cursor: string | null | undefined;
        do {
          const page = await garageRequest(
            api.garage.installations(tenant, item, cursor, controller.signal),
            controller.signal
          );
          if (!page || controller.signal.aborted) return;
          if (page.error || page.fromCache) {
            historyFailed.value = true;
            return;
          }
          matches.push(...page.data.installations.filter(row => row.hostId === item && !row.voided));
          cursor = page.data.nextCursor;
        } while (cursor);
        installed.value = matches;
        historyLoaded.value = true;
      } catch {
        if (!controller.signal.aborted) historyFailed.value = true;
      }
    },
    { immediate: true, flush: "sync" }
  );

  function addStock() {
    (line.value.stock ??= []).push({ itemId: "", quantity: "1", existingPurchase: false });
  }

  function addPart() {
    (line.value.partActions ??= []).push({
      kind: FitAction.FitPart,
      order: 1,
      time: "",
      readings: [],
      expectedRevision: 0,
    });
  }

  function chooseRemoval(index: number, id: string) {
    const action = line.value.partActions?.[index];
    if (!action) return;
    const selection = removals(action).find(item => item.id === id);
    action.installationId = selection?.id;
    action.partId = selection?.partId;
    action.expectedRevision = selection?.revision ?? 0;
  }

  function chooseTarget(id: string) {
    const selection = targets.value.find(item => item.id === id);
    line.value.physicalTarget = selection ? { partId: selection.partId, installationId: selection.id } : undefined;
  }

  function changeAction(index: number, type: string) {
    const action = line.value.partActions?.[index];
    if (!action) return;
    action.kind = type === "remove" ? FitAction.RemovePart : FitAction.FitPart;
    action.newPart = type === "create" ? { name: "", manufacturer: "", modelNumber: "", serialNumber: "" } : undefined;
    action.partId = undefined;
    action.adapterId = undefined;
    action.installationId = undefined;
    action.expectedRevision = 0;
  }
</script>

<template>
  <details
    :open="expanded"
    class="space-y-3 rounded border p-3"
    @toggle="expanded = ($event.target as HTMLDetailsElement).open"
  >
    <summary class="cursor-pointer text-sm font-medium">{{ t("garage_parts.parts_and_supplies") }}</summary>
    <label class="grid gap-1 text-sm">
      {{ t("garage_parts.find_inventory") }}
      <input v-model="query" class="rounded-md border bg-background px-3 py-2" />
    </label>
    <p v-if="loading" role="status" class="text-sm text-muted-foreground">{{ t("service_log.loading") }}</p>
    <div v-if="inventoryFailed" class="flex flex-wrap items-center gap-2">
      <p role="alert">{{ t("garage_parts.inventory_load_failed") }}</p>
      <Button type="button" size="sm" variant="outline" @click="inventoryRetry++">{{ t("global.retry") }}</Button>
    </div>
    <div v-if="historyFailed" class="flex flex-wrap items-center gap-2">
      <p role="alert">{{ t("garage_parts.history_load_failed") }}</p>
      <Button type="button" size="sm" variant="outline" @click="historyRetry++">{{ t("global.retry") }}</Button>
    </div>
    <label v-if="allowFit && (targets.length || line.physicalTarget)" class="grid gap-1 text-sm"
      >{{ t("garage_parts.service_target") }}
      <select
        :value="selectedTarget"
        :disabled="!!line.savedId && !!line.physicalTarget"
        class="rounded-md border bg-background p-2"
        @change="chooseTarget(($event.target as HTMLSelectElement).value)"
      >
        <option value="">{{ t("service_log.choose") }}</option>
        <option v-if="unavailableTarget" :value="selectedTarget" disabled>
          {{ installed.find(row => row.id === selectedTarget)?.partName ?? line.physicalTarget?.partId }}
        </option>
        <option v-for="item in targets" :key="item.id" :value="item.id">{{ item.partName }}</option>
      </select>
      <span v-if="historyLoaded && unavailableTarget" class="text-destructive">{{
        t("garage_parts.target_outside_visit")
      }}</span>
    </label>
    <div v-for="(stock, index) in line.stock" :key="index" class="grid gap-2 rounded border p-2 sm:grid-cols-2">
      <label class="grid gap-1 text-sm"
        >{{ t("garage_parts.supply") }}
        <select v-model="stock.itemId" class="rounded-md border bg-background p-2" required>
          <option value="">{{ t("service_log.choose") }}</option>
          <option v-if="stock.itemId && !items.some(item => item.id === stock.itemId)" :value="stock.itemId">
            {{ stock.itemId }}
          </option>
          <option v-for="item in items" :key="item.id" :value="item.id">{{ item.name }} ({{ item.quantity }})</option>
        </select>
      </label>
      <label class="grid gap-1 text-sm"
        >{{ t("garage_parts.quantity_used") }}
        <input v-model="stock.quantity" class="rounded-md border bg-background p-2" inputmode="decimal" required />
      </label>
      <label class="flex items-center gap-2 text-sm"
        ><input v-model="stock.existingPurchase" type="checkbox" />{{ t("garage_parts.existing_purchase") }}</label
      >
      <Button type="button" size="sm" variant="ghost" @click="line.stock?.splice(index, 1)">{{
        t("garage_parts.clear_supply")
      }}</Button>
    </div>
    <div v-for="(action, index) in line.partActions" :key="index" class="grid gap-2 rounded border p-2 sm:grid-cols-2">
      <label class="grid gap-1 text-sm"
        >{{ t("garage_parts.action") }}
        <select
          :value="action.newPart ? 'create' : action.kind"
          class="rounded-md border bg-background p-2"
          @change="changeAction(index, ($event.target as HTMLSelectElement).value)"
        >
          <option value="fit">{{ t("garage_parts.fit_existing") }}</option>
          <option value="create">{{ t("garage_parts.create_and_fit") }}</option>
          <option value="remove">{{ t("garage_parts.remove_part") }}</option>
        </select>
      </label>
      <label v-if="action.newPart" class="grid gap-1 text-sm"
        >{{ t("garage_parts.part_name") }}
        <input v-model="action.newPart.name" class="rounded-md border bg-background p-2" maxlength="255" required />
      </label>
      <label v-else-if="action.kind === 'fit'" class="grid gap-1 text-sm"
        >{{ t("garage_parts.part") }}
        <select
          v-model="action.partId"
          class="rounded-md border bg-background p-2"
          required
          @change="partChanged(action)"
        >
          <option value="">{{ t("service_log.choose") }}</option>
          <option v-for="item in fitOptions(action)" :key="item.id" :value="item.id">{{ item.name }}</option>
        </select>
      </label>
      <label v-else class="grid gap-1 text-sm"
        >{{ t("garage_parts.part") }}
        <select
          :value="action.installationId"
          class="rounded-md border bg-background p-2"
          required
          @change="chooseRemoval(index, ($event.target as HTMLSelectElement).value)"
        >
          <option value="">{{ t("service_log.choose") }}</option>
          <option
            v-if="action.installationId && !removals(action).some(item => item.id === action.installationId)"
            :value="action.installationId"
          >
            {{ installed.find(row => row.id === action.installationId)?.partName ?? action.installationId }}
          </option>
          <option v-for="item in removals(action)" :key="item.id" :value="item.id">{{ item.partName }}</option>
        </select>
        <span v-if="removalUnavailable(action)" role="alert" class="text-destructive">
          {{ t("garage_parts.target_outside_visit") }}
        </span>
      </label>
      <label v-if="action.kind === FitAction.FitPart" class="grid gap-1 text-sm">
        {{ t("garage_parts.adapter") }}
        <select v-model="action.adapterId" class="rounded-md border bg-background p-2">
          <option :value="undefined">{{ t("service_log.choose") }}</option>
          <option
            v-if="action.adapterId && !existingParts.some(row => row.id === action.adapterId)"
            :value="action.adapterId"
          >
            {{ action.adapterId }}
          </option>
          <option v-for="item in existingParts.filter(row => row.id !== action.partId)" :key="item.id" :value="item.id">
            {{ item.name }}
          </option>
        </select>
      </label>
      <label class="grid gap-1 text-sm"
        >{{ t("garage_parts.event_order") }}
        <input
          v-model.number="action.order"
          type="number"
          min="1"
          max="1000000"
          class="rounded-md border bg-background p-2"
          required
        />
      </label>
      <label class="grid gap-1 text-sm">
        {{ t("garage_parts.time") }}
        <input v-model="action.time" type="time" class="rounded-md border bg-background p-2" />
      </label>
      <FitmentReadings
        v-if="current && day && action.readings"
        v-model="action.readings"
        :tenant="tenant"
        :host-id="itemId"
        :day="day"
        :time="action.time"
        :label="t(action.kind === FitAction.FitPart ? 'garage_parts.fit_readings' : 'garage_parts.remove_readings')"
      />
      <Button type="button" size="sm" variant="ghost" @click="line.partActions?.splice(index, 1)">{{
        t("garage_parts.clear_action")
      }}</Button>
    </div>
    <div class="flex flex-wrap gap-2">
      <Button type="button" size="sm" variant="outline" @click="addStock">{{ t("garage_parts.add_supply") }}</Button>
      <Button v-if="allowFit" type="button" size="sm" variant="outline" @click="addPart">{{
        t("garage_parts.add_action")
      }}</Button>
    </div>
  </details>
</template>
