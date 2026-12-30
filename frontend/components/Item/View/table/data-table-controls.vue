<script setup lang="ts">
  import type { Table as TableType } from "@tanstack/vue-table";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";

  import Button from "~/components/ui/button/Button.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Label } from "~/components/ui/label";
  import {
    Pagination,
    PaginationEllipsis,
    PaginationFirst,
    PaginationLast,
    PaginationList,
    PaginationListItem,
  } from "@/components/ui/pagination";
  import type { Pagination as PaginationType } from "../pagination";
  import { isSelectionPending } from "~/lib/item-selection";

  const props = defineProps<{
    table: TableType<EntitySummary>;
    dataLength: number;
    /** Offers to select the page, for cards, which have no header row to hold that. */
    selectPage?: boolean;
    /** Off while the results load, when there is no page to choose. */
    paged: boolean;
    externalPagination?: PaginationType;
    /** Top and bottom controls need distinct names for their navigation landmarks. */
    position: "top" | "bottom";
  }>();

  const setPage = (page: number) => {
    if (props.externalPagination) {
      if (page !== props.externalPagination.page) {
        // clear selection and expanded
        if (props.externalPagination.selectionRevision === undefined) props.table.resetRowSelection();
        props.table.resetExpanded();
      }
      props.externalPagination.setPage(page);
    } else {
      props.table.setPageIndex(page - 1);
    }
  };
</script>

<template>
  <div v-if="selectPage || paged" class="flex flex-wrap items-center gap-x-4 gap-y-2">
    <Label v-if="selectPage" class="flex min-h-10 cursor-pointer items-center gap-2 text-sm coarse:min-h-11">
      <Checkbox
        class="size-5"
        data-select-page
        :model-value="
          table.getIsAllPageRowsSelected() ? true : table.getIsSomePageRowsSelected() ? 'indeterminate' : false
        "
        :disabled="isSelectionPending(table) || table.getRowModel().rows.length === 0"
        @update:model-value="table.toggleAllPageRowsSelected(!!$event)"
      />
      {{ $t("components.item.view.selectable.select_page") }}
    </Label>
    <Pagination
      v-if="paged"
      v-slot="{ page }"
      class="mx-auto sm:mr-0"
      :aria-label="
        position === 'bottom'
          ? $t('components.item.view.table.pagination_bottom')
          : $t('components.item.view.table.pagination_top')
      "
      :items-per-page="externalPagination ? externalPagination.pageSize : table.getState().pagination.pageSize"
      :total="externalPagination ? externalPagination.totalSize : dataLength"
      :sibling-count="2"
      :page="externalPagination ? externalPagination.page : table.getState().pagination.pageIndex + 1"
      @update:page="val => setPage(val)"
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
            <Button class="size-10 p-0" :variant="item.value === page ? 'default' : 'outline'">
              {{ item.value }}
            </Button>
          </PaginationListItem>
          <PaginationEllipsis v-else :key="item.type" :index="index" />
        </template>
        <PaginationLast :aria-label="$t('components.item.view.table.last_page')" />
      </PaginationList>
    </Pagination>
  </div>
</template>
