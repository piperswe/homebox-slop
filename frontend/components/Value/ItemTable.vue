<script setup lang="ts">
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import { getIconComponent } from "~/lib/icons";
  import { getContrastTextColor } from "~/lib/utils";
  import type { Index, InventoryRow } from "~~/lib/value/model";

  defineProps<{
    index: Index;
    rows: InventoryRow[];
    money: (value: number) => string;
  }>();

  const emit = defineEmits<{ tag: [id: string] }>();

  const chipStyle = (color: string) => (color ? { backgroundColor: color, color: getContrastTextColor(color) } : {});
</script>

<template>
  <div class="overflow-x-auto">
    <Table class="min-w-[44rem]">
      <TableHeader>
        <TableRow>
          <TableHead>{{ $t("value.table.item") }}</TableHead>
          <TableHead>{{ $t("value.table.location") }}</TableHead>
          <TableHead>{{ $t("value.table.tags") }}</TableHead>
          <TableHead class="text-right">{{ $t("value.table.quantity") }}</TableHead>
          <TableHead class="text-right">{{ $t("value.table.value") }}</TableHead>
          <TableHead>{{ $t("value.table.as_of") }}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        <TableRow v-for="{ key, item, value, asOf, kind } in rows" :key="key">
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
            <div class="flex flex-wrap gap-1">
              <button
                v-for="id in item.tagIds.filter(t => index.tags.has(t))"
                :key="id"
                type="button"
                class="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-xs text-secondary-foreground"
                :style="chipStyle(index.tags.get(id)!.color)"
                :title="$t('value.filter_by', { name: index.tags.get(id)!.name })"
                @click="emit('tag', id)"
              >
                <component :is="getIconComponent(index.tags.get(id)!.icon)" class="size-3 shrink-0" />
                <span>{{ index.tags.get(id)!.name }}</span>
              </button>
            </div>
          </TableCell>
          <TableCell>
            <span v-if="kind !== 'with-sub-items'" class="w-full text-right">{{ item.quantity }}</span>
          </TableCell>
          <!-- A blank estimate is not zero. -->
          <TableCell class="whitespace-nowrap tabular-nums">
            <span class="w-full text-right" :class="{ 'font-semibold': kind === 'with-sub-items' }">
              {{ value != null ? money(value) : "—" }}
            </span>
          </TableCell>
          <TableCell class="whitespace-nowrap">
            <span v-if="kind !== 'with-sub-items'">{{ (asOf && fmtDate(asOf, "long")) || "—" }}</span>
          </TableCell>
        </TableRow>
      </TableBody>
    </Table>
  </div>
</template>
