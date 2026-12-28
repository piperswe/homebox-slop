<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import type { InstallationReadingInput, MeterSummary, ReadingView } from "~/lib/api/types/data-contracts";

  const props = defineProps<{ tenant: string; hostId: string; day: string; time?: string | null; label: string }>();
  const readings = defineModel<InstallationReadingInput[]>({ required: true });
  const { t } = useI18n();
  const api = useUserApi();
  const open = ref(false);
  const meters = ref<MeterSummary[]>([]);
  const meter = ref("");
  const observations = ref<ReadingView[]>([]);
  const loadingMeters = ref(false);
  const loadingReadings = ref(false);
  const meterError = ref(false);
  const readingError = ref(false);
  const loadError = computed(() => meterError.value || readingError.value);

  watch(
    [() => props.tenant, () => props.hostId, () => props.day, () => props.time || ""],
    () => {
      if (readings.value.length) readings.value = [];
    },
    { flush: "sync" }
  );

  watch(
    [open, () => props.hostId, () => props.tenant],
    async ([expanded, host, tenant], _, cleanup) => {
      meters.value = [];
      meter.value = "";
      meterError.value = false;
      loadingMeters.value = false;
      if (!expanded || !host) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      loadingMeters.value = true;
      let cursor: string | null | undefined;
      do {
        const result = await garageRequest(
          api.garage.meters(tenant, host, cursor, controller.signal),
          controller.signal
        );
        if (!result) return;
        if (result.error) {
          meterError.value = true;
          break;
        }
        meters.value.push(...result.data.meters);
        cursor = result.data.nextCursor;
      } while (cursor);
      loadingMeters.value = false;
    },
    { flush: "sync" }
  );

  watch(
    [open, meter, () => props.hostId, () => props.tenant, () => props.day, () => props.time],
    async ([expanded, id, host, tenant, day, clock], _, cleanup) => {
      observations.value = [];
      loadingReadings.value = false;
      readingError.value = false;
      if (!expanded || !id || !host || !day) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      loadingReadings.value = true;
      let cursor: string | null | undefined;
      do {
        const result = await garageRequest(
          api.garage.meterHistory(tenant, host, id, cursor, controller.signal),
          controller.signal
        );
        if (!result) return;
        if (result.error) {
          readingError.value = true;
          break;
        }
        const rows = result.data.readings;
        observations.value.push(
          ...rows.filter(row => row.at.date === day && (!clock || !row.at.time || row.at.time === clock))
        );
        cursor = rows.some(row => String(row.at.date) < day) ? undefined : result.data.nextCursor;
      } while (cursor);
      loadingReadings.value = false;
    },
    { flush: "sync" }
  );

  function selectReading(id: string) {
    const retained = readings.value.filter(row => row.meterId !== meter.value);
    if (id) retained.push({ meterId: meter.value, readingId: id });
    readings.value = retained;
  }
</script>

<template>
  <details
    class="space-y-2 rounded border p-2 sm:col-span-2"
    @toggle="open = ($event.target as HTMLDetailsElement).open"
  >
    <summary class="cursor-pointer text-sm font-medium">
      {{ label }}<span v-if="readings.length"> ({{ readings.length }})</span>
    </summary>
    <p v-if="loadingMeters || loadingReadings" role="status" class="text-sm">{{ t("service_log.loading") }}</p>
    <p v-if="loadError" role="alert" class="text-sm text-destructive">{{ t("garage_parts.readings_load_error") }}</p>
    <label v-if="meters.length" class="grid gap-1 text-sm">
      {{ t("garage_parts.host_meter") }}
      <select v-model="meter" class="rounded-md border bg-background p-2">
        <option value="">{{ t("service_log.choose") }}</option>
        <option v-for="option in meters" :key="option.id" :value="option.id">{{ option.name }}</option>
      </select>
    </label>
    <label v-if="meter && observations.length" class="grid gap-1 text-sm">
      {{ t("garage_parts.confirmed_reading") }}
      <select
        :value="readings.find(row => row.meterId === meter)?.readingId ?? ''"
        class="rounded-md border bg-background p-2"
        @change="selectReading(($event.target as HTMLSelectElement).value)"
      >
        <option value="">{{ t("service_log.choose") }}</option>
        <option v-for="row in observations" :key="row.id" :value="row.id">
          {{ row.display }} · {{ row.at.time || t("garage_parts.event_order") + " " + row.at.order }}
        </option>
      </select>
    </label>
    <p
      v-if="
        open &&
        ((!loadingMeters && !meterError && !meters.length) ||
          (meter && !loadingReadings && !readingError && !observations.length))
      "
      class="text-sm text-muted-foreground"
    >
      {{ t("garage_parts.no_confirmed_readings") }}
    </p>
    <ul v-if="readings.length" class="space-y-1 text-sm">
      <li v-for="row in readings" :key="row.meterId" class="flex items-center gap-2">
        {{ meters.find(option => option.id === row.meterId)?.name ?? t("garage_parts.confirmed_reading") }}
        <Button
          type="button"
          size="sm"
          variant="ghost"
          @click="readings = readings.filter(item => row.meterId !== item.meterId)"
        >
          {{ t("garage_parts.unlink_reading") }}
        </Button>
      </li>
    </ul>
  </details>
</template>
