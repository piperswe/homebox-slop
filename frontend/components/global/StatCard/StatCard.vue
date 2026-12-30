<template>
  <component
    :is="pressed === undefined ? 'div' : 'button'"
    :type="pressed === undefined ? undefined : 'button'"
    :aria-pressed="pressed"
    class="relative flex min-w-0 flex-col items-center rounded-lg border bg-card p-3 text-center text-card-foreground"
    :class="
      pressed === undefined
        ? undefined
        : [
            'transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2',
            pressed
              ? 'border-primary bg-primary text-primary-foreground'
              : 'border-muted-foreground shadow-sm hover:bg-accent hover:text-accent-foreground',
          ]
    "
  >
    <MdiCheck v-if="pressed" class="absolute right-2 top-2 size-4" aria-hidden="true" />
    <component :is="pressed === undefined ? 'h2' : 'span'" class="text-sm font-medium">{{ title }}</component>
    <FitText class="w-full text-2xl font-bold tabular-nums">
      <slot>
        <template v-if="value === null">—</template>
        <Currency v-else-if="type === 'currency'" :amount="value" />
        <template v-else-if="type === 'percent'">{{ percentFormatter.format(value / 100) }}</template>
        <template v-else>{{ value }}</template>
      </slot>
    </FitText>
    <span v-if="subtitle" class="text-xs">{{ subtitle }}</span>
  </component>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiCheck from "~icons/mdi/check";
  import Currency from "../Currency.vue";
  import FitText from "../FitText.vue";
  import type { StatsFormat } from "./types";

  type Props = {
    title: string;
    /** Null is an unknown amount, "—". The default slot replaces the value. */
    value?: number | null;
    subtitle?: string;
    type?: StatsFormat;
    /** Set for a card that is a choice: it becomes a button. Absent, it only informs. */
    pressed?: boolean;
  };

  const { locale } = useI18n();
  const percentFormatter = computed(() => new Intl.NumberFormat(locale.value, { style: "percent" }));

  withDefaults(defineProps<Props>(), {
    value: null,
    type: "number",
    subtitle: undefined,
    // Without this an absent boolean prop would be false, a card that is not chosen.
    pressed: undefined,
  });
</script>
