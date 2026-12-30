<script setup lang="ts">
  import type { CableDetail, CablesCatalog } from "~/lib/api/types/data-contracts";
  import { useI18n } from "vue-i18n";
  import CableEvidence from "~/components/Item/CableEvidence.vue";
  import CableScan from "~/components/Item/CableScan.vue";
  import { byBasis } from "~/lib/cable-evidence";
  const { t } = useI18n();
  const props = defineProps<{
    data: {
      detail: CableDetail;
      catalog: CablesCatalog;
    };
    summary?: boolean;
  }>();
  const emit = defineEmits<{ select: [section?: string] }>();
  const { optionLabel, connectorLabel, length, remaining, quantity } = useCableDisplay();
  const profile = computed(() => props.data.detail.profile);
  // The length of a spool is what it came with, not what is left on it.
  const headline = computed(() => {
    const p = profile.value;
    const known = [length(p.lengthMm), p.lengthMm == null ? "" : optionLabel(p.lengthEvidence)].filter(Boolean);
    return p.kind === "bulk_wire_spool"
      ? [optionLabel(p.kind), t("cables.ui.original_length", { length: known.join(" · ") })].join(" · ")
      : [optionLabel(p.kind), ...known].join(" · ");
  });
  const current = computed(() => byBasis(props.data.detail.overview?.current ?? [], props.data.catalog));
  const installed = computed(() => props.data.detail.overview?.installed ?? []);
  const end = (id: string) => profile.value.endpoints.find(e => e.id === id)?.label;
  // A profile that says nothing about these stores the word "unknown".
  const facts = computed(() => {
    const p = profile.value;
    const known = [p.construction, p.shielding].map(text => (text === "unknown" ? "" : text));
    return [p.colors, known[0], p.jacket, known[1], p.environmentRating].filter(Boolean).join(" · ");
  });
</script>
<template>
  <div class="space-y-3 break-words">
    <div v-if="summary && profile.kind === 'bulk_wire_spool'">
      <button type="button" class="text-lg font-semibold underline" @click="emit('select', 'stock')">
        {{ remaining(data.detail.overview?.remainingMm) }}
      </button>
      <p>{{ data.detail.overview?.snapshot }}</p>
    </div>
    <button v-if="summary" type="button" class="text-lg font-semibold underline" @click="emit('select', 'profile')">
      {{ headline }}
    </button>
    <p v-else>
      {{ headline }} ·
      {{ $t("detail_tabs.catalog_version", { version: data.detail.definitionVersion }) }}
    </p>
    <p v-if="facts">{{ facts }}</p>
    <strong v-if="profile.reserved">{{ $t("detail_tabs.reserved") }}</strong>
    <div class="grid gap-2 sm:grid-cols-2">
      <div v-for="e in profile.endpoints" :key="e.id" class="min-w-0 rounded border p-3">
        <strong>{{ e.label }} · {{ connectorLabel(e.connector, data.catalog.connectors) }}</strong>
        <p>{{ [optionLabel(e.termination), optionLabel(e.role), e.subtype, e.details].filter(Boolean).join(" · ") }}</p>
      </div>
    </div>
    <template v-if="!summary">
      <div v-for="path in profile.paths" :key="path.id" class="border-t pt-2">
        <strong
          >{{ end(path.from) }} {{ { forward: "→", reverse: "←", both: "↔" }[path.direction] ?? "–" }}
          {{ end(path.to) }}</strong
        >
        · {{ [optionLabel(path.kind), path.protocols?.join(", "), path.mapping].filter(Boolean).join(" · ") }}
        <p v-if="path.configurationId">{{ profile.configurations.find(c => c.id === path.configurationId)?.label }}</p>
        <p v-if="path.converter">
          {{ path.converter.details }}
          <template v-for="key in ['inputMinMv', 'inputMaxMv', 'outputMv', 'cutoffMv', 'fuseMa'] as const" :key="key"
            ><span v-if="path.converter[key] != null">
              · {{ $t("detail_tabs." + key) }} {{ quantity(path.converter[key], key === "fuseMa" ? "mA" : "mV") }}</span
            ></template
          >
        </p>
        <p v-for="(ch, i) in path.channels" :key="ch.id ?? i">
          {{ ch.signal
          }}<template v-if="ch.inputRole || ch.outputRole"> · {{ ch.inputRole }} → {{ ch.outputRole }}</template>
          {{ ch.mapping }}
        </p>
      </div>
      <div v-for="config in profile.configurations" :key="config.id">
        <strong>{{ config.label }}</strong>
        <p v-for="tip in config.tips" :key="tip.interfaceId">
          {{ end(tip.interfaceId) }} ·
          <NuxtLink v-if="tip.itemId" class="underline" :to="'/item/' + tip.itemId">{{ tip.snapshot }}</NuxtLink><span
            v-else
            >{{ tip.snapshot }}</span
          >
        </p>
      </div>
    </template>
    <template v-else>
      <button
        v-if="profile.kind !== 'bulk_wire_spool'"
        type="button"
        class="underline"
        @click="emit('select', 'compatibility')"
      >
        {{ $t("detail_tabs.connections", { count: installed.length }) }}
      </button>
      <p v-for="(link, i) in installed" :key="i">{{ link }}</p>
      <div class="border-t pt-3">
        <button type="button" class="font-medium underline" @click="emit('select', 'evidence')">
          {{ $t("cables.ui.capabilities_evidence") }}
        </button>
        <p v-if="!current.length">{{ $t("cables.ui.no_evidence") }}</p>
        <CableEvidence
          v-else
          :results="current"
          :catalog="data.catalog"
          :profile="profile"
          :label="$t('cables.ui.capabilities_evidence')"
        />
        <!-- The summary has no more than four of them, and does not say if there are others. -->
        <button v-if="current.length >= 4" type="button" class="mt-1 underline" @click="emit('select', 'evidence')">
          {{ $t("cables.ui.all_results") }}
        </button>
      </div>
      <CableScan />
    </template>
  </div>
</template>
