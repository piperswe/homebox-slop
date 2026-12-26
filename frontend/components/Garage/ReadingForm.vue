<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import {
    GarageLifecycle,
    GarageMeterMode,
    GarageTransitionKind,
    type GarageUsagePoint,
    type MeterList,
    type ReadingUpdate,
    type ReadingView,
    type UsagePage,
  } from "~/lib/api/types/data-contracts";
  import { inputUsageDecimal, nextUsagePoints, usageDecimal, usageRequestKey } from "~/lib/garage-usage";

  const props = defineProps<{ data: MeterList; history: UsagePage; reading?: ReadingView }>();
  const emit = defineEmits<{ cancel: []; saved: [] }>();
  const { t, locale } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const meter = props.history.meter;
  const trips = meter.mode === GarageMeterMode.Trips;
  const active = props.history.lifecycle === GarageLifecycle.Active;
  const defaults = nextUsagePoints(active ? props.data.today : "", props.history.latest?.at, trips);
  const previous = props.reading;
  const at = reactive<GarageUsagePoint>({ ...(previous?.at ?? defaults.at) });
  const start = reactive<GarageUsagePoint>({ ...(previous?.tripStart ?? defaults.tripStart) });
  const raw = ref(previous?.rawValue ?? "");
  const unit = ref(previous?.unit ?? meter.displayUnit);
  const kind = ref<GarageTransitionKind | "">(previous?.transition?.kind ?? "");
  const transitionUnit = ref(previous?.transition?.unit ?? unit.value);
  const capacity = ref(previous?.transition?.capacity ?? "");
  const priorFinal = ref(previous?.transition?.priorFinal ?? "");
  const newStart = ref(previous?.transition?.newStart ?? "");
  const reason = ref("");
  const saving = ref(false);
  const error = ref("");
  const preview = ref<ReadingView>();
  const controller = new AbortController();
  const units = props.data.units.filter(option => option.dimension === meter.dimension);
  const canTransition = !trips && (previous ? !!previous.transition : !!props.history.latest);
  let pending: { body: string; key: string } | undefined;
  watch(unit, next => {
    if (!kind.value) transitionUnit.value = next;
  });
  watch(
    [at, start, raw, unit, kind, transitionUnit, capacity, priorFinal, newStart, reason],
    () => {
      preview.value = undefined;
    },
    { flush: "sync" }
  );
  onScopeDispose(() => controller.abort());

  function decimal(value: string) {
    return inputUsageDecimal(value, locale.value);
  }

  async function submit(check: boolean) {
    const group = tenant.value;
    const user = session.value;
    const item = props.data.entityId;
    if (!user || !group || group !== props.data.groupId || readOnly.value || saving.value) return;
    const settings: Omit<ReadingUpdate, "requestKey"> = {
      at: { ...at, order: Number(at.order) },
      tripStart: trips ? { ...start, order: Number(start.order) } : undefined,
      rawValue: decimal(raw.value),
      unit: unit.value,
      expectedRevision: previous?.revision ?? 0,
      reason: reason.value.trim() || undefined,
    };
    if (kind.value) {
      settings.transition = { kind: kind.value, unit: transitionUnit.value };
      if (kind.value === GarageTransitionKind.Rollover) settings.transition.capacity = decimal(capacity.value);
      else {
        settings.transition.priorFinal = decimal(priorFinal.value) || undefined;
        settings.transition.newStart = decimal(newStart.value) || undefined;
      }
    }
    const body = JSON.stringify(settings);
    if (body !== pending?.body) pending = { body, key: usageRequestKey() };
    error.value = "";
    saving.value = true;
    try {
      const result = await api.garage.saveReading(
        group,
        item,
        meter.id,
        previous?.id,
        { ...settings, requestKey: pending.key },
        check,
        controller.signal
      );
      if (
        group !== tenant.value ||
        user !== session.value ||
        item !== props.data.entityId ||
        readOnly.value ||
        controller.signal.aborted
      )
        return;
      if (!result.error) {
        if (check) preview.value = result.data;
        else emit("saved");
        return;
      }
      const response = result.data as unknown as { error?: string } | null;
      error.value = response?.error ?? t("garage.usage.save_failed");
    } catch {
      if (!controller.signal.aborted) error.value = t("garage.usage.save_failed");
    } finally {
      saving.value = false;
    }
  }
</script>

