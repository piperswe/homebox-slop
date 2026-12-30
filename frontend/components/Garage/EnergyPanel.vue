<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import EnergyForm from "~/components/Garage/EnergyForm.vue";
  import {
    GarageEnergyStream,
    type EnergyEventView,
    type EnergyPage,
    type GarageEnergyInterval,
  } from "~/lib/api/types/data-contracts";
  import type { QueryValue } from "~/lib/api/base/urls";
  import { formatEnergyDecimal, roundEnergyRate } from "~/lib/garage-energy";
  import { focusForm } from "~/lib/focus-form";

  const props = defineProps<{
    itemId: string;
    /** The stops and sessions are in a list elsewhere on the page. */
    hideEvents?: boolean;
    /** What this vehicle uses. The other kind is shown only when it was recorded. */
    streams?: string[];
  }>();
  const emit = defineEmits<{ changed: [] }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const { tenant, session, readOnly } = useGarageContext();
  const page = ref<EnergyPage>();
  const loading = ref(false);
  const error = ref("");
  const from = ref("");
  const through = ref("");
  const stream = ref("");
  const showStations = ref(false);
  const display = ref("");
  const editing = ref<EnergyEventView>();
  const editStream = ref<GarageEnergyStream>();
  const sourcesVersion = ref(0);
  const emptyPeriod = { from: "", through: "", stream: "" };
  const requestedPeriod = shallowRef(emptyPeriod);
  const observedStreams = ref<string[]>([]);
  const appliedPeriod = shallowRef(emptyPeriod);
  const form = ref<InstanceType<typeof EnergyForm>>();
  const removing = ref(false);
  let failedPeriod: typeof emptyPeriod | undefined;
  let request: AbortController | undefined;

  function close() {
    editing.value = undefined;
    editStream.value = undefined;
  }

  async function load(cursor?: string, period = cursor ? appliedPeriod.value : requestedPeriod.value) {
    request?.abort();
    error.value = "";
    failedPeriod = undefined;
    loading.value = false;
    if (!tenant.value || !session.value || readOnly.value) return true;
    const ctl = new AbortController();
    const gid = tenant.value;
    const id = props.itemId;
    request = ctl;
    loading.value = true;
    const filters: Record<string, QueryValue> = { ...period };
    if (showStations.value) filters.includeStations = true;
    if (cursor) filters.cursor = cursor;
    const current = () => !ctl.signal.aborted && gid === tenant.value && id === props.itemId;
    try {
      const result = await garageRequest(api.garage.energy(gid, id, filters, ctl.signal), ctl.signal);
      if (!result || !current()) return;
      if (result.error || result.data.groupId !== gid || result.data.entityId !== id) {
        failedPeriod = period;
        error.value = t("garage.energy.load_error");
        return false;
      }
      if (cursor && page.value) result.data.events = [...page.value.events, ...result.data.events];
      observedStreams.value = [
        ...new Set([...observedStreams.value, ...result.data.events.map(entry => entry.stream)]),
      ];
      page.value = result.data;
      appliedPeriod.value = period;
    } catch {
      if (current()) {
        failedPeriod = period;
        error.value = t("garage.energy.load_error");
        return false;
      }
    } finally {
      if (request === ctl) loading.value = false;
    }
  }

  function applyPeriod() {
    requestedPeriod.value = { from: from.value, through: through.value, stream: stream.value };
    return load();
  }

  function retry() {
    return load(undefined, failedPeriod);
  }

  function refresh() {
    if (editStream.value) sourcesVersion.value++;
    return load();
  }

  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      page.value = undefined;
      close();
      from.value = "";
      through.value = "";
      stream.value = "";
      observedStreams.value = [];
      appliedPeriod.value = emptyPeriod;
      requestedPeriod.value = emptyPeriod;
      failedPeriod = undefined;
      removing.value = false;
      showStations.value = false;
      display.value = "";
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  watch(showStations, () => void load(), { flush: "sync" });
  onPageRefresh(async () => {
    if (editStream.value || removing.value) return;
    if ((await refresh()) === false) throw new Error(t("garage.energy.load_error"));
  });
  onScopeDispose(() => request?.abort());
  function filterStream(value: string) {
    if (
      stream.value === value &&
      requestedPeriod.value.stream === value &&
      !from.value &&
      !through.value &&
      !requestedPeriod.value.from &&
      !requestedPeriod.value.through
    )
      return;
    stream.value = value;
    from.value = "";
    through.value = "";
    void applyPeriod();
  }
  defineExpose({
    refresh,
    edit,
    canEdit: computed(() => !!page.value?.canWrite && !editStream.value && !removing.value),
    page,
    loading,
    failed: computed(() => !!error.value),
    filterStream,
    appliedPeriod,
    observedStreams,
    showStations,
    older: () => page.value?.nextCursor && load(page.value.nextCursor),
  });

  const displayUnit = computed(() => display.value || (page.value?.distanceUnit === "mi" ? "mi" : "km"));
  const costDistance = computed(() => (displayUnit.value === "km" ? "km" : "mi"));

  function efficiency(interval: GarageEnergyInterval) {
    const number = (value: string) => formatEnergyDecimal(value, locale.value);
    if (interval.mpgUs && interval.mpgImperial && interval.litersPer100Km) {
      if (displayUnit.value === "mi") return t("garage.energy.us_mpg", { value: number(interval.mpgUs) });
      if (displayUnit.value === "imp") return t("garage.energy.imp_mpg", { value: number(interval.mpgImperial) });
      return t("garage.energy.liters_100_km", { value: number(interval.litersPer100Km) });
    }
    if (interval.kWhPer100Km && interval.kWhPer100Mi && interval.basis) {
      const value = number(displayUnit.value === "km" ? interval.kWhPer100Km : interval.kWhPer100Mi);
      return t("garage.energy.kwh_per_distance", {
        value,
        basis: t(`garage.energy.${interval.basis}`),
        unit: costDistance.value,
      });
    }
    return "";
  }

  async function edit(record: EnergyEventView) {
    if (editStream.value || removing.value || form.value?.busy) return;
    editing.value = record;
    editStream.value = record.stream;
    await nextTick();
    focusForm(form.value?.$el);
  }

  const trends = computed(() =>
    (page.value?.trends ?? []).filter(
      trend =>
        !props.streams?.length ||
        props.streams.includes(trend.stream) ||
        trend.intervals.length ||
        trend.costs.length ||
        trend.missingPriceCount
    )
  );

  async function saved() {
    close();
    emit("changed");
    await load();
  }

  async function remove(record: EnergyEventView) {
    if (
      !page.value?.canWrite ||
      readOnly.value ||
      removing.value ||
      form.value?.busy ||
      (editStream.value && editing.value?.id !== record.id)
    )
      return;
    const gid = page.value.groupId;
    const id = props.itemId;
    const currentSession = session.value;
    const current = () =>
      tenant.value === gid && session.value === currentSession && props.itemId === id && !readOnly.value;
    removing.value = true;
    try {
      const answer = await confirm.open({
        title: t("garage.energy.remove"),
        message: t("garage.energy.remove_confirm"),
        tone: "destructive",
      });
      if (answer.isCanceled || !current() || form.value?.busy) return;
      const result = await api.garage.deleteEnergy(gid, id, record.id, record.revision, crypto.randomUUID());
      if (!current()) return;
      if (result.error) error.value = t("garage.energy.save_error");
      else {
        if (editing.value?.id === record.id) close();
        emit("changed");
        await refresh();
      }
    } catch {
      if (current()) error.value = t("garage.energy.save_error");
    } finally {
      if (current()) removing.value = false;
    }
  }
