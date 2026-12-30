<script setup lang="ts">
  import { MoreHorizontal } from "lucide-vue-next";
  import { Button } from "@/components/ui/button";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuTrigger,
    DropdownMenuSeparator,
  } from "@/components/ui/dropdown-menu";
  import type { SelectionItem, ItemTableMeta } from "~/lib/item-selection";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  import type { Column, Table } from "@tanstack/vue-table";
  import { useI18n } from "vue-i18n";
  import { toast } from "~/components/ui/sonner";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { formatValueAsCsvField } from "~/lib/utils";
  import { tableExportValue } from "~/lib/item-table-values";
  import { downloadBlob } from "~/lib/share";
  import { getSelectedItems, isSelectionPending, needsArchiveChange, spansPages } from "~/lib/item-selection";

  const { t } = useI18n();
  const confirm = useConfirm();
  const { setArchived, deleteItems, duplicateItems, changeLocation, changeTags } = useItemBulkActions();
  const preferences = useViewPreferences();
  const { openDialog } = useDialog();
  const { isQuickPrintAvailable, quickPrintItems } = useQuickPrint();

  const isQuickPrinting = ref(false);

  async function handleQuickPrint(itemIds: string[]) {
    isQuickPrinting.value = true;
    try {
      const success = await quickPrintItems(itemIds);
      if (success) {
        toast.success(t("components.item.view.table.dropdown.quick_print_success"));
      } else {
        // Should not happen if isQuickPrintAvailable is true, but fallback to dialog
        openDialog(DialogID.PrintLabelTemplate, { params: { itemIds } });
      }
    } catch (e) {
      toast.error(t("components.item.view.table.dropdown.quick_print_failed"), {
        description: (e as Error).message,
      });
    } finally {
      isQuickPrinting.value = false;
    }
  }

  const props = defineProps<{
    item?: EntitySummary;
    /** Set for the bulk menu, which acts on the table's selection. */
    multi?: {
      columns: Column<EntitySummary>[];
    };
    view: "table" | "card";
    table: Table<EntitySummary>;
  }>();

  const emit = defineEmits<{
    (e: "expand"): void;
    (e: "refresh"): void;
  }>();

  const resetSelection = () => {
    props.table.resetRowSelection();
    props.table.resetExpanded();
    emit("refresh");
  };

  const openMultiTab = async (items: SelectionItem[]) => {
    if (!preferences.value.shownMultiTabWarning) {
      // TODO: add warning with link to docs and just improve this
      const { isCanceled } = await confirm.open({
        title: t("confirm.open_tabs"),
        message: t("components.item.view.table.dropdown.open_multi_tab_warning"),
        tone: "default",
        href: "https://homebox.software/en/user-guide/tips-tricks#open-multiple-items-in-new-tabs",
      });
      if (isCanceled) {
        return;
      }
      preferences.value.shownMultiTabWarning = true;
    }

    items.forEach(item => window.open(`/${item.entityType?.isLocation ? "location" : "item"}/${item.id}`, "_blank"));
  };

  const downloadCsv = (items: EntitySummary[], columns: Column<EntitySummary>[]) => {
    // get enabled columns
    const enabledColumns = columns.filter(c => c.id !== undefined && c.getIsVisible() && c.getCanHide()).map(c => c.id);

    // create CSV header (escaped)
    const header = enabledColumns.map(formatValueAsCsvField).join(",");

    // map each item to a row matching enabled columns order, escaping each field
    const rows = items.map(item =>
      enabledColumns.map(col => formatValueAsCsvField(tableExportValue(item, col))).join(",")
    );

    const csv = [header, ...rows].join("\n");
    const blob = new Blob([csv], { type: "text/csv" });
    downloadBlob(blob, "items.csv");
  };

  const downloadJson = (items: EntitySummary[], columns: Column<EntitySummary>[]) => {
    // get enabled columns
    const enabledColumns = columns.filter(c => c.id !== undefined && c.getIsVisible() && c.getCanHide()).map(c => c.id);

    // map each item to an object with only enabled columns
    const data = items.map(item => {
      const obj: Record<string, unknown> = {};
      enabledColumns.forEach(col => {
        obj[col] = tableExportValue(item, col);
      });
      return obj;
    });

    const exportObj = {
      headers: enabledColumns,
      data,
    };

    const json = JSON.stringify(exportObj, null, 2);
    const blob = new Blob([json], { type: "application/json" });
    downloadBlob(blob, "items.json");
  };

  const targets = () => (props.multi ? getSelectedItems(props.table) : props.item ? [props.item] : []);
  const blocked = computed(() => targets().length === 0 || (!!props.multi && isSelectionPending(props.table)));
  const menuOpen = ref(false);
  watch(
    blocked,
    value => {
      if (value) menuOpen.value = false;
    },
    { flush: "sync" }
  );
  const act = (action: (items: SelectionItem[]) => unknown) => {
    if (!blocked.value) action(targets());
  };
  async function exportSelection(download: typeof downloadCsv) {
    if (blocked.value) return;
    const ids = targets().map(item => item.id);
    const meta = props.table.options.meta as ItemTableMeta | undefined;
    const snapshot = meta?.allMatching();
    const rows = snapshot
      ? await meta?.exportRows?.().catch(() => null)
      : props.item
        ? [props.item]
        : props.table.getSelectedRowModel().rows.map(row => row.original);
    const byId = new Map(rows?.map(row => [row.id, row]));
    if (!rows || snapshot !== meta?.allMatching() || blocked.value || ids.some(id => !byId.has(id))) {
      toast.error(t("components.item.view.bulk_bar.results_changed"));
      return;
    }
    download(
      ids.map(id => byId.get(id)!),
      props.table.getAllLeafColumns()
    );
  }
  const isMultiPage = () => !!props.multi && spansPages(props.table);
  // The server renders at most this many labels at once.
  const MAX_PRINT_ENTRIES = 500;
  const canPrint = () => !blocked.value && targets().length <= MAX_PRINT_ENTRIES;
  const canSetArchived = (archived: boolean) => needsArchiveChange(targets(), archived).length > 0;

  const run = async (action: Promise<boolean>) => {
    if (await action) {
      resetSelection();
    }
  };
