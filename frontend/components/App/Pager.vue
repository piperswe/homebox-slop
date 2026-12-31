<script setup lang="ts">
  import Button from "~/components/ui/button/Button.vue";
  import {
    Pagination,
    PaginationEllipsis,
    PaginationFirst,
    PaginationLast,
    PaginationList,
    PaginationListItem,
  } from "@/components/ui/pagination";

  /** The page numbers of a list. Give it an `aria-label` when the page has another one. */
  defineProps<{ page: number; total: number; pageSize: number }>();
  const emit = defineEmits<{ "update:page": [page: number] }>();
</script>

<template>
  <Pagination
    v-slot="{ page: current }"
    :aria-label="$t('components.item.view.table.pagination_bottom')"
    :items-per-page="pageSize"
    :total="total"
    :sibling-count="2"
    :page="page"
    @update:page="emit('update:page', $event)"
  >
    <PaginationList v-slot="{ items: pageItems }" class="flex items-center gap-1">
      <PaginationFirst :aria-label="$t('components.item.view.table.first_page')" />
      <template v-for="(item, index) in pageItems">
        <PaginationListItem
          v-if="item.type === 'page'"
          :key="index"
          :value="item.value"
          :aria-label="$t('components.item.view.table.page_number', { page: item.value })"
          as-child
        >
          <Button class="size-10 p-0" :variant="item.value === current ? 'default' : 'outline'">
            {{ item.value }}
          </Button>
        </PaginationListItem>
        <PaginationEllipsis v-else :key="item.type" :index="index" />
      </template>
      <PaginationLast :aria-label="$t('components.item.view.table.last_page')" />
    </PaginationList>
  </Pagination>
</template>
