<script setup lang="ts">
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import ValueHistoryChart from "~/components/Value/HistoryChart.vue";
  import type { MoneyAmount } from "~~/lib/money";
  import type { ValueSnapshot } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{
    history: ValueSnapshot[];
    money: (value: MoneyAmount) => string;
  }>();

  // Points are kept as they were recorded, so ones from different rules can
  // stand next to each other. Say so whenever there is one.
  const has = (basis: ValueSnapshot["basis"]) => props.history.some(point => point.basis === basis);
  const hasEstimates = computed(() => has("estimates"));
  const hasImported = computed(() => has("imported"));

  // A column in which no point has anything says nothing.
  const known = (key: "estimated" | "household") => props.history.some(point => point[key] != null);
  const hasEstimated = computed(() => known("estimated"));
  const hasHousehold = computed(() => known("household"));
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
    <ValueHistoryChart :history="history" :money="money" />
    <div v-if="history.length > 0" class="overflow-x-auto">
      <Table
        class="[&_td]:px-1.5 [&_td]:py-4 sm:[&_td]:px-4 [&_th]:px-1.5 [&_th]:[overflow-wrap:normal] sm:[&_th]:px-4"
        :class="{ 'min-w-[36rem]': hasEstimated && hasHousehold }"
      >
        <TableHeader>
          <TableRow>
            <TableHead>{{ $t("value.history.date") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.total") }}</TableHead>
            <TableHead v-if="hasEstimated" class="text-right">{{ $t("value.history.estimated") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.count") }}</TableHead>
            <TableHead v-if="hasHousehold" class="text-right">{{ $t("value.cards.household") }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="point in history" :key="String(point.date)">
            <TableCell compact class="whitespace-nowrap">
              <div class="mr-auto">
                {{ fmtDate(point.date) || "—" }}
                <span v-if="point.basis !== 'value'" class="block text-xs text-muted-foreground">
                  {{ $t(`value.history.basis_${point.basis}`) }}
                </span>
              </div>
            </TableCell>
            <!-- A cell is a flex row, so its text moves to the right with a margin. -->
            <TableCell compact class="whitespace-nowrap tabular-nums">
              <span class="ml-auto">{{ money(point.total) }}</span>
            </TableCell>
            <TableCell v-if="hasEstimated" compact class="whitespace-nowrap tabular-nums">
              <span class="ml-auto">{{ money(point.estimated) }}</span>
            </TableCell>
            <TableCell compact class="whitespace-nowrap tabular-nums">
              <span class="ml-auto">{{ point.itemCount }}</span>
            </TableCell>
            <TableCell v-if="hasHousehold" compact class="whitespace-nowrap tabular-nums">
              <span class="ml-auto">{{ money(point.household) }}</span>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>
  </div>
</template>
