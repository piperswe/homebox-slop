<script lang="ts">
export type RulerUnit = "metric" | "imperial";

// Thickness of the rulers in pixels
export const RULER_SIZE = 20;
</script>

<script setup lang="ts">
import { rulerTicks } from "./ruler-ticks";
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
  },
);

// Collapse to zero when hidden so the slot keeps its DOM (the canvas lives in it)
const rulerSize = computed(() => (props.visible ? RULER_SIZE : 0));

const unitLabel = computed(() => (props.unit === "imperial" ? "in" : "mm"));
const rulerWidth = computed(() =>
  Number.isFinite(props.pixelWidth) && props.pixelWidth > 0
    ? props.pixelWidth
    : 0,
);
const rulerHeight = computed(() =>
  Number.isFinite(props.pixelHeight) && props.pixelHeight > 0
    ? props.pixelHeight
    : 0,
);
const horizontalTicks = computed(() =>
  rulerTicks(props.width, rulerWidth.value, props.unit),
);
const verticalTicks = computed(() =>
  rulerTicks(props.height, rulerHeight.value, props.unit),
);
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
          <text
            v-if="tick.label && rulerWidth >= 24"
            :x="
              tick.position + 22 > rulerWidth
                ? tick.position - 2
                : tick.position + 2
            "
            :text-anchor="tick.position + 22 > rulerWidth ? 'end' : 'start'"
            y="8"
            class="fill-muted-foreground text-[8px]"
            font-size="8"
          >
            {{ tick.label }}
          </text>
        </g>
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
          <text
            v-if="tick.label && rulerHeight >= 10"
            x="2"
            :y="Math.min(tick.position + 8, rulerHeight - 2)"
            class="fill-muted-foreground text-[8px]"
            font-size="8"
          >
            {{ tick.label }}
          </text>
        </g>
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
