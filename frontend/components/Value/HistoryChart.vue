<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { useElementSize } from "@vueuse/core";
  import type { MoneyAmount } from "~~/lib/money";
  import type { ValueSnapshot } from "~~/lib/api/types/data-contracts";
  import { nearestPoint, valueChart } from "~~/lib/value/chart";

  /** The total over time as a line. The table under it holds the same figures. */
  const props = defineProps<{ history: ValueSnapshot[]; money: (value: MoneyAmount) => string }>();
  const { t } = useI18n();

  const HEIGHT = 200;
  const EMPTY_BOX = { width: 0, height: 0, top: 0, right: 0, bottom: 0, left: 0 };
  const frame = ref<HTMLElement>();
  const { width } = useElementSize(frame);
  // The amounts stand beside the plot, so that the line never crosses them. A digit is about 7 px wide.
  const left = computed(() => {
    const labels = valueChart(props.history, EMPTY_BOX)?.ticks.map(tick => props.money(tick.value).length) ?? [];
    return 12 + 7 * Math.max(0, ...labels);
  });
  const chart = computed(() =>
    valueChart(props.history, {
      width: width.value || 600,
      height: HEIGHT,
      top: 12,
      right: 8,
      bottom: 8,
      left: left.value,
    })
  );
  const ends = computed(() => {
    const points = chart.value?.points;
    return points ? [points[0]!, points.at(-1)!] : [];
  });
  const mixed = computed(() => chart.value?.segments.some(segment => !segment.comparable) ?? false);
  const summary = computed(() => {
    const [first, last] = ends.value;
    if (!first || !last) return "";
    return t("value.history.chart", {
      from: fmtDate(first.snapshot.date),
      first: props.money(first.snapshot.total),
      to: fmtDate(last.snapshot.date),
      last: props.money(last.snapshot.total),
    });
  });

  const chosen = ref<number>();
  const active = computed(() => (chosen.value === undefined ? undefined : chart.value?.points[chosen.value]));
  const tooltip = ref<HTMLElement>();
  const { width: tooltipWidth } = useElementSize(tooltip, { width: 0, height: 0 }, { box: "border-box" });
  const tooltipLeft = computed(() => {
    const x = active.value?.x ?? 0;
    const limit = width.value - tooltipWidth.value;
    const preferred = x + 8 <= limit ? x + 8 : x - 8 - tooltipWidth.value;
    return Math.max(0, Math.min(preferred, limit));
  });
  const basis = (snapshot: ValueSnapshot) =>
    snapshot.basis === "value" ? "" : t(`value.history.basis_${snapshot.basis}`);

  function follow(event: PointerEvent) {
    if (!frame.value || !chart.value) return;
    chosen.value = nearestPoint(chart.value.points, event.clientX - frame.value.getBoundingClientRect().left);
  }
  function step(event: KeyboardEvent) {
    const last = (chart.value?.points.length ?? 0) - 1;
    const at = chosen.value ?? last;
    const next = { ArrowLeft: at - 1, ArrowRight: at + 1, Home: 0, End: last }[event.key];
    if (event.key === "Escape") chosen.value = undefined;
    if (next === undefined) return;
    event.preventDefault();
    chosen.value = Math.max(0, Math.min(last, next));
  }
</script>

<template>
  <figure v-if="chart" class="mb-4" data-testid="value-chart">
    <div
      ref="frame"
      class="relative touch-pan-y rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      role="group"
      tabindex="0"
      :aria-label="summary"
      @pointermove="follow"
      @pointerdown="follow"
      @pointerleave="chosen = undefined"
      @focus="chosen ??= chart.points.length - 1"
      @blur="chosen = undefined"
      @keydown="step"
    >
      <svg class="block w-full overflow-visible" :height="HEIGHT" aria-hidden="true">
        <g v-for="tick in chart.ticks" :key="tick.value">
          <line :x1="left" x2="100%" :y1="tick.y" :y2="tick.y" class="stroke-border" stroke-width="1" />
          <text x="0" :y="tick.y + 4" class="fill-muted-foreground text-xs tabular-nums">{{ money(tick.value) }}</text>
        </g>
        <line
          v-for="(segment, index) in chart.segments"
          :key="index"
          :x1="segment.from.x"
          :y1="segment.from.y"
          :x2="segment.to.x"
          :y2="segment.to.y"
          class="stroke-foreground"
          stroke-width="2"
          :stroke-dasharray="segment.comparable ? undefined : '6 6'"
          :data-comparable="segment.comparable"
        />
        <line
          v-if="active"
          :x1="active.x"
          :x2="active.x"
          y1="12"
          :y2="HEIGHT - 8"
          class="stroke-muted-foreground"
          stroke-width="1"
        />
        <circle
          v-for="(point, index) in chart.points"
          :key="index"
          :cx="point.x"
          :cy="point.y"
          :r="point === active || point === ends[1] ? 5 : 3"
          class="fill-foreground stroke-card"
          stroke-width="2"
        />
      </svg>
      <div
        v-if="active"
        ref="tooltip"
        role="status"
        class="pointer-events-none absolute top-0 z-10 w-max max-w-full rounded-md border bg-popover px-2 py-1 text-xs text-popover-foreground shadow-md"
        :style="{ left: `${tooltipLeft}px` }"
      >
        <span class="block font-semibold tabular-nums">{{ money(active.snapshot.total) }}</span>
        <span class="block text-muted-foreground">{{ fmtDate(active.snapshot.date) }}</span>
        <span v-if="basis(active.snapshot)" class="block text-muted-foreground">{{ basis(active.snapshot) }}</span>
      </div>
    </div>
    <div
      class="mt-1 flex justify-between text-xs text-muted-foreground"
      :style="{ paddingLeft: `${left - 8}px` }"
      aria-hidden="true"
    >
      <span v-for="(end, index) in ends" :key="index">{{ fmtDate(end.snapshot.date) }}</span>
    </div>
    <figcaption v-if="mixed" class="mt-2 flex items-center gap-2 text-sm text-muted-foreground">
      <svg width="28" height="4" class="shrink-0" aria-hidden="true">
        <line x1="2" x2="26" y1="2" y2="2" class="stroke-foreground" stroke-width="2" stroke-dasharray="6 6" />
      </svg>
      {{ $t("value.history.dashed") }}
    </figcaption>
  </figure>
</template>
