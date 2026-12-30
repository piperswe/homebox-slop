<script setup lang="ts">
  import ItemCard from "@/components/Item/Card.vue";
  import type { ItemBrowseView } from "../browse";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  import type { Table as TableType } from "@tanstack/vue-table";
  import MdiLoading from "~icons/mdi/loading";
  import MdiSelectSearch from "~icons/mdi/select-search";
  import { isSelectionPending } from "~/lib/item-selection";

  const preferences = useViewPreferences();

  defineProps<{
    table: TableType<EntitySummary>;
    locationFlatTree?: FlatTreeItem[];
    loading?: boolean;
    browse?: ItemBrowseView;
  }>();
</script>

<template>
  <div
    v-if="loading"
    role="status"
    aria-live="polite"
    class="flex flex-col items-center gap-2 py-12 text-muted-foreground"
  >
    <MdiLoading class="size-8 animate-spin" aria-hidden="true" />
    <p>{{ $t("components.item.selector.searching") }}</p>
  </div>
  <div v-else-if="table.getRowModel().rows?.length === 0" class="flex flex-col items-center gap-2">
    <MdiSelectSearch class="size-10" />
    <p>{{ $t("items.no_results") }}</p>
  </div>
  <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
    <ItemCard
      v-for="item in table.getRowModel().rows"
      :key="item.original.id"
      :item="item.original"
      :table-row="!browse && preferences.quickActions.enabled ? item : undefined"
      :selection-disabled="isSelectionPending(table)"
      :href="browse?.href(item.original)"
      :details="browse?.details(item.original)"
      :photo-url="browse?.photoUrl"
      :location-flat-tree="locationFlatTree"
    />
  </div>
</template>
