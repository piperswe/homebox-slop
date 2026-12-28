<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { Button } from "~/components/ui/button";
  import {
    GarageEnergyBasis,
    type EnergyEventView,
    type EnergyPage,
    type EnergySources,
    type EnergyUpdate,
  } from "~/lib/api/types/data-contracts";
  import { energyInstants, formatEnergyAmount } from "~/lib/garage-energy";

  const props = defineProps<{
    page: EnergyPage;
    stream: EnergyUpdate["stream"];
    current?: EnergyEventView;
    showStations: boolean;
    sourcesVersion: number;
  }>();
  const emit = defineEmits<{ saved: []; cancel: [] }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const fuel = computed(() => props.stream === "fuel");
  const initialStamp = props.current ? `${props.current.localDate}T${props.current.localTime}` : "";
  const stamp = ref(initialStamp);
  const candidate = ref("");
  const instants = computed(() =>
    props.current && stamp.value === initialStamp
      ? [props.current.at]
      : energyInstants(stamp.value, props.page.timeZone)
  );
  const at = computed(() => (instants.value.length === 1 ? instants.value[0] : candidate.value));
  const quantity = ref(props.current?.quantity ?? "");
  const unit = ref(props.current?.unit ?? (fuel.value ? (props.page.distanceUnit === "mi" ? "gal_us" : "L") : "kWh"));
  const energyType = ref(props.current?.energyType ?? (fuel.value ? "gasoline" : "electricity"));
  const basis = ref(props.current?.basis ?? (fuel.value ? GarageEnergyBasis.Dispensed : GarageEnergyBasis.Wall));
  const full = ref(props.current?.full ?? false);
  const endCharge = ref(props.current?.endCharge?.toString() ?? "");
  const gapBefore = ref(props.current?.gapBefore ?? false);
  const readingId = ref(props.current?.readingId ?? "");
  const expenseId = ref("");
  const priceMode = ref(props.current ? "retain" : "manual");
  const amount = ref("");
  const currency = ref(props.page.currency.toUpperCase());
  const station = ref(props.current?.station ?? "");
  const stationEdited = ref(false);
  const stationError = ref(false);
  const busy = ref(false);
  defineExpose({ busy });
  const fetching = ref(false);
  const sourceError = ref(false);
  const error = ref("");
  const sources = ref<EnergySources>();
  const canWrite = computed(
    () => props.page.canWrite && !readOnly.value && !!session.value && tenant.value === props.page.groupId
  );

  let optionsRequest: AbortController | undefined;
  let saveRequest: AbortController | undefined;
  let pending: { digest: string; key: string } | undefined;

  async function loadSources() {
    optionsRequest?.abort();
    sources.value = undefined;
    fetching.value = false;
    sourceError.value = false;
    if (!at.value || !canWrite.value) return;
    const ctl = new AbortController();
    optionsRequest = ctl;
    fetching.value = true;
    try {
      const result = await garageRequest(
        api.garage.energySources(props.page.groupId, props.page.entityId, props.stream, at.value, ctl.signal),
        ctl.signal
      );
      if (!result || !canWrite.value) return;
      if (result.error || result.data.groupId !== props.page.groupId || result.data.entityId !== props.page.entityId) {
        sourceError.value = true;
        return;
      }
      sources.value = result.data;
    } catch {
      if (!ctl.signal.aborted && canWrite.value) sourceError.value = true;
    } finally {
      if (optionsRequest === ctl) fetching.value = false;
    }
  }

  watch(
    stamp,
    () => {
      candidate.value = "";
      readingId.value = stamp.value === initialStamp ? (props.current?.readingId ?? "") : "";
      expenseId.value = "";
    },
    { flush: "sync" }
  );
  watch(
    candidate,
    () => {
      readingId.value = "";
      expenseId.value = "";
    },
    { flush: "sync" }
  );
  watch([at, tenant, session, readOnly, () => props.sourcesVersion], () => void loadSources(), {
    immediate: true,
    flush: "sync",
  });
  watch(
    [() => props.showStations, canWrite],
    async ([show, writable], _previous, onCleanup) => {
      stationError.value = false;
      if (!show || !writable || !props.current || stationEdited.value || props.current.station) return;
      const ctl = new AbortController();
      onCleanup(() => ctl.abort());
      try {
        const result = await garageRequest(
          api.garage.energyEvent(props.page.groupId, props.page.entityId, props.current.id, show, ctl.signal),
          ctl.signal
        );
        if (!result || !props.showStations || !canWrite.value || stationEdited.value) return;
        if (result.error || result.data.id !== props.current?.id) stationError.value = true;
        else station.value = result.data.station ?? "";
      } catch {
        if (!ctl.signal.aborted && !stationEdited.value) stationError.value = true;
      }
    },
    { immediate: true }
  );
  onScopeDispose(() => {
    optionsRequest?.abort();
    saveRequest?.abort();
  });

  function priceText(value?: string | null, code?: string) {
    return value == null || !code ? t("garage.energy.unknown_price") : formatEnergyAmount(value, code, locale.value);
  }

  async function save() {
    if (!canWrite.value || busy.value || !at.value) return;
    if (priceMode.value === "existing" && !expenseId.value) return;
    const update: Omit<EnergyUpdate, "requestKey"> = {
      at: at.value,
      stream: props.stream,
      energyType: energyType.value,
      quantity: inputUsageDecimal(quantity.value, locale.value),
      unit: unit.value,
      basis: basis.value,
      full: full.value,
      gapBefore: gapBefore.value,
      expectedRevision: props.current?.revision ?? 0,
      readingId: readingId.value || null,
      ...(priceMode.value === "existing" && { expenseId: expenseId.value }),
      ...(priceMode.value === "manual" &&
        amount.value.trim() && {
          price: { amount: inputUsageDecimal(amount.value, locale.value), currency: currency.value.trim() },
        }),
      ...(!fuel.value && endCharge.value && { endCharge: Number(endCharge.value) }),
      ...(stationEdited.value && { station: station.value }),
    };
    const digest = JSON.stringify(update);
    if (pending?.digest !== digest) pending = { digest, key: crypto.randomUUID() };
    const ctl = new AbortController();
    saveRequest = ctl;
    busy.value = true;
    error.value = "";
    try {
      const result = await garageRequest(
        api.garage.saveEnergy(
          props.page.groupId,
          props.page.entityId,
          props.current?.id,
          { ...update, requestKey: pending.key },
          ctl.signal
        ),
        ctl.signal
      );
      if (!result || !canWrite.value) return;
      if (result.error) {
        error.value = (result.data as { error?: string })?.error || t("garage.energy.save_error");
        return;
      }
      emit("saved");
    } catch {
      if (!ctl.signal.aborted && canWrite.value) error.value = t("garage.energy.save_error");
    } finally {
      if (saveRequest === ctl) busy.value = false;
    }
  }