</script>

<template>
  <section class="space-y-4 rounded-lg border bg-card p-4 sm:p-5">
    <h2 class="text-lg font-semibold">{{ $t("garage.energy.title") }}</h2>
    <p v-if="readOnly" role="status">{{ $t("garage.offline") }}</p>
    <p v-if="loading" role="status">{{ $t("global.loading") }}</p>
    <div v-if="error" role="alert" class="flex flex-wrap items-center gap-2">
      <p>{{ error }}</p>
      <Button variant="outline" @click="retry()">{{ $t("garage.retry") }}</Button>
    </div>
    <template v-if="page">
      <form class="flex flex-wrap items-end gap-2" @submit.prevent="applyPeriod">
        <label class="grid gap-1 text-sm">
          {{ $t("garage.energy.stream") }}
          <FormSelect
            v-model="stream"
            :options="[
              { value: '', label: $t('garage.energy.both') },
              { value: 'fuel', label: $t('garage.energy.fuel') },
              { value: 'charging', label: $t('garage.energy.charging') },
            ]"
          />
        </label>
        <label class="grid gap-1 text-sm">
          {{ $t("garage.energy.from") }}
          <input v-model="from" class="form-field" type="date" :max="through || undefined" />
        </label>
        <label class="grid gap-1 text-sm">
          {{ $t("garage.energy.through") }}
          <input v-model="through" class="form-field" type="date" :min="from || undefined" />
        </label>
        <Button type="submit" variant="outline" class="h-10">{{ $t("garage.energy.filter") }}</Button>
      </form>
      <div class="flex flex-wrap items-end gap-3">
        <label class="grid gap-1 text-sm">
          {{ $t("garage.energy.display") }}
          <FormSelect
            v-model="display"
            :options="[
              { value: '', label: $t('garage.energy.vehicle_units') },
              { value: 'mi', label: $t('garage.energy.us') },
              { value: 'imp', label: $t('garage.energy.imperial') },
              { value: 'km', label: $t('garage.energy.metric') },
            ]"
          />
        </label>
        <label class="flex min-h-9 items-center gap-2 text-sm coarse:min-h-11">
          <Checkbox v-model="showStations" />
          {{ $t("garage.energy.show_stations") }}
        </label>
      </div>
      <div v-if="page.canWrite && !editStream" class="flex flex-wrap gap-2">
        <Button variant="outline" :disabled="removing || !!editStream" @click="editStream = GarageEnergyStream.Fuel">{{
          $t("garage.energy.new_fuel")
        }}</Button>
        <Button
          variant="outline"
          :disabled="removing || !!editStream"
          @click="editStream = GarageEnergyStream.Charging"
          >{{ $t("garage.energy.new_charge") }}</Button
        >
      </div>
      <EnergyForm
        v-if="page.canWrite && editStream"
        ref="form"
        :key="editing?.id ?? editStream"
        :page="page"
        :stream="editStream"
        :current="editing"
        :show-stations="showStations"
        :sources-version="sourcesVersion"
        @cancel="close"
        @saved="saved"
      />
      <p v-if="page.mixedTravel" class="text-sm text-muted-foreground">{{ $t("garage.energy.mixed_travel") }}</p>
      <p v-if="page.trendLimited" role="status" class="text-sm text-muted-foreground">
        {{ $t("garage.energy.trend_limited") }}
      </p>
      <div v-for="trend in trends" :key="trend.stream" class="space-y-2">
        <h3 class="font-semibold">{{ $t(`garage.energy.${trend.stream}`) }}</h3>
        <p v-if="trend.contextEstimated" class="text-sm text-muted-foreground">
          {{ $t("garage.energy.charge_context") }}
        </p>
        <ul v-if="trend.costs.length" class="flex flex-wrap gap-2 text-sm" :aria-label="$t('garage.energy.spending')">
          <li v-for="cost in trend.costs" :key="cost.currency" class="rounded-md border px-2 py-1">
            {{ $t("garage.energy.spent", { cost: fmtMoney(cost.total, cost.currency) }) }}
          </li>
        </ul>
        <p v-if="trend.missingPriceCount" class="text-sm text-muted-foreground">
          {{ $t("garage.energy.missing_prices", { count: trend.missingPriceCount }) }}
        </p>
        <!-- Beyond the limit nothing was calculated, which says nothing about the stops. -->
        <p v-if="!trend.intervals.length && !page.trendLimited" class="text-sm text-muted-foreground">
          {{ $t(`garage.energy.no_consumption.${trend.stream}`) }}
        </p>
        <ol v-if="trend.intervals.length" class="divide-y rounded-md border">
          <li v-for="(interval, index) in trend.intervals" :key="index" class="space-y-1 p-2 text-sm">
            <p class="font-medium">{{ fmtDateRange(interval.startDay, interval.endDay) }}</p>
            <p v-if="interval.gap" class="text-muted-foreground">{{ $t(`garage.energy.gaps.${interval.gap}`) }}</p>
            <p v-if="efficiency(interval)">{{ efficiency(interval) }}</p>
            <p v-if="interval.usageEstimated" class="text-muted-foreground">
              {{ $t("garage.energy.estimated_charge") }}
            </p>
            <template v-for="cost in interval.costs" :key="cost.currency">
              <p v-if="costDistance === 'km' ? cost.perKm : cost.perMile">
                {{
                  $t("garage.energy.cost_rate", {
                    cost: fmtMoney(
                      roundEnergyRate((costDistance === "km" ? cost.perKm : cost.perMile)!),
                      cost.currency
                    ),
                    unit: costDistance,
                  })
                }}
              </p>
            </template>
            <p v-if="interval.missingPriceCount" class="text-muted-foreground">
              {{ $t("garage.energy.missing_prices", { count: interval.missingPriceCount }) }}
            </p>
          </li>
        </ol>
        <p v-if="trend.earlierIntervals" class="text-sm text-muted-foreground">
          {{ $t("garage.energy.earlier_intervals", { count: trend.earlierIntervals }) }}
        </p>
      </div>
      <div v-if="!hideEvents" class="space-y-2">
        <h3 class="font-semibold">{{ $t("garage.energy.observations") }}</h3>
        <p v-if="!page.events.length" class="text-sm text-muted-foreground">{{ $t("garage.energy.empty") }}</p>
        <ul v-else class="divide-y rounded-md border">
          <li
            v-for="record in page.events"
            :key="record.id"
            class="flex flex-wrap items-center justify-between gap-2 p-2 text-sm"
          >
            <div class="min-w-0">
              <p class="font-medium">
                {{ fmtDayTime(record.localDate, record.localTime) }} · {{ $t(`garage.energy.${record.stream}`) }}
              </p>
              <p>
                {{ formatEnergyDecimal(record.quantity, locale, 6) }} {{ $t(`garage.energy.units.${record.unit}`) }} ·
                {{ $t(record.full ? "garage.energy.full" : "garage.energy.partial") }} ·
                {{
                  record.expense.amount == null
                    ? $t("garage.energy.unknown_price")
                    : fmtMoney(record.expense.amount, record.expense.currency)
                }}
              </p>
              <p v-if="showStations && record.station" class="break-words">{{ record.station }}</p>
            </div>
            <div v-if="page.canWrite" class="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                :disabled="removing || !!editStream || form?.busy"
                @click="edit(record)"
                >{{ $t("garage.energy.edit") }}</Button
              >
              <Button
                size="sm"
                variant="destructive-outline"
                :disabled="removing || form?.busy || (!!editStream && editing?.id !== record.id)"
                @click="remove(record)"
                >{{ $t("garage.energy.remove") }}</Button
              >
            </div>
          </li>
        </ul>
        <Button
          v-if="page.nextCursor && requestedPeriod === appliedPeriod"
          variant="outline"
          :disabled="loading"
          @click="load(page.nextCursor ?? undefined)"
          >{{ $t("garage.energy.more") }}</Button
        >
      </div>
    </template>
  </section>
</template>