</script>

<template>
  <DropdownMenu v-model:open="menuOpen">
    <DropdownMenuTrigger as-child>
      <Button
        :disabled="blocked"
        :variant="view === 'table' ? 'ghost' : 'outline'"
        class="size-8 p-0 hover:bg-primary hover:text-primary-foreground"
      >
        <span class="sr-only">{{ t("components.item.view.table.dropdown.open_menu") }}</span>
        <MoreHorizontal class="size-4" />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent v-if="!blocked" align="end">
      <DropdownMenuLabel>{{ t("components.item.view.table.dropdown.actions") }}</DropdownMenuLabel>
      <DropdownMenuSeparator />
      <DropdownMenuItem v-if="item" as-child>
        <NuxtLink :to="`/${item.entityType?.isLocation ? 'location' : 'item'}/${item.id}`" class="hover:underline">
          {{ t("components.item.view.table.dropdown.view_item") }}
        </NuxtLink>
      </DropdownMenuItem>
      <DropdownMenuItem v-if="multi && !isMultiPage()" @click="act(openMultiTab)">
        {{ t("components.item.view.table.dropdown.view_items") }}
      </DropdownMenuItem>
      <DropdownMenuItem v-if="view === 'table'" @click="act(() => $emit('expand'))">
        {{ t("components.item.view.table.dropdown.toggle_expand") }}
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <!-- change location -->
      <DropdownMenuItem v-write-guard @click="act(items => changeLocation(items, resetSelection))">
        {{ t("components.item.view.table.dropdown.change_location") }}
      </DropdownMenuItem>
      <!-- change tags -->
      <DropdownMenuItem v-write-guard @click="act(items => changeTags(items, resetSelection))">
        {{ t("components.item.view.table.dropdown.change_tags") }}
      </DropdownMenuItem>
      <!-- maintenance -->
      <!-- one unthrottled request per entry, so not offered beyond the listed page -->
      <DropdownMenuItem
        v-if="!isMultiPage()"
        v-write-guard
        @click="
          act(items =>
            openDialog(DialogID.EditMaintenance, {
              params: {
                type: 'create',
                itemId: multi ? items.map(item => item.id) : items[0]!.id,
              },
              onClose: result => {
                if (result) {
                  toast.success(t('components.item.view.table.dropdown.create_maintenance_success'));
                }
              },
            })
          )
        "
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.create_maintenance_selected")
            : t("components.item.view.table.dropdown.create_maintenance_item")
        }}
      </DropdownMenuItem>
      <!-- duplicate -->
      <DropdownMenuItem
        v-write-guard
        @click="act(items => run(duplicateItems(items, { confirmFirst: isMultiPage() })))"
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.duplicate_selected")
            : t("components.item.view.table.dropdown.duplicate_item")
        }}
      </DropdownMenuItem>
      <!-- quick print (default template and server label printer configured) -->
      <DropdownMenuItem
        v-if="isQuickPrintAvailable && canPrint()"
        :disabled="isQuickPrinting"
        @click="act(items => handleQuickPrint(items.map(item => item.id)))"
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.quick_print_selected")
            : t("components.item.view.table.dropdown.quick_print_item")
        }}
      </DropdownMenuItem>
      <!-- print labels (with dialog) -->
      <DropdownMenuItem
        v-if="canPrint()"
        @click="
          act(items =>
            openDialog(DialogID.PrintLabelTemplate, {
              params: { itemIds: items.map(item => item.id) },
            })
          )
        "
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.print_labels_selected")
            : t("components.item.view.table.dropdown.print_label_item")
        }}
      </DropdownMenuItem>
      <!-- archive / restore -->
      <DropdownMenuItem v-if="canSetArchived(true)" v-write-guard @click="act(items => run(setArchived(items, true)))">
        {{
          multi
            ? t("components.item.view.table.dropdown.archive_selected")
            : t("components.item.view.table.dropdown.archive_item")
        }}
      </DropdownMenuItem>
      <DropdownMenuItem
        v-if="canSetArchived(false)"
        v-write-guard
        @click="act(items => run(setArchived(items, false)))"
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.restore_selected")
            : t("components.item.view.table.dropdown.restore_item")
        }}
      </DropdownMenuItem>
      <!-- download -->
      <DropdownMenuSeparator v-if="multi && view === 'table'" />
      <DropdownMenuItem v-if="multi && view === 'table'" @click="exportSelection(downloadCsv)">
        {{ t("components.item.view.table.dropdown.download_csv") }}
      </DropdownMenuItem>
      <DropdownMenuItem v-if="multi && view === 'table'" @click="exportSelection(downloadJson)">
        {{ t("components.item.view.table.dropdown.download_json") }}
      </DropdownMenuItem>
      <!-- delete -->
      <DropdownMenuSeparator />
      <DropdownMenuItem v-write-guard variant="destructive" @click="act(items => run(deleteItems(items)))">
        {{
          multi
            ? t("components.item.view.table.dropdown.delete_selected")
            : t("components.item.view.table.dropdown.delete_item")
        }}
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