</script>

<template>
  <form class="space-y-3 rounded-md border p-3" @submit.prevent="save">
    <h3 class="font-semibold">
      {{ $t(current ? "garage.energy.edit" : fuel ? "garage.energy.new_fuel" : "garage.energy.new_charge") }}
    </h3>
    <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
      <label class="grid gap-1 text-sm">
        {{ $t("garage.energy.at", { zone: page.timeZone }) }}
        <input
          v-model="stamp"
          class="min-w-0 rounded-md border bg-background p-2"
          type="datetime-local"
          step="1"
          required
        />
      </label>
      <label v-if="instants.length > 1" class="grid gap-1 text-sm">
        {{ $t("garage.energy.ambiguous_time") }}
        <select v-model="candidate" class="rounded-md border bg-background p-2" required>
          <option value="">{{ $t("global.select") }}</option>
          <option v-for="instant in instants" :key="instant" :value="instant">{{ instant }}</option>
        </select>
      </label>
      <p v-if="stamp && !instants.length" role="alert">{{ $t("garage.energy.invalid_time") }}</p>
      <label class="grid gap-1 text-sm">
        {{ $t("garage.energy.quantity") }}
        <input
          v-model="quantity"
          class="rounded-md border bg-background p-2"
          inputmode="decimal"
          maxlength="19"
          required
        />
      </label>
      <label v-if="fuel" class="grid gap-1 text-sm">
        {{ $t("garage.energy.unit") }}
        <select v-model="unit" class="rounded-md border bg-background p-2">
          <option v-for="key in ['L', 'gal_us', 'gal_imp']" :key="key" :value="key">
            {{ $t(`garage.energy.units.${key}`) }}
          </option>
        </select>
      </label>
      <p v-else class="self-end pb-2 text-sm">{{ $t("garage.energy.units.kWh") }}</p>
      <label v-if="fuel" class="grid gap-1 text-sm">
        {{ $t("garage.energy.fuel_type") }}
        <select v-model="energyType" class="rounded-md border bg-background p-2">
          <option v-for="key in ['gasoline', 'diesel', 'ethanol', 'lpg', 'other']" :key="key" :value="key">
            {{ $t(`garage.energy.types.${key}`) }}
          </option>
        </select>
      </label>
      <label v-else class="grid gap-1 text-sm">
        {{ $t("garage.energy.basis") }}
        <select v-model="basis" class="rounded-md border bg-background p-2">
          <option value="wall">{{ $t("garage.energy.wall") }}</option>
          <option value="battery">{{ $t("garage.energy.battery") }}</option>
        </select>
      </label>
      <label class="flex items-center gap-2 text-sm">
        <input v-model="full" type="checkbox" @change="endCharge = ''" />
        {{ $t(fuel ? "garage.energy.full_tank" : "garage.energy.full_battery") }}
      </label>
      <label v-if="!fuel && !full" class="grid gap-1 text-sm">
        {{ $t("garage.energy.end_charge") }}
        <input
          v-model="endCharge"
          class="rounded-md border bg-background p-2"
          inputmode="numeric"
          type="number"
          min="1"
          max="99"
        />
      </label>
      <label class="flex items-center gap-2 text-sm">
        <input v-model="gapBefore" type="checkbox" />
        {{ $t("garage.energy.gap_before") }}
      </label>
      <label v-if="showStations || !current" class="grid gap-1 text-sm">
        {{ $t("garage.energy.station") }}
        <input
          v-model="station"
          class="rounded-md border bg-background p-2"
          maxlength="160"
          autocomplete="off"
          @input="stationEdited = true"
        />
        <span v-if="stationError && !stationEdited" role="status">{{ $t("garage.energy.station_load_error") }}</span>
      </label>
      <label class="grid gap-1 text-sm">
        {{ $t("garage.energy.reading") }}
        <select v-model="readingId" class="min-w-0 rounded-md border bg-background p-2">
          <option value="">{{ $t("garage.energy.no_reading") }}</option>
          <option
            v-if="
              stamp === initialStamp &&
              current?.readingId &&
              !sources?.readings.some(row => row.id === current?.readingId)
            "
            :value="current.readingId"
          >
            {{ $t("garage.energy.current_reading") }}
          </option>
          <option v-for="reading in sources?.readings" :key="reading.id" :value="reading.id">
            {{ reading.meter }} · {{ reading.quantity }} {{ reading.unit }} · {{ reading.localTime || reading.order }}
          </option>
        </select>
      </label>
      <label class="grid gap-1 text-sm">
        {{ $t("garage.energy.expense") }}
        <select v-model="priceMode" class="rounded-md border bg-background p-2">
          <option v-if="current" value="retain">{{ $t("garage.energy.retain_expense") }}</option>
          <option v-else value="manual">{{ $t("garage.energy.manual_expense") }}</option>
          <option value="existing">{{ $t("garage.energy.link_expense") }}</option>
        </select>
      </label>
      <template v-if="priceMode === 'manual'">
        <label class="grid gap-1 text-sm">
          {{ $t("garage.energy.price") }}
          <input v-model="amount" class="rounded-md border bg-background p-2" inputmode="decimal" maxlength="22" />
        </label>
        <label class="grid gap-1 text-sm">
          {{ $t("garage.energy.currency") }}
          <input v-model="currency" class="rounded-md border bg-background p-2" maxlength="10" />
        </label>
      </template>
      <label v-else-if="priceMode === 'existing'" class="grid gap-1 text-sm">
        {{ $t("garage.energy.matching_expense") }}
        <select v-model="expenseId" class="min-w-0 rounded-md border bg-background p-2" required>
          <option value="">{{ $t("garage.energy.choose_expense") }}</option>
          <option v-for="expense in sources?.expenses" :key="expense.id" :value="expense.id">
            {{ priceText(expense.amount, expense.currency) }} · {{ expense.id.slice(0, 8) }}
          </option>
        </select>
      </label>
    </fieldset>
    <p v-if="fetching" role="status" class="text-sm">{{ $t("global.loading") }}</p>
    <p v-if="sources?.limited" role="status" class="text-sm">{{ $t("garage.energy.sources_limited") }}</p>
    <p v-if="sourceError" role="alert" class="text-sm">{{ $t("garage.energy.sources_error") }}</p>
    <p v-if="error" role="alert" class="text-sm">{{ error }}</p>
    <div class="flex flex-wrap gap-2">
      <Button type="submit" :disabled="!canWrite || !at || busy">{{ $t("global.save") }}</Button>
      <Button type="button" variant="outline" :disabled="busy" @click="$emit('cancel')">{{
        $t("global.cancel")
      }}</Button>
    </div>
  </form>
</template>
