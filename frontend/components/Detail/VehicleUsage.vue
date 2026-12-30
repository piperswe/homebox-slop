<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import MeterPanel from "~/components/Garage/MeterPanel.vue";
  import EnergyPanel from "~/components/Garage/EnergyPanel.vue";
  import { ownTime, vehicleLog } from "~/lib/vehicle-log";
  import { usageDecimal } from "~/lib/garage-usage";
  const props = defineProps<{ itemId: string; vehicleUnit: string; propulsion: string }>();
  const emit = defineEmits<{ reading: [id: string]; energy: [] }>();
  const meter = ref<InstanceType<typeof MeterPanel>>();
  const energy = ref<InstanceType<typeof EnergyPanel>>();
  const { locale } = useI18n();
  const section = ref("all");
  const streams = computed(() =>
    ["fuel", "charging"].filter(
      stream =>
        energy.value?.observedStreams.includes(stream) ||
        (stream === "fuel"
          ? ["combustion", "hybrid", "other"]
          : ["electric", "electric_assist", "hybrid", "other"]
        ).includes(props.propulsion)
    )
  );
  const log = computed(() =>
    vehicleLog(
      meter.value?.history?.readings ?? [],
      energy.value?.page?.events ?? [],
      !!meter.value?.history?.nextCursor,
      !!energy.value?.page?.nextCursor
    )
  );
  const busy = computed(() => meter.value?.loading || energy.value?.loading);
  const failed = computed(() => meter.value?.failed || energy.value?.failed);
  const more = computed(() => meter.value?.history?.nextCursor || energy.value?.page?.nextCursor);
  function select(value: string) {
    section.value = value;
    if (value !== "readings") energy.value?.filterStream(value === "all" ? "" : value);
  }
  function older() {
    meter.value?.older();
    energy.value?.older();
  }
  const period = computed(() => energy.value?.appliedPeriod);
  watch(period, value => {
    if (value && section.value !== "readings") section.value = value.stream || "all";
  });
  defineExpose({
    refresh: (includeReadings = false) =>
      Promise.all([energy.value?.refresh(), includeReadings ? meter.value?.refreshSnapshots() : undefined]),
  });
</script>
<template>
  <div class="space-y-4">
    <div class="flex flex-wrap gap-2" role="group" :aria-label="$t('detail_tabs.usage')">
      <Button
        v-for="value in ['all', 'readings', ...streams]"
        :key="value"
        :aria-pressed="section === value"
        :variant="section === value ? 'default' : 'outline'"
        @click="select(value)"
      >
        {{
          value === "all"
            ? $t("detail_tabs.all")
            : value === "readings"
              ? $t("detail_tabs.readings")
              : $t("garage.energy." + value)
        }}
      </Button>
    </div>
    <p v-if="section !== 'readings' && (period?.from || period?.through)" class="text-sm">
      {{ $t("detail_tabs.energy_period") }} {{ fmtDateRange(period.from, period.through) }}
    </p>
    <div v-show="section === 'readings' || section === 'all'">
      <MeterPanel
        ref="meter"
        :item-id="itemId"
        :vehicle-unit="vehicleUnit"
        show-offline
        :hide-readings="section === 'all'"
        @changed="emit('reading', $event)"
      />
    </div>
    <section v-if="section === 'all'" class="rounded-lg border bg-card p-4 sm:p-5" :aria-label="$t('detail_tabs.log')">
      <h2 class="text-lg font-semibold">{{ $t("detail_tabs.log") }}</h2>
      <p v-if="meter?.history" class="text-sm text-muted-foreground">{{ meter.history.meter.name }}</p>
      <p v-if="failed" role="alert">{{ $t("detail_tabs.incomplete") }}</p>
      <p v-else-if="busy" role="status">{{ $t("global.loading") }}</p>
      <p v-else-if="!log.length && !more" class="text-sm text-muted-foreground">{{ $t("detail_tabs.no_events") }}</p>
      <ol class="divide-y">
        <li v-for="row in log" :key="row.id" class="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
          <time :datetime="row.day" class="text-muted-foreground">{{ fmtDayTime(row.day, row.time) }}</time>
          <div class="min-w-0 space-y-1">
            <div v-if="row.reading" class="flex flex-wrap items-center justify-end gap-x-3 gap-y-1">
              <button class="font-medium underline underline-offset-4" @click="select('readings')">
                {{ usageDecimal(row.reading.rawValue, locale) }} {{ $t("garage.usage.units." + row.reading.unit) }}
              </button>
              <Button v-if="meter?.canCorrect" size="sm" variant="outline" @click="meter?.correct(row.reading)">
                {{ $t("garage.usage.correct") }}
              </Button>
            </div>
            <div
              v-for="event in row.events"
              :key="event.id"
              class="flex flex-wrap items-center justify-end gap-x-3 gap-y-1"
            >
              <button class="break-words text-right underline underline-offset-4" @click="select(event.stream)">
                <template v-if="ownTime(row, event)">{{ fmtDayTime(event.localDate, event.localTime) }} · </template>
                {{ $t("garage.energy." + event.stream) }} · {{ usageDecimal(event.quantity, locale) }}
                {{ $t("garage.energy.units." + event.unit) }} ·
                {{
                  event.expense.amount == null
                    ? $t("garage.energy.unknown_price")
                    : fmtMoney(event.expense.amount, event.expense.currency)
                }}
                <!-- The rows stay until the list without the names is loaded. -->
                <span v-if="event.station && energy?.showStations"> · {{ event.station }}</span>
              </button>
              <Button v-if="energy?.canEdit" size="sm" variant="outline" @click="energy?.edit(event)">
                {{ $t("garage.energy.edit") }}
              </Button>
            </div>
          </div>
        </li>
      </ol>
      <Button v-if="more" variant="outline" :disabled="busy" @click="older">{{ $t("garage.usage.older") }}</Button>
    </section>
    <div v-show="section !== 'readings' && (streams.length || energy?.failed || energy?.page?.events.length)">
      <EnergyPanel
        ref="energy"
        :item-id="itemId"
        :streams="streams"
        :hide-events="section === 'all'"
        @changed="emit('energy')"
      />
    </div>
  </div>
</template>
