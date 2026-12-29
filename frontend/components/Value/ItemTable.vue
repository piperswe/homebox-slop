<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import ValueItemTags from "~/components/Value/ItemTags.vue";
  import { useResizeFrame } from "~/composables/use-resize-frame";
  import type { Index, InventoryRow } from "~~/lib/value/model";

  defineProps<{
    index: Index;
    rows: InventoryRow[];
    money: (value: number) => string;
  }>();

  const emit = defineEmits<{ tag: [id: string] }>();

  const { t } = useI18n();

  // Six columns need a desktop. Below that the value would be out of view, so
  // the other details go under the item name.
  const breakpoints = useBreakpoints();
  const wide = computed(() => breakpoints.xxl);

  // With large text on a small phone even two columns are too many.
  const MIN_COLUMNS_REM = 14;
  const wrapper = ref<HTMLElement>();
  const stacked = ref(false);
  useResizeFrame([wrapper], () => {
    const rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
    stacked.value = !!wrapper.value && wrapper.value.clientWidth < MIN_COLUMNS_REM * rem;
  });

  // The amount never wraps, so on a phone the item needs all the room it can get.
  const headPadding = computed(() => (wide.value ? "" : "px-1 sm:px-4"));
  const cellPadding = computed(() => (wide.value ? "" : "px-1 py-3 sm:p-4"));

  const showsRecord = (row: InventoryRow) => row.kind !== "with-sub-items";
  const asOfText = (row: InventoryRow) => (row.asOf && fmtDate(row.asOf, "long")) || "—";
  const purchasePriceText = (row: InventoryRow) =>
    row.kind === "with-sub-items" ? t("value.table.includes_purchase_prices") : t("value.table.purchase_price");
</script>

<template>
  <div ref="wrapper" class="overflow-x-auto">
    <Table :class="wide ? 'min-w-[44rem]' : ''">
      <TableHeader>
        <TableRow>
          <TableHead :class="headPadding">{{ $t("value.table.item") }}</TableHead>
          <template v-if="wide">
            <TableHead>{{ $t("value.table.location") }}</TableHead>
            <TableHead>{{ $t("value.table.tags") }}</TableHead>
            <TableHead class="whitespace-nowrap text-right">{{ $t("value.table.quantity") }}</TableHead>
          </template>
          <TableHead v-if="!stacked" class="whitespace-nowrap text-right" :class="headPadding">
            {{ $t("value.table.value") }}
          </TableHead>
          <TableHead v-if="wide">{{ $t("value.table.as_of") }}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        <TableRow v-for="row in rows" :key="row.key">
          <TableCell :compact="!wide" class="font-medium" :class="[cellPadding, { 'w-full': !wide }]">
            <div class="min-w-0" :class="{ 'w-full': !wide }">
              <NuxtLink :to="`/item/${row.item.id}`" class="hover:underline">{{ row.item.name }}</NuxtLink>
              <span
                v-if="row.kind === 'with-sub-items'"
                class="mt-0.5 block w-fit rounded bg-secondary px-1.5 py-0.5 text-xs font-medium text-secondary-foreground"
              >
                {{ $t("value.table.with_sub_items") }}
              </span>
              <span v-else-if="row.kind === 'item-only'" class="mt-0.5 block text-xs font-normal text-muted-foreground">
                {{ $t("value.table.item_only") }}
              </span>
              <p v-if="stacked" class="mt-1 tabular-nums">
                {{ $t("value.table.value") }}:
                <span class="whitespace-nowrap">{{ row.value != null ? money(row.value) : "—" }}</span>
                <span v-if="row.fromPurchasePrice" class="block text-xs font-normal text-muted-foreground">
                  {{ purchasePriceText(row) }}
                </span>
              </p>
              <div v-if="!wide" class="mt-1 space-y-1 text-xs font-normal text-muted-foreground">
                <p v-if="index.locationPath(row.item.locationId)">{{ index.locationPath(row.item.locationId) }}</p>
                <p v-if="showsRecord(row)" class="flex flex-wrap gap-x-3">
                  <span>{{ $t("value.table.quantity") }}: {{ row.item.quantity }}</span>
                  <span v-if="row.asOf">{{ $t("value.table.as_of") }}: {{ asOfText(row) }}</span>
                </p>
                <!-- Without containment, a chip that does not wrap would widen the table. -->
                <ValueItemTags
                  :index="index"
                  :tag-ids="row.item.tagIds"
                  class="w-full [contain:inline-size]"
                  @tag="emit('tag', $event)"
                />
              </div>
            </div>
          </TableCell>
          <template v-if="wide">
            <TableCell class="text-muted-foreground">{{ index.locationPath(row.item.locationId) || "—" }}</TableCell>
            <TableCell>
              <ValueItemTags :index="index" :tag-ids="row.item.tagIds" class="max-w-64" @tag="emit('tag', $event)" />
            </TableCell>
            <TableCell class="text-right">
              <span v-if="showsRecord(row)" class="ml-auto">{{ row.item.quantity }}</span>
            </TableCell>
          </template>
          <!-- An unknown value is not zero. -->
          <TableCell
            v-if="!stacked"
            :compact="!wide"
            class="whitespace-nowrap text-right tabular-nums"
            :class="[cellPadding, { 'align-top': !wide }]"
          >
            <div class="w-full">
              <span :class="{ 'font-semibold': row.kind === 'with-sub-items' }">
                {{ row.value != null ? money(row.value) : "—" }}
              </span>
              <span
                v-if="row.fromPurchasePrice"
                class="mt-0.5 block whitespace-normal text-xs font-normal text-muted-foreground"
              >
                {{ purchasePriceText(row) }}
              </span>
            </div>
          </TableCell>
          <TableCell v-if="wide" class="whitespace-nowrap">
            <span v-if="showsRecord(row)">{{ asOfText(row) }}</span>
          </TableCell>
        </TableRow>
      </TableBody>
    </Table>
  </div>
</template>
