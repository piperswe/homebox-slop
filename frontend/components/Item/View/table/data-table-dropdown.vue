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
    /**
     * The menu acts on the table's selection. It holds what the bar for the
     * selection has no button for.
     */
    multi?: boolean;
    view: "table" | "card";
    table: Table<EntitySummary>;
    /**
     * Listens to `@refresh`. Called as a function: an action can end after the menu is
     * gone with its row or the bar, and a component that is gone emits nothing.
     */
    onRefresh?: () => void;
  }>();

  const emit = defineEmits<{
    (e: "expand"): void;
  }>();

  const resetSelection = () => {
    props.table.resetRowSelection();
    props.table.resetExpanded();
    props.onRefresh?.();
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

  const expand = () => {
    if (props.multi) props.table.getSelectedRowModel().rows.forEach(row => row.toggleExpanded());
    else emit("expand");
  };

  const run = async (action: Promise<boolean>) => {
    if (await action) {
      resetSelection();
    }
  };
</script>

<template>
  <DropdownMenu v-model:open="menuOpen">
    <DropdownMenuTrigger as-child>
      <slot name="trigger" :disabled="blocked">
        <Button :disabled="blocked" variant="ghost" class="size-8 p-0 hover:bg-primary hover:text-primary-foreground">
          <span class="sr-only">{{ t("components.item.view.table.dropdown.open_menu") }}</span>
          <MoreHorizontal class="size-4" />
        </Button>
      </slot>
    </DropdownMenuTrigger>
    <DropdownMenuContent v-if="!blocked" align="end">
      <template v-if="!multi">
        <DropdownMenuLabel>{{ t("components.item.view.table.dropdown.actions") }}</DropdownMenuLabel>
        <DropdownMenuSeparator />
      </template>
      <DropdownMenuItem v-if="item" as-child>
        <NuxtLink :to="`/${item.entityType?.isLocation ? 'location' : 'item'}/${item.id}`" class="hover:underline">
          {{ t("components.item.view.table.dropdown.view_item") }}
        </NuxtLink>
      </DropdownMenuItem>
      <DropdownMenuItem v-if="multi && !isMultiPage()" @click="act(openMultiTab)">
        {{ t("components.item.view.table.dropdown.open_tabs") }}
      </DropdownMenuItem>
      <DropdownMenuItem v-if="view === 'table'" @click="act(expand)">
        {{ t("components.item.view.table.dropdown.toggle_expand") }}
      </DropdownMenuItem>
      <DropdownMenuSeparator v-if="!multi || view === 'table' || !isMultiPage()" />
      <!-- change location -->
      <DropdownMenuItem v-if="!multi" v-write-guard @click="act(items => changeLocation(items, resetSelection))">
        {{ t("components.item.view.bulk_bar.move") }}
      </DropdownMenuItem>
      <!-- change tags -->
      <DropdownMenuItem v-if="!multi" v-write-guard @click="act(items => changeTags(items, resetSelection))">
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
        {{ t("global.duplicate") }}
      </DropdownMenuItem>
      <!-- quick print (default template and server label printer configured) -->
      <DropdownMenuItem
        v-if="isQuickPrintAvailable && canPrint()"
        :disabled="isQuickPrinting"
        @click="act(items => handleQuickPrint(items.map(item => item.id)))"
      >
        {{ t("components.item.view.table.dropdown.quick_print_item") }}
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
      <DropdownMenuItem
        v-if="!multi && canSetArchived(true)"
        v-write-guard
        @click="act(items => run(setArchived(items, true)))"
      >
        {{ t("components.item.view.bulk_bar.archive") }}
      </DropdownMenuItem>
      <DropdownMenuItem
        v-if="!multi && canSetArchived(false)"
        v-write-guard
        @click="act(items => run(setArchived(items, false)))"
      >
        {{ t("components.item.view.bulk_bar.restore") }}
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
      <template v-if="!multi">
        <DropdownMenuSeparator />
        <DropdownMenuItem v-write-guard variant="destructive" @click="act(items => run(deleteItems(items)))">
          {{ t("global.delete") }}
        </DropdownMenuItem>
      </template>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