<template>
  <form class="space-y-4 rounded-lg border p-4" @submit.prevent="submit(!!(kind || reading) && !preview)">
    <h3 class="font-semibold">
      {{ $t(reading ? "garage.usage.correct" : active ? "garage.usage.record" : "garage.usage.record_historical") }}
    </h3>
    <fieldset :disabled="saving || readOnly" class="space-y-4">
      <div v-if="trips" class="grid gap-3 sm:grid-cols-3">
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.start_date") }}</span>
          <input
            v-model="start.date"
            type="date"
            :max="data.today"
            class="w-full rounded-md border bg-background p-2"
            required
          />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.start_time") }}</span>
          <input v-model="start.time" type="time" class="w-full rounded-md border bg-background p-2" />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.start_order") }}</span>
          <input
            v-model.number="start.order"
            type="number"
            min="1"
            max="1000000"
            class="w-full rounded-md border bg-background p-2"
            required
          />
        </label>
      </div>
      <div class="grid gap-3 sm:grid-cols-3">
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t(trips ? "garage.usage.end_date" : "garage.usage.date") }}</span>
          <input
            v-model="at.date"
            type="date"
            :max="data.today"
            class="w-full rounded-md border bg-background p-2"
            required
          />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t(trips ? "garage.usage.end_time" : "garage.usage.time") }}</span>
          <input v-model="at.time" type="time" class="w-full rounded-md border bg-background p-2" />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.order") }}</span>
          <input
            v-model.number="at.order"
            type="number"
            min="1"
            max="1000000"
            class="w-full rounded-md border bg-background p-2"
            required
          />
        </label>
      </div>
      <p class="text-sm text-muted-foreground">{{ $t("garage.usage.local_order", { zone: data.timeZone }) }}</p>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="space-y-1">
          <span class="text-sm font-medium">{{
            $t(trips ? "garage.usage.trip_value" : "garage.usage.counter_value")
          }}</span>
          <input
            v-model="raw"
            class="w-full rounded-md border bg-background p-2"
            inputmode="decimal"
            maxlength="20"
            required
          />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.observed_unit") }}</span>
          <select v-model="unit" class="w-full rounded-md border bg-background p-2">
            <option v-for="option in units" :key="option.key" :value="option.key">
              {{ $t(`garage.usage.units.${option.key}`) }}
            </option>
          </select>
        </label>
        <label v-if="canTransition" class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.counter_event") }}</span>
          <select v-model="kind" class="w-full rounded-md border bg-background p-2">
            <option v-if="!reading?.transition" value="">{{ $t("garage.usage.regular") }}</option>
            <option v-for="value in GarageTransitionKind" :key="value" :value="value">
              {{ $t(`garage.usage.transitions.${value}`) }}
            </option>
          </select>
        </label>
        <label v-if="kind" class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.transition_unit") }}</span>
          <select v-model="transitionUnit" class="w-full rounded-md border bg-background p-2">
            <option v-for="option in units" :key="option.key" :value="option.key">
              {{ $t(`garage.usage.units.${option.key}`) }}
            </option>
          </select>
        </label>
        <label v-if="kind === GarageTransitionKind.Rollover" class="space-y-1 sm:col-span-2">
          <span class="text-sm font-medium">{{ $t("garage.usage.capacity") }}</span>
          <input
            v-model="capacity"
            class="w-full rounded-md border bg-background p-2"
            inputmode="decimal"
            maxlength="20"
            required
          />
        </label>
        <template v-if="kind === GarageTransitionKind.Replacement">
          <label class="space-y-1">
            <span class="text-sm font-medium">{{ $t("garage.usage.prior_final") }}</span>
            <input
              v-model="priorFinal"
              class="w-full rounded-md border bg-background p-2"
              inputmode="decimal"
              maxlength="20"
            />
          </label>
          <label class="space-y-1">
            <span class="text-sm font-medium">{{ $t("garage.usage.new_start") }}</span>
            <input
              v-model="newStart"
              class="w-full rounded-md border bg-background p-2"
              inputmode="decimal"
              maxlength="20"
            />
          </label>
        </template>
        <label v-if="reading" class="space-y-1 sm:col-span-2">
          <span class="text-sm font-medium">{{ $t("garage.usage.reason") }}</span>
          <textarea v-model="reason" class="w-full rounded-md border bg-background p-2" required maxlength="2000" />
        </label>
      </div>
      <p v-if="kind === GarageTransitionKind.Rollover" class="text-sm text-muted-foreground">
        {{ $t("garage.usage.capacity_help") }}
      </p>
      <p v-if="kind === GarageTransitionKind.Replacement" class="text-sm text-muted-foreground">
        {{ $t("garage.usage.gap_help") }}
      </p>
      <p v-if="preview" role="status" class="rounded-md border p-2">
        {{
          $t("garage.usage.preview_total", {
            value: usageDecimal(preview.known, locale),
            unit: $t(`garage.usage.units.${meter.displayUnit}`),
          })
        }}
      </p>
      <p v-if="error" role="alert" class="break-words text-sm text-destructive">{{ error }}</p>
      <div class="flex flex-wrap gap-2">
        <Button type="submit">{{ $t((kind || reading) && !preview ? "garage.usage.review" : "global.save") }}</Button>
        <Button type="button" variant="outline" @click="emit('cancel')">{{ $t("global.cancel") }}</Button>
      </div>
    </fieldset>
  </form>
</template>
