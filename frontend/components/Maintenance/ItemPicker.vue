<script setup lang="ts">
  import ItemSelector from "~/components/Item/Selector.vue";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";

  // Mounted with the dialog, so that its client belongs to the current collection.
  defineProps<{ disabled?: boolean }>();
  const emit = defineEmits<{ select: [id: string | null] }>();

  const { query, results, isLoading, searchOutcome, triggerSearch } = useItemSearch(useUserApi(), { immediate: true });
  const items = computed(() => results.value.filter(item => !item.entityType?.isLocation));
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
      item-text="name"
      item-value="id"
      :is-loading="isLoading"
      :search-outcome="searchOutcome"
      :trigger-search="triggerSearch"
    />
  </div>
</template>
