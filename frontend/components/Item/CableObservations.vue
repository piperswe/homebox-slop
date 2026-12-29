<script setup lang="ts">
  import type { CableRow, CablesProperty } from "~/lib/api/types/data-contracts";
  import { sharedConditions } from "~/lib/cable-conditions";

  const props = defineProps<{ row: CableRow; properties?: CablesProperty[] }>();
  const { propertyLabel, observationValue, observationFlags, optionLabel } = useCableDisplay();
  const shared = computed(() => sharedConditions(props.row.evidence));
</script>

<template>
  <details class="hyphens-none [overflow-wrap:anywhere]">
    <summary class="cable-disclosure">
      {{ $t("cables.ui.observations", { count: row.evidence.length }) }}
    </summary>
    <ul class="mt-2 divide-y border-t">
      <li v-for="e in row.evidence" :key="e.id" class="space-y-1 py-3">
        <div class="flex flex-wrap items-baseline justify-between gap-x-3 font-semibold">
          <span class="min-w-0">{{ propertyLabel(e.property, properties) }}</span>
          <span class="min-w-0 tabular-nums">{{ observationValue(e) }}</span>
        </div>
        <div class="flex flex-wrap items-center gap-1.5 text-sm font-semibold">
          <span
            v-if="row.match.assertions.includes(e.id)"
            class="rounded bg-primary px-2 py-0.5 text-primary-foreground"
            >{{ $t("cables.ui.matched") }}</span
          >
          <span class="rounded border px-2 py-0.5">{{ optionLabel(e.status) }}</span>
          <span class="rounded border px-2 py-0.5">{{ optionLabel(e.outcome) }}</span>
          <span
            v-for="flag in observationFlags(e)"
            :key="String(flag)"
            class="rounded bg-secondary px-2 py-0.5 text-secondary-foreground"
            >{{ flag }}</span
          >
        </div>
        <p class="text-sm text-muted-foreground">
          {{ optionLabel(e.source) }} ·
          <time :datetime="e.observedAt">{{ fmtDate(e.observedAt, "human", "datetime") }}</time>
        </p>
        <p v-if="!shared && e.conditions?.trim()" class="whitespace-pre-wrap text-sm">{{ e.conditions }}</p>
      </li>
    </ul>
    <div v-if="shared" class="space-y-1 border-t pt-3 text-sm">
      <p class="font-semibold">{{ $t("cables.ui.conditions") }}</p>
      <p class="whitespace-pre-wrap">{{ shared }}</p>
    </div>
  </details>
</template>
