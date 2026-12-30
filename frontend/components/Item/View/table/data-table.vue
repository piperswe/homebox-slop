<script setup lang="ts" generic="TData, TValue">
  import BaseCard from "@/components/Base/Card.vue";
  import type { ColumnDef, SortingState, VisibilityState, ExpandedState } from "@tanstack/vue-table";
  import {
    getCoreRowModel,
    getPaginationRowModel,
    getSortedRowModel,
    getExpandedRowModel,
    useVueTable,
  } from "@tanstack/vue-table";

  import { camelToSnakeCase, valueUpdater } from "@/lib/utils";

  import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import Button from "~/components/ui/button/Button.vue";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import MdiArrowDown from "~icons/mdi/arrow-down";
  import MdiArrowUp from "~icons/mdi/arrow-up";
  import Checkbox from "~/components/ui/checkbox/Checkbox.vue";
  import Label from "~/components/ui/label/Label.vue";
  import type { SelectionItem, ItemTableMeta } from "~/lib/item-selection";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";

  import TableView from "./table-view.vue";
  import CardView from "./card-view.vue";
  import DataTableControls from "./data-table-controls.vue";
  import BulkActionBar from "./bulk-action-bar.vue";
  import { matchesListing, pruneSelection } from "~/lib/item-selection";
  import { toast } from "~/components/ui/sonner";
  import { useI18n } from "vue-i18n";
  import type { ItemBrowseView } from "../browse";
  import type { Pagination } from "../pagination";
  import { PAGE_SIZES } from "~/lib/list-settings";
  import { normalizeTableHeaders } from "~/lib/item-table-preferences";
  import Switch from "~/components/ui/switch/Switch.vue";

  const props = defineProps<{
    columns: ColumnDef<EntitySummary, TValue>[];
    data: EntitySummary[];
    disableControls?: boolean;
    view: "table" | "card";
    locationFlatTree?: FlatTreeItem[];
    externalPagination?: Pagination;
    loading?: boolean;
    browse?: ItemBrowseView;
  }>();

  const emit = defineEmits<{
    (e: "refresh"): void;
  }>();

  const { t } = useI18n();

  const preferences = useViewPreferences();
  const defaultVisible = ["name", "quantity", "insured", "purchasePrice"];
  const tableHeaders = computed(() =>
    normalizeTableHeaders(
      props.columns.filter(c => c.enableHiding !== false && c.id).map(c => c.id!),
      preferences.value.tableHeaders,
      defaultVisible
    )
  );

  const sorting = ref<SortingState>([]);
  const columnOrder = ref<string[]>([
    "select",
    ...(tableHeaders.value ? tableHeaders.value.map(h => h.value) : []),
    "actions",
  ]);
  const columnVisibility = ref<VisibilityState>(
    tableHeaders.value?.reduce((acc, h) => ({ ...acc, [h.value]: h.enabled }), {})
  );
  const rowSelection = ref<Record<string, boolean>>({});
  // A complete matching snapshot, retained while the user selects/deselects
  // individual rows. rowSelection includes IDs from every matching page.
  const allMatching = shallowRef<(SelectionItem | EntitySummary)[] | null>(null);
  const selectingAll = ref(false);
  const expanded = ref<ExpandedState>({});
  const pagination = ref({
    pageIndex: 0,
    pageSize: preferences.value.itemsPerTablePage || 12,
  });

  watch(tableHeaders, headers => {
    columnOrder.value = ["select", ...headers.map(h => h.value), "actions"];
    columnVisibility.value = Object.fromEntries(headers.map(h => [h.value, h.enabled]));
  });
  watch(
    () => preferences.value.itemsPerTablePage,
    size => {
      if (PAGE_SIZES.includes(size) && pagination.value.pageSize !== size) {
        pagination.value = { pageIndex: 0, pageSize: size };
      }
    }
  );
  watch(
    () => pagination.value.pageSize,
    newSize => {
      if (preferences.value.itemsPerTablePage !== newSize) preferences.value.itemsPerTablePage = newSize;
    }
  );

  const table = useVueTable<EntitySummary>({
    manualSorting: !!props.externalPagination?.setSorting,
    manualPagination: !!props.externalPagination || !!props.browse,
    // Selection follows the item, not its position, when the list changes underneath it.
    getRowId: row => row.id,
    meta: {
      allMatching: () => allMatching.value,
      exportRows: async () => {
        // Manual detail selections retain full rows across pages. Select-all
        // also includes ID-only matches that may still need a listing read.
        if (props.externalPagination?.selectionRevision !== undefined && allMatching.value) {
          const current = new Map(props.data.map(row => [row.id, row]));
          const rows = allMatching.value
            .filter(row => rowSelection.value[row.id])
            .map(row => current.get(row.id) ?? row);
          if (rows.every((row): row is EntitySummary => "name" in row)) return rows;
        }
        return props.externalPagination?.fetchExportRows?.() ?? null;
      },
      selectionPending: () => selectingAll.value || !!props.loading,
    } satisfies ItemTableMeta,

    get data() {
      return props.data;
    },
    get columns() {
      return props.columns;
    },

    getCoreRowModel: getCoreRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getExpandedRowModel: getExpandedRowModel(),

    onSortingChange: update => {
      const external = props.externalPagination;
      if (!external?.setSorting) return valueUpdater(update, sorting);
      external.setSorting(typeof update === "function" ? update(external.sorting ?? []) : update);
    },
    onColumnVisibilityChange: updaterOrValue => valueUpdater(updaterOrValue, columnVisibility),
    onRowSelectionChange: updaterOrValue => {
      const next = typeof updaterOrValue === "function" ? updaterOrValue(rowSelection.value) : updaterOrValue;
      const empty = !Object.values(next).some(Boolean);
      // Clearing is allowed even while loading (it cancels a pending select-all).
      // Never accept a stale/hidden row from a pending result set.
      if ((selectingAll.value || props.loading) && !empty) return;
      rowSelection.value = next;
      if (empty) allMatching.value = null;
      else if (props.externalPagination?.selectionRevision !== undefined) {
        // Keep the fields needed for confirmations even after leaving this page.
        const selected = new Map((allMatching.value ?? []).filter(row => next[row.id]).map(row => [row.id, row]));
        for (const row of props.data) if (next[row.id]) selected.set(row.id, row);
        allMatching.value = [...selected.values()];
      }
    },
    onExpandedChange: updaterOrValue => valueUpdater(updaterOrValue, expanded),
    onColumnOrderChange: updaterOrValue => valueUpdater(updaterOrValue, columnOrder),
    onPaginationChange: updaterOrValue => valueUpdater(updaterOrValue, pagination),

    state: {
      get sorting() {
        return props.externalPagination?.sorting ?? sorting.value;
      },
      get columnVisibility() {
        return columnVisibility.value;
      },
      get rowSelection() {
        return rowSelection.value;
      },
      get expanded() {
        return expanded.value;
      },
      get columnOrder() {
        return columnOrder.value;
      },
      get pagination() {
        return pagination.value;
      },
    },
  });

  watch(
    () => props.externalPagination?.selectionRevision,
    () => table.resetRowSelection()
  );
  watch(
    () => props.data,
    data => {
      if (props.externalPagination?.selectionRevision !== undefined) return;
      if (allMatching.value !== null) {
        // Off-page membership is no longer proven after any result replacement.
        // Clear the entire selection rather than silently retaining only page IDs.
        allMatching.value = null;
        rowSelection.value = {};
        return;
      }
      rowSelection.value = pruneSelection(
        rowSelection.value,
        data.map(item => item.id)
      );
    }
  );

  const selectAll = async () => {
    if (selectingAll.value || props.loading) return;
    const external = props.externalPagination;
    const fetchAllMatching = external?.fetchAllMatching;
    if (!fetchAllMatching) {
      table.toggleAllRowsSelected(true);
      allMatching.value = props.data.map(({ id, archived, entityType }) => ({ id, archived, entityType }));
      return;
    }

    const data = props.data;
    const selection = rowSelection.value;
    const total = external.totalSize;
    selectingAll.value = true;
    let items: SelectionItem[] | null;
    try {
      items = await fetchAllMatching();
    } finally {
      selectingAll.value = false;
    }

    // The results or the selection changed while loading, so these may not be what the user sees.
    if (!items || props.loading || data !== props.data || selection !== rowSelection.value) {
      return;
    }

    // Someone else changed the matches since they were listed: show the new ones before acting on them.
    if (!matchesListing(items, data, total)) {
      toast.error(t("components.item.view.bulk_bar.results_changed"));
      table.resetRowSelection();
      emit("refresh");
      return;
    }

    rowSelection.value = Object.fromEntries(items.map(item => [item.id, true]));
    allMatching.value = items;
  };

  const persistHeaders = () => {
    const headers = columnOrder.value.flatMap(id => {
      const column = table.getColumn(id);
      return column?.getCanHide() ? [{ value: id as keyof EntitySummary, enabled: column.getIsVisible() }] : [];
    });

    preferences.value.tableHeaders = headers;
  };

  const moveHeader = (from: number, to: number) => {
    // Only allow moving between the first and last index (excluding 'select' and 'actions')
    const start = 1; // index of 'select'
    const end = columnOrder.value.length - 2; // index before 'actions'

    if (from < start || from > end || to < start || to > end || from === to) return;

    const order = [...columnOrder.value];
    const [moved] = order.splice(from, 1);
    order.splice(to, 0, moved!);
    columnOrder.value = order;

    persistHeaders();
  };

  const toggleHeader = (id: string) => {
    const header = table
      .getAllColumns()
      .filter(column => column.getCanHide())
      .find(h => h.id === id);
    if (header) {
      header.toggleVisibility();
    }

    persistHeaders();
  };

  const scrollToTop = () => {
    window.scrollTo({ top: 0, behavior: "smooth" });
  };

  watch(() => pagination.value.pageIndex, scrollToTop);
  watch(() => props.externalPagination?.page, scrollToTop);
