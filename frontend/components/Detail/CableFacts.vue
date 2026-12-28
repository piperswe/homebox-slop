<script setup lang="ts">
  import type {
    CableDetail,
    CablesCatalog,
    CableConnections,
    CableHistory,
    CableStock,
  } from "~/lib/api/types/data-contracts";
  import CableScan from "~/components/Item/CableScan.vue";
  const props = defineProps<{
    data: {
      detail: CableDetail;
      catalog: CablesCatalog;
      history: CableHistory;
      connections: CableConnections;
      stock?: CableStock;
    };
    summary?: boolean;
  }>();
  const emit = defineEmits<{ select: [tab: string] }>();
  const { optionLabel, length, observation } = useCableDisplay();
  const profile = computed(() => props.data.detail.profile);
  const current = computed(() => props.data.history.results.filter(r => r.current));
  const installed = computed(() => props.data.connections.links.filter(link => !link.disconnectedAt));
  const end = (id: string) => profile.value.endpoints.find(e => e.id === id)?.label;
  const connector = (id: string) => props.data.catalog.connectors.find(e => e.key === id)?.label ?? id;
</script>
<template>
  <div class="space-y-3 break-words">
    <div v-if="summary && data.stock">
      <button type="button" class="text-lg font-semibold underline" @click="emit('select', 'stock')">
        {{ $t("cables.ui.remaining", { length: length(data.stock.movements[0]?.remainingMm) }) }}
      </button>
      <p>{{ data.stock.movements[0]?.snapshot }}</p>
    </div>
    <button
      v-if="summary"
      type="button"
      class="text-lg font-semibold underline"
      @click="emit('select', 'specifications')"
    >
      {{ optionLabel(profile.kind) }} · {{ length(profile.lengthMm) }} · {{ optionLabel(profile.lengthEvidence) }}
    </button>
    <p v-else>
      {{ optionLabel(profile.kind) }} · {{ length(profile.lengthMm) }} · {{ optionLabel(profile.lengthEvidence) }} ·
      {{ $t("detail_tabs.catalog_version", { version: data.detail.definitionVersion }) }}
    </p>
    <p>
      {{
        [profile.colors, profile.construction, profile.jacket, profile.shielding, profile.environmentRating]
          .filter(Boolean)
          .join(" · ")
      }}
    </p>
    <strong v-if="profile.reserved">{{ $t("detail_tabs.reserved") }}</strong>
    <div class="grid gap-2 sm:grid-cols-2">
      <div v-for="e in profile.endpoints" :key="e.id" class="min-w-0 rounded border p-3">
        <strong>{{ e.label }} · {{ connector(e.connector) }}</strong>
        <p>{{ [optionLabel(e.termination), optionLabel(e.role), e.subtype, e.details].filter(Boolean).join(" · ") }}</p>
      </div>
    </div>
    <template v-if="!summary">
      <div v-for="path in profile.paths" :key="path.id" class="border-t pt-2">
        <strong
          >{{ end(path.from) }} {{ { forward: "→", reverse: "←", both: "↔" }[path.direction] }}
          {{ end(path.to) }}</strong
        >
        · {{ optionLabel(path.kind) }} · {{ path.protocols?.join(", ") }} {{ path.mapping }}
        <p v-if="path.configurationId">{{ profile.configurations.find(c => c.id === path.configurationId)?.label }}</p>
        <p v-if="path.converter">
          {{ path.converter.details }}
          <template v-for="key in ['inputMinMv', 'inputMaxMv', 'outputMv', 'cutoffMv', 'fuseMa'] as const" :key="key"
            ><span v-if="path.converter[key] != null"> · {{ key }} {{ path.converter[key] }}</span></template
          >
        </p>
        <p v-for="(ch, i) in path.channels" :key="ch.id ?? i">
          {{ ch.signal }} · {{ ch.inputRole }} → {{ ch.outputRole }} {{ ch.mapping }}
        </p>
      </div>
      <div v-for="config in profile.configurations" :key="config.id">
        <strong>{{ config.label }}</strong>
        <p v-for="tip in config.tips" :key="tip.interfaceId">
          {{ tip.interfaceId }} ·
          <NuxtLink v-if="tip.itemId" class="underline" :to="'/item/' + tip.itemId">{{ tip.snapshot }}</NuxtLink><span
            v-else
            >{{ tip.snapshot }}</span
          >
        </p>
      </div>
    </template>
    <template v-else>
      <button v-if="!data.stock" type="button" class="underline" @click="emit('select', 'compatibility')">
        {{ $t("detail_tabs.connections", { count: installed.length }) }}
      </button>
      <p v-for="link in installed" :key="link.id">{{ link.snapshot }}</p>
      <div class="border-t pt-3">
        <button type="button" class="font-medium underline" @click="emit('select', 'testing')">
          {{ $t("cables.ui.capabilities_evidence") }}
        </button>
        <p v-if="!current.length">{{ $t("cables.ui.no_evidence") }}</p>
        <p v-for="r in current.slice(0, 4)" :key="r.id">
          {{ optionLabel(r.source) }} · {{ observation(r, data.catalog.properties) }}
          {{ r.endpointId ? end(r.endpointId) : "" }}
          {{ profile.configurations.find(c => c.id === r.configurationId)?.label }}
        </p>
      </div>
      <CableScan />
    </template>
  </div>
</template>
