<script setup lang="ts">
  import ItemSelector from "~/components/Item/Selector.vue";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";

  // Mounted with the dialog, for the collection the entry will be created in.
  const props = defineProps<{ collection: string; disabled?: boolean }>();
  const emit = defineEmits<{ select: [id: string | null] }>();

  const { query, results, isLoading, searchOutcome, triggerSearch } = useItemSearch(useUserApi(props.collection), {
    immediate: true,
  });
  // Names repeat, and what this is for has to be the right one of them.
  const items = computed(() => {
    const rows = results.value
      .filter(item => !item.entityType?.isLocation)
      .map(item => {
        const asset = /[1-9]/.test(item.assetId) && `#${item.assetId}`;
        const place = item.location?.name || item.parent?.name;
        return { ...item, label: [item.name, asset, place].filter(Boolean).join(" · ") };
      });
    const seen = new Map<string, number>();
    for (const { label } of rows) seen.set(label, (seen.get(label) ?? 0) + 1);
    return rows.map(row => (seen.get(row.label)! > 1 ? { ...row, label: `${row.label} · ${row.id}` } : row));
  });
  const item = ref<EntitySummary | null>(null);
  watch(item, chosen => emit("select", chosen?.id ?? null));
</script>

<template>
  <div :inert="disabled">
    <ItemSelector
      v-model="item"
      v-model:search="query"
      :label="$t('global.item')"
      :items="items"
      item-text="label"
      item-value="id"
      :is-loading="isLoading"
      :search-outcome="searchOutcome"
      :trigger-search="triggerSearch"
    >
      <template #display="{ item: shown }">
        <span v-if="shown" class="truncate">{{ (shown as { label: string }).label }}</span>
        <template v-else>{{ $t("components.item.selector.placeholder") }}</template>
      </template>
    </ItemSelector>
  </div>
</template>
