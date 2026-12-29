<script setup lang="ts">
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import TagChip from "~/components/Tag/Chip.vue";
  import type { Index, InventoryRow } from "~~/lib/value/model";

  defineProps<{
    index: Index;
    rows: InventoryRow[];
    money: (value: number) => string;
  }>();

  const emit = defineEmits<{ tag: [id: string] }>();
</script>

<template>
  <div class="overflow-x-auto">
    <Table class="min-w-[44rem]">
      <TableHeader>
        <TableRow>
          <TableHead>{{ $t("value.table.item") }}</TableHead>
          <TableHead>{{ $t("value.table.location") }}</TableHead>
          <TableHead>{{ $t("value.table.tags") }}</TableHead>
          <TableHead class="whitespace-nowrap text-right">{{ $t("value.table.quantity") }}</TableHead>
          <TableHead class="text-right">{{ $t("value.table.value") }}</TableHead>
          <TableHead>{{ $t("value.table.as_of") }}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        <TableRow v-for="{ key, item, value, asOf, kind, fromPurchasePrice } in rows" :key="key">
          <TableCell class="font-medium">
            <div>
              <NuxtLink :to="`/item/${item.id}`" class="hover:underline">{{ item.name }}</NuxtLink>
              <span
                v-if="kind === 'with-sub-items'"
                class="mt-0.5 block w-fit rounded bg-secondary px-1.5 py-0.5 text-xs font-medium text-secondary-foreground"
              >
                {{ $t("value.table.with_sub_items") }}
              </span>
              <span v-else-if="kind === 'item-only'" class="mt-0.5 block text-xs font-normal text-muted-foreground">
                {{ $t("value.table.item_only") }}
              </span>
            </div>
          </TableCell>
          <TableCell class="text-muted-foreground">{{ index.locationPath(item.locationId) || "—" }}</TableCell>
          <TableCell>
            <div class="flex max-w-64 flex-wrap gap-1">
              <TagChip
                v-for="id in item.tagIds.filter(t => index.tags.has(t))"
                :key="id"
                :tag="index.tags.get(id)!"
                size="sm"
                filter
                :title="$t('value.filter_by', { name: index.tags.get(id)!.name })"
                @click="emit('tag', id)"
              />
            </div>
          </TableCell>
          <TableCell class="text-right">
            <span v-if="kind !== 'with-sub-items'">{{ item.quantity }}</span>
          </TableCell>
          <!-- An unknown value is not zero. -->
          <TableCell class="whitespace-nowrap text-right tabular-nums">
            <div class="w-full">
              <span :class="{ 'font-semibold': kind === 'with-sub-items' }">
                {{ value != null ? money(value) : "—" }}
              </span>
              <span v-if="fromPurchasePrice" class="mt-0.5 block text-xs text-muted-foreground">
                {{
                  kind === "with-sub-items"
                    ? $t("value.table.includes_purchase_prices")
                    : $t("value.table.purchase_price")
                }}
              </span>
            </div>
          </TableCell>
          <TableCell class="whitespace-nowrap">
            <span v-if="kind !== 'with-sub-items'">{{ (asOf && fmtDate(asOf, "long")) || "—" }}</span>
          </TableCell>
        </TableRow>
      </TableBody>
    </Table>
  </div>
</template>