</script>

<template>
  <div>
    <Dialog :dialog-id="DialogID.ItemTableSettings">
      <DialogContent class="max-h-dvh overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{{ $t("components.item.view.table.table_settings") }}</DialogTitle>
        </DialogHeader>

        <div class="flex flex-col gap-4">
          <div v-if="props.view === 'table'" class="flex flex-col gap-2">
            <div>{{ $t("components.item.view.table.headers") }}</div>
            <div class="flex flex-col">
              <div
                v-for="(colId, i) in columnOrder.slice(1, columnOrder.length - 1)"
                :key="colId"
                class="flex flex-row items-center gap-1"
              >
                <Button
                  size="icon"
                  class="size-6 coarse:size-11"
                  variant="ghost"
                  :disabled="i === 0"
                  :aria-label="$t('global.move_up')"
                  @click="moveHeader(i + 1, i)"
                >
                  <MdiArrowUp />
                </Button>
                <Button
                  size="icon"
                  class="size-6 coarse:size-11"
                  variant="ghost"
                  :disabled="i === columnOrder.length - 3"
                  :aria-label="$t('global.move_down')"
                  @click="moveHeader(i + 1, i + 2)"
                >
                  <MdiArrowDown />
                </Button>
                <Checkbox
                  :id="colId"
                  class="coarse:ml-3.5"
                  :model-value="table.getColumn(colId)?.getIsVisible()"
                  @update:model-value="toggleHeader(colId)"
                />
                <label class="text-sm" :for="colId">
                  {{ $t(`items.${camelToSnakeCase(colId)}`) }}
                </label>
              </div>
            </div>
          </div>

          <div v-if="!browse" class="flex flex-col gap-2">
            <Label>
              {{ $t("components.item.view.table.rows_per_page") }}
            </Label>
            <Select :model-value="pagination.pageSize" @update:model-value="val => table.setPageSize(Number(val))">
              <SelectTrigger :aria-label="$t('components.item.view.table.rows_per_page')">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="size in PAGE_SIZES" :key="size" :value="size">{{ size }}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <Label v-if="!browse" class="flex w-fit items-center gap-2 text-sm">
            <Switch v-model="preferences.quickActions.enabled" />
            {{ $t("components.item.view.table.quick_actions") }}
          </Label>
        </div>
      </DialogContent>
    </Dialog>
    <BaseCard v-if="props.view === 'table'">
      <div v-if="!props.disableControls && !props.loading" class="border-b p-3">
        <DataTableControls
          position="top"
          :settings-only="!!browse && !externalPagination"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
      <div>
        <TableView :table="table" :columns="columns" :loading="props.loading" :item-href="browse?.href" />
      </div>
      <div v-if="(!browse || externalPagination) && !props.disableControls && !props.loading" class="border-t p-3">
        <DataTableControls
          position="bottom"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
    </BaseCard>
    <div v-else>
      <div v-if="(!browse || externalPagination) && !props.disableControls && !props.loading" class="pb-2">
        <DataTableControls
          position="top"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
      <CardView
        :browse="browse"
        :table="table"
        :location-flat-tree="locationFlatTree"
        :loading="props.loading"
        @refresh="$emit('refresh')"
      />
      <div v-if="(!browse || externalPagination) && !props.disableControls && !props.loading" class="pt-2">
        <DataTableControls
          position="bottom"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
    </div>
    <BulkActionBar
      v-if="!browse && !props.disableControls"
      :table="table"
      :hidden="props.loading"
      :total="externalPagination ? externalPagination.totalSize : data.length"
      :can-select-all="!externalPagination || !!externalPagination.fetchAllMatching"
      :selecting-all="selectingAll"
      @select-all="selectAll"
      @refresh="$emit('refresh')"
    />
  </div>
</template>
