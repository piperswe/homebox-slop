<script setup lang="ts">
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import { getIconComponent } from "~/lib/icons";
  import { getContrastTextColor } from "~/lib/utils";
  import type { Index } from "~~/lib/value/model";
  import type { ValueItem } from "~~/lib/api/types/data-contracts";

  defineProps<{
    index: Index;
    items: ValueItem[];
    money: (value: number) => string;
  }>();

  const emit = defineEmits<{ tag: [id: string] }>();

  const chipStyle = (color: string) => (color ? { backgroundColor: color, color: getContrastTextColor(color) } : {});
</script>

<template>
  <div class="overflow-x-auto">
    <p v-if="items.some(item => item.withSubItems)" class="mb-2 text-sm text-muted-foreground">
      {{ $t("value.table.sub_items_hint") }}
    </p>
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
        <template v-for="item in items" :key="item.id">
          <TableRow :class="item.withSubItems && 'border-b-0'">
            <TableCell class="font-medium">
              <div>
                <NuxtLink :to="`/item/${item.id}`" class="hover:underline">{{ item.name }}</NuxtLink>
                <span v-if="item.withSubItems" class="block text-xs font-normal text-muted-foreground">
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
            <TableCell class="text-right">{{ item.quantity }}</TableCell>
            <!-- A blank estimate is not zero. -->
            <TableCell class="whitespace-nowrap tabular-nums">
              <span class="w-full text-right">{{ item.value != null ? money(item.value) : "—" }}</span>
            </TableCell>
            <TableCell class="whitespace-nowrap">{{ (item.asOf && fmtDate(item.asOf, "long")) || "—" }}</TableCell>
          </TableRow>
          <TableRow v-if="item.withSubItems" class="bg-muted/30">
            <TableCell colspan="4" compact>
              <span class="w-full py-2 pl-8 text-sm font-medium">
                <span class="sr-only">{{ item.name }} · </span>{{ $t("value.table.with_sub_items") }}
              </span>
            </TableCell>
            <TableCell compact class="whitespace-nowrap font-semibold tabular-nums">
              <span class="w-full px-4 text-right">{{
                item.withSubItems.value != null ? money(item.withSubItems.value) : "—"
              }}</span>
            </TableCell>
            <TableCell compact />
          </TableRow>
        </template>
      </TableBody>
    </Table>
  </div>
</template>
