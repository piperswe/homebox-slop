<script setup lang="ts">
  import { RULER_SIZE, rulerTicks, rulerLabels, type RulerUnit } from "./ruler-ticks";
  const props = withDefaults(
    defineProps<{
      width: number; // in mm
      height: number; // in mm
      pixelWidth: number; // canvas width in pixels
      pixelHeight: number; // canvas height in pixels
      unit?: RulerUnit;
      visible?: boolean;
    }>(),
    {
      unit: "metric",
      visible: true,
    }
  );

  // Collapse to zero when hidden so the slot keeps its DOM (the canvas lives in it)
  const rulerSize = computed(() => (props.visible ? RULER_SIZE : 0));

  const unitLabel = computed(() => (props.unit === "imperial" ? "in" : "mm"));
  const rulerWidth = computed(() => (Number.isFinite(props.pixelWidth) && props.pixelWidth > 0 ? props.pixelWidth : 0));
  const rulerHeight = computed(() =>
    Number.isFinite(props.pixelHeight) && props.pixelHeight > 0 ? props.pixelHeight : 0
  );
  const horizontalTicks = computed(() => rulerTicks(props.width, rulerWidth.value, props.unit));
  const verticalTicks = computed(() => rulerTicks(props.height, rulerHeight.value, props.unit));
  const horizontalLabels = computed(() => rulerLabels(horizontalTicks.value, rulerWidth.value, false));
  const verticalLabels = computed(() => rulerLabels(verticalTicks.value, rulerHeight.value, true));
</script>

<template>
  <div class="relative inline-block align-top">
    <!-- Corner square -->
    <div
      v-if="visible"
      class="absolute left-0 top-0 z-10 flex items-center justify-center bg-muted text-[8px] text-muted-foreground"
      :style="{ width: `${rulerSize}px`, height: `${rulerSize}px` }"
    >
      {{ unitLabel }}
    </div>

    <!-- Horizontal ruler -->
    <div
      v-if="visible"
      class="absolute top-0 overflow-hidden bg-muted"
      data-ruler-axis="horizontal"
      :style="{
        left: `${rulerSize}px`,
        width: `${rulerWidth}px`,
        height: `${rulerSize}px`,
      }"
    >
      <svg :width="rulerWidth" :height="rulerSize" class="block">
        <g v-for="tick in horizontalTicks" :key="tick.index">
          <line
            :x1="tick.position"
            :y1="tick.isMajor ? 8 : 12"
            :x2="tick.position"
            :y2="rulerSize"
            stroke="currentColor"
            class="text-muted-foreground"
            stroke-width="0.5"
          />
        </g>
        <text
          v-for="label in horizontalLabels"
          :key="label.index"
          :x="rulerWidth < 9 ? rulerWidth / 2 : label.position"
          :text-anchor="rulerWidth < 9 ? 'middle' : 'start'"
          y="9"
          class="fill-muted-foreground font-mono"
          :font-size="rulerWidth < 9 ? 5 : 7"
        >
          {{ label.text }}
        </text>
      </svg>
    </div>

    <!-- Vertical ruler -->
    <div
      v-if="visible"
      class="absolute left-0 overflow-hidden bg-muted"
      data-ruler-axis="vertical"
      :style="{
        top: `${rulerSize}px`,
        width: `${rulerSize}px`,
        height: `${rulerHeight}px`,
      }"
    >
      <svg :width="rulerSize" :height="rulerHeight" class="block">
        <g v-for="tick in verticalTicks" :key="tick.index">
          <line
            :x1="tick.isMajor ? 8 : 12"
            :y1="tick.position"
            :x2="rulerSize"
            :y2="tick.position"
            stroke="currentColor"
            class="text-muted-foreground"
            stroke-width="0.5"
          />
        </g>
        <text
          v-for="label in verticalLabels"
          :key="label.index"
          :x="label.text.length >= 4 ? 1 : 3"
          :y="label.position"
          class="fill-muted-foreground font-mono"
          :font-size="label.text.length >= 4 ? 6 : 7"
        >
          {{ label.text }}
        </text>
      </svg>
    </div>

    <!-- Canvas slot -->
    <div
      class="leading-none"
      :style="{
        marginLeft: `${rulerSize}px`,
        marginTop: `${rulerSize}px`,
      }"
    >
      <slot />
    </div>
  </div>
</template>
