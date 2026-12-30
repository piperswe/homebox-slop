import DotList from "~/components/App/DotList.vue";
import type { Column, ColumnDef } from "@tanstack/vue-table";
import { h, type VNode } from "vue";
import DropdownAction from "./data-table-dropdown.vue";
import { ArrowDown, ArrowUpDown, Check } from "lucide-vue-next";
import Button from "~/components/ui/button/Button.vue";
import { Checkbox } from "~/components/ui/checkbox";
import type { EntitySummary } from "~/lib/api/types/data-contracts";

import Currency from "~/components/global/Currency.vue";
import DateTime from "~/components/global/DateTime.vue";
import { cn } from "~/lib/utils";
import { knownAmount } from "~/lib/money";
import { isSelectionPending } from "~/lib/item-selection";
import { timestampSortValue } from "~/lib/item-table-values";

type Align = "start" | "center" | "end";
const JUSTIFY: Record<Align, string> = { start: "justify-start", center: "justify-center", end: "justify-end" };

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
  // The header text starts, ends or is centred where the values of its column are:
  // the padding of the sort button hangs outside the cell.
  const header =
    (key: string, align: Align = "start") =>
    ({ column }: { column: Column<EntitySummary, unknown> }) => {
      const place = cn("flex w-full items-center whitespace-nowrap", JUSTIFY[align]);
      if (disableSort) return h("div", { class: place }, t(key));
      const sorted = column.getIsSorted(); // 'asc' | 'desc' | false
      const icon = sorted
        ? // points up for ascending
          h(ArrowDown, { class: cn("size-4 transition-transform", sorted === "asc" && "rotate-180") })
        : h(ArrowUpDown, { class: "size-4 opacity-40" });
      return h("div", { class: place }, [
        h(
          Button,
          {
            variant: "ghost",
            class: cn("h-9 px-2", align === "end" ? "-mr-2" : "-ml-2"),
            onClick: () => column.toggleSorting(sorted === "asc"),
          },
          () => (align === "end" ? [icon, t(key)] : [t(key), icon])
        ),
      ]);
    };

  const number = (content: string | VNode) =>
    h("div", { class: "w-full whitespace-nowrap text-right tabular-nums" }, [content]);

  /** A tick, or a dash: "not insured" is a fact and no error. */
  const yesNo = (value: boolean) =>
    h("div", { class: "flex w-full justify-center" }, [
      value
        ? h(Check, { class: "size-4 text-green-600 dark:text-green-500", "aria-hidden": "true" })
        : h("span", { class: "text-muted-foreground", "aria-hidden": "true" }, "—"),
      h("span", { class: "sr-only" }, t(value ? "global.yes" : "global.no")),
    ]);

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
      header: header("items.asset_id"),
      cell: ({ row }) => h("div", { class: "text-sm" }, String(row.getValue("assetId") ?? "")),
    },
    {
      id: "name",
      accessorKey: "name",
      header: header("items.name"),
      cell: ({ row }) => {
        const name = h("span", { class: "min-w-32 text-sm font-medium" }, row.original.name);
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
      header: header("items.quantity", "end"),
      cell: ({ row }) => {
        // A location's quantity means nothing.
        const text = row.original.entityType?.isLocation ? "—" : String(row.getValue("quantity") ?? "");
        return number(text);
      },
    },
    {
      id: "insured",
      accessorKey: "insured",
      header: header("items.insured", "center"),
      cell: ({ row }) => yesNo(row.original.insured),
    },
    {
      id: "purchasePrice",
      accessorFn: row => knownAmount(row.purchasePrice, row.purchasePriceKnown) ?? undefined,
      sortUndefined: "last",
      header: header("items.purchase_price", "end"),
      cell: ({ row }) => number(h(Currency, { amount: row.getValue<number | undefined>("purchasePrice") })),
    },
    {
      id: "estimatedMarketValue",
      accessorFn: row => row.estimatedMarketValue ?? undefined,
      sortUndefined: "last",
      header: header("items.estimated_market_value", "end"),
      cell: ({ row }) => number(h(Currency, { amount: row.getValue<number | undefined>("estimatedMarketValue") })),
    },
    {
      id: "location",
      accessorFn: item => (item.location ?? item.parent)?.name,
      sortingFn: "alphanumeric",
      sortUndefined: "last",
      header: header("items.location"),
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
      header: header("items.archived", "center"),
      cell: ({ row }) => yesNo(row.original.archived),
    },
    {
      id: "createdAt",
      accessorFn: item => timestampSortValue(item.createdAt),
      sortingFn: "basic",
      sortUndefined: "last",
      header: header("items.created_at"),
      cell: ({ row }) =>
        h(
          "div",
          { class: "text-sm" },
          h(DateTime, { date: row.original.createdAt as unknown as Date, datetimeType: "date" })
        ),
    },
    {
      id: "updatedAt",
      accessorFn: item => timestampSortValue(item.updatedAt),
      sortingFn: "basic",
      sortUndefined: "last",
      header: header("items.updated_at"),
      cell: ({ row }) =>
        h(
          "div",
          { class: "text-sm" },
          h(DateTime, { date: row.original.updatedAt as unknown as Date, datetimeType: "date" })
        ),
    },
    {
      id: "actions",
      enableHiding: false,
      header: () => h("span", { class: "sr-only" }, t("components.item.view.table.dropdown.actions")),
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
