import DotList from "~/components/App/DotList.vue";
import type { Column, ColumnDef } from "@tanstack/vue-table";
import { h } from "vue";
import DropdownAction from "./data-table-dropdown.vue";
import { ArrowDown, ArrowUpDown, Check, X } from "lucide-vue-next";
import Button from "~/components/ui/button/Button.vue";
import { Checkbox } from "~/components/ui/checkbox";
import type { EntitySummary } from "~/lib/api/types/data-contracts";

import Currency from "~/components/global/Currency.vue";
import DateTime from "~/components/global/DateTime.vue";
import { cn } from "~/lib/utils";
import { knownAmount } from "~/lib/money";
import { getSelectedItems, isSelectionPending } from "~/lib/item-selection";
import { timestampSortValue } from "~/lib/item-table-values";

/**
 * Create columns with i18n support.
 * Pass `t` from useI18n() when creating the columns in your component.
 */
export function makeColumns({
  t,
  refresh,
  disableSort,
  details,
}: {
  t: (key: string) => string;
  refresh?: () => void;
  disableSort?: boolean;
  details?: (item: EntitySummary) => string[] | undefined;
}): ColumnDef<EntitySummary>[] {
  const sortable = (column: Column<EntitySummary, unknown>, key: string) => {
    const sortState = column.getIsSorted(); // 'asc' | 'desc' | false
    if (!sortState) {
      // show the neutral up/down icon when not sorted
      return [t(key), h(ArrowUpDown, { class: cn(["ml-2 h-4 w-4 opacity-40", disableSort && "opacity-0"]) })];
    }
    // show a single arrow that points up for asc (rotate-180) and down for desc
    return [
      t(key),
      h(ArrowDown, {
        class: cn([
          "ml-2 h-4 w-4 transition-transform opacity-100",
          sortState === "asc" ? "rotate-180" : "",
          disableSort && "opacity-0",
        ]),
      }),
    ];
  };

  return [
    {
      id: "select",
      header: ({ table }) =>
        h(Checkbox, {
          class: "coarse:m-3.5",
          modelValue: table.getIsAllPageRowsSelected()
            ? true
            : table.getIsSomePageRowsSelected()
              ? "indeterminate"
              : false,
          disabled: isSelectionPending(table) || table.getRowModel().rows.length === 0,
          "onUpdate:modelValue": value => table.toggleAllPageRowsSelected(value === true),
          "aria-label": t("components.item.view.selectable.select_all"),
        }),
      cell: ({ row, table }) =>
        h(Checkbox, {
          class: "coarse:m-3.5",
          modelValue: row.getIsSelected(),
          disabled: isSelectionPending(table),
          "onUpdate:modelValue": value => row.toggleSelected(value === true),
          "aria-label": t("components.item.view.selectable.select_row"),
        }),
      enableHiding: false,
    },
    {
      id: "assetId",
      accessorKey: "assetId",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.asset_id")
        ),
      cell: ({ row }) => h("div", { class: "text-sm" }, String(row.getValue("assetId") ?? "")),
    },
    {
      id: "name",
      accessorKey: "name",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.name")
        ),
      cell: ({ row }) => {
        const name = h("span", { class: "text-sm font-medium" }, row.original.name);
        const detail = details?.(row.original);
        return detail?.length
          ? h("span", { class: "flex flex-col gap-1" }, [
              name,
              h(DotList, { class: "text-xs text-muted-foreground", parts: detail }),
            ])
          : name;
      },
    },
    {
      id: "quantity",
      accessorKey: "quantity",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.quantity")
        ),
      cell: ({ row }) => {
        // A location's quantity means nothing.
        const text = row.original.entityType?.isLocation ? "—" : String(row.getValue("quantity") ?? "");
        return h("div", { class: "text-center" }, text);
      },
    },
    {
      id: "insured",
      accessorKey: "insured",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.insured")
        ),
      cell: ({ row }) => {
        const val = row.getValue("insured");
        return h(
          "div",
          { class: "block mx-auto w-min" },
          val ? h(Check, { class: "h-4 w-4 text-green-500" }) : h(X, { class: "h-4 w-4 text-destructive" })
        );
      },
    },
    {
      id: "purchasePrice",
      accessorFn: row => knownAmount(row.purchasePrice, row.purchasePriceKnown) ?? undefined,
      sortUndefined: "last",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.purchase_price")
        ),
      cell: ({ row }) =>
        h("div", { class: "text-center" }, h(Currency, { amount: row.getValue<number | undefined>("purchasePrice") })),
    },
    {
      id: "estimatedMarketValue",
      accessorFn: row => row.estimatedMarketValue ?? undefined,
      sortUndefined: "last",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.estimated_market_value")
        ),
      cell: ({ row }) => {
        const amount = row.getValue<number | undefined>("estimatedMarketValue");
        return h("div", { class: "text-center" }, h(Currency, { amount }));
      },
    },
    {
      id: "location",
      accessorFn: item => (item.location ?? item.parent)?.name,
      sortingFn: "text",
      sortUndefined: "last",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.location")
        ),
      cell: ({ row }) => {
        const item = row.original as EntitySummary;
        const loc = item.location || item.parent;
        if (loc) {
          // The parent can be an item, which lives under /item, not /location.
          const type = loc.entityType?.isLocation === false ? "item" : "location";
          return h("a", { href: `/${type}/${loc.id}`, class: "hover:underline text-sm" }, loc.name);
        }
        return h("div", { class: "text-sm text-muted-foreground" }, "");
      },
    },
    {
      id: "archived",
      accessorKey: "archived",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.archived")
        ),
      cell: ({ row }) => {
        const val = row.getValue("archived");
        return h(
          "div",
          { class: "block mx-auto w-min" },
          val ? h(Check, { class: "h-4 w-4 text-green-500" }) : h(X, { class: "h-4 w-4 text-destructive" })
        );
      },
    },
    {
      id: "createdAt",
      accessorFn: item => timestampSortValue(item.createdAt),
      sortingFn: "basic",
      sortUndefined: "last",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.created_at")
        ),
      cell: ({ row }) =>
        h(
          "div",
          { class: "text-center text-sm" },
          h(DateTime, { date: row.original.createdAt as unknown as Date, datetimeType: "date" })
        ),
    },
    {
      id: "updatedAt",
      accessorFn: item => timestampSortValue(item.updatedAt),
      sortingFn: "basic",
      sortUndefined: "last",
      header: ({ column }) =>
        h(
          Button,
          {
            variant: "ghost",
            onClick: () => !disableSort && column.toggleSorting(column.getIsSorted() === "asc"),
          },
          () => sortable(column, "items.updated_at")
        ),
      cell: ({ row }) =>
        h(
          "div",
          { class: "text-center text-sm" },
          h(DateTime, { date: row.original.updatedAt as unknown as Date, datetimeType: "date" })
        ),
    },
    {
      id: "actions",
      enableHiding: false,
      header: ({ table }) => {
        const selectedCount = getSelectedItems(table).length;
        return h(
          "div",
          {
            class: [
              "relative inline-flex items-center",
              selectedCount === 0 ? "opacity-50 pointer-events-none" : "",
            ].join(" "),
          },
          [
            h(DropdownAction, {
              multi: { columns: table.getAllColumns() },
              onExpand: () => {
                table.getSelectedRowModel().rows.forEach(row => row.toggleExpanded());
              },
              view: "table",
              onRefresh: () => refresh?.(),
              table,
            }),
            selectedCount > 0 &&
              h(
                "span",
                {
                  class: "-right-1 -top-1 absolute flex size-4",
                },
                h(
                  "span",
                  {
                    class:
                      "relative flex size-4 items-center justify-center rounded-full bg-primary p-1 text-primary-foreground text-xs pointer-events-none whitespace-nowrap",
                  },
                  String(selectedCount)
                )
              ),
          ]
        );
      },
      cell: ({ row, table }) => {
        const item = row.original;
        return h(
          "div",
          { class: "relative" },
          h(DropdownAction, {
            item,
            onExpand: row.toggleExpanded,
            view: "table",
            onRefresh: () => refresh?.(),
            table,
          })
        );
      },
    },
  ];
}
