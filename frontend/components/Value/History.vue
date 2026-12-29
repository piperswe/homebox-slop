<script setup lang="ts">
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import type { ValueSnapshot } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{
    history: ValueSnapshot[];
    money: (value: number) => string;
  }>();

  // Points are kept as they were recorded, so ones from different rules can
  // stand next to each other. Say so whenever there is one.
  const has = (basis: ValueSnapshot["basis"]) => props.history.some(point => point.basis === basis);
  const hasEstimates = computed(() => has("estimates"));
  const hasImported = computed(() => has("imported"));
</script>

<template>
  <div class="rounded-lg border bg-card p-4 text-card-foreground shadow">
    <h2 class="mb-3 text-lg font-medium">{{ $t("value.history.title") }}</h2>
    <p v-if="history.length === 0" class="text-sm text-muted-foreground">{{ $t("value.history.empty") }}</p>
    <div
      v-if="hasEstimates || hasImported"
      class="mb-3 space-y-1 text-sm text-muted-foreground"
      data-testid="value-history-note"
    >
      <p>{{ $t("value.history.note") }}</p>
      <p v-if="hasEstimates">{{ $t("value.history.note_estimates") }}</p>
      <p v-if="hasImported">{{ $t("value.history.note_imported") }}</p>
    </div>
    <div v-if="history.length > 0" class="overflow-x-auto">
      <Table class="min-w-[36rem]">
        <TableHeader>
          <TableRow>
            <TableHead>{{ $t("value.history.date") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.total") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.history.estimated") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.count") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.household") }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="point in history" :key="String(point.date)">
            <TableCell class="whitespace-nowrap">
              <div>
                {{ fmtDate(point.date, "long") || "—" }}
                <span v-if="point.basis !== 'value'" class="block text-xs text-muted-foreground">
                  {{ $t(`value.history.basis_${point.basis}`) }}
                </span>
              </div>
            </TableCell>
            <TableCell class="whitespace-nowrap text-right tabular-nums">{{ money(point.total) }}</TableCell>
            <TableCell class="whitespace-nowrap text-right tabular-nums">
              {{ point.estimated != null ? money(point.estimated) : "—" }}
            </TableCell>
            <TableCell class="whitespace-nowrap text-right tabular-nums">{{ point.itemCount }}</TableCell>
            <TableCell class="whitespace-nowrap text-right tabular-nums">
              {{ point.household != null ? money(point.household) : "—" }}
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>
  </div>
</template>
