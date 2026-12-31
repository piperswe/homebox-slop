<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import StatCard from "~/components/global/StatCard/StatCard.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import OverviewItemList from "~/components/Overview/ItemList.vue";
  import { Badge } from "@/components/ui/badge";
  import { Button } from "@/components/ui/button";
  import MdiAlert from "~icons/mdi/alert";
  import { oneOf, pageNumber } from "~~/lib/query-state";
  import {
    WARRANTY_KINDS,
    type OverviewWarrantyKind,
    type OverviewWarrantyRow,
    endsSoon,
    groupOverviewWarranties,
  } from "~~/lib/overview/warranty";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  usePageTitle(() => t("menu.warranties"));

  const { items, failed, garageFailed, today, load, garage } = useCoverage(true);

  const WINDOWS = [30, 90] as const;
  const RARE_KINDS = ["uncertain", "future"] as const;
  const view = useQueryState({
    tab: oneOf([...WARRANTY_KINDS, ...RARE_KINDS]),
    window: oneOf([90, 30]),
    page: pageNumber,
  });
  useScrollReturn(() => items.value);

  const groups = computed(() => groupOverviewWarranties(items.value ?? [], garage.value, today.value, view.window));
  const rows = computed(() => groups.value[view.tab]);
  const tabs = computed<OverviewWarrantyKind[]>(() => [
    ...WARRANTY_KINDS,
    ...RARE_KINDS.filter(kind => groups.value[kind].length || view.tab === kind),
  ]);

  function status(row: OverviewWarrantyRow) {
    if (row.kind === "lifetime") return t("warranty_overview.lifetime");
    if (
      row.kind === "uncertain" ||
      row.kind === "future" ||
      row.days === null ||
      (row.kind === "expired" && (row.term || row.days >= 0))
    )
      return t(`warranty_overview.tabs.${row.kind}`);
    if (row.days === 0) return t("warranty_overview.today");
    if (row.days < 0) return t("warranty_overview.expired_ago", { days: -row.days });
    return t("warranty_overview.days_left", { days: row.days });
  }

  function dateText(row: OverviewWarrantyRow) {
    const date = row.kind === "lifetime" ? "" : fmtDate(row.expires);
    if (!date) return "";
    if (row.term) return t("warranty_overview.date_limit", { date });
    return t(row.kind === "expired" ? "warranty_overview.expired_on" : "warranty_overview.expires_on", { date });
  }

  const badge = (row: OverviewWarrantyRow) => {
    if (endsSoon(row)) return "warning";
    if (row.kind === "expired") return "destructive";
    return row.kind === "uncertain" || row.kind === "future" ? "outline" : "secondary";
  };
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <AppPageHeader :title="$t('menu.warranties')" class="mb-0" />

      <p v-if="failed" role="alert" class="text-sm text-destructive">
        {{ $t("warranty_overview.load_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ $t("components.overview.retry") }}</Button>
      </p>
      <p v-else-if="garageFailed" role="alert" class="text-sm text-destructive">
        {{ $t("warranty_overview.garage_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ $t("components.overview.retry") }}</Button>
      </p>
      <p v-if="!items && !failed" class="text-sm">{{ $t("global.loading") }}</p>

      <template v-if="items">
        <div class="grid grid-cols-2 gap-2 md:grid-cols-4">
          <StatCard
            v-for="kind in tabs"
            :key="kind"
            :data-testid="`warranty-tab-${kind}`"
            :title="$t(`warranty_overview.tabs.${kind}`)"
            :value="groups[kind].length"
            :pressed="view.tab === kind"
            @click="view.tab = kind"
          />
        </div>

        <div class="flex flex-wrap items-center gap-2 text-sm">
          <span>{{ $t("warranty_overview.window") }}</span>
          <Button
            v-for="days in WINDOWS"
            :key="days"
            size="sm"
            :variant="view.window === days ? 'default' : 'outline'"
            :aria-pressed="view.window === days"
            @click="view.window = days"
          >
            {{ $t("warranty_overview.window_days", { days }) }}
          </Button>
        </div>

        <h2 class="text-lg font-medium">
          {{ $t(`warranty_overview.tabs.${view.tab}`) }}
        </h2>
        <p v-if="rows.length === 0" class="text-sm">
          {{ $t("warranty_overview.empty") }}
        </p>
        <OverviewItemList v-else v-model:page="view.page" :rows="rows">
          <template #default="{ row }">
            <span class="flex min-w-0 grow flex-col">
              <span class="break-words font-medium">{{ row.name }}</span>
              <span v-if="row.detail" class="break-words text-sm text-muted-foreground">{{ row.detail }}</span>
              <span v-if="dateText(row)" class="text-sm text-muted-foreground">{{ dateText(row) }}</span>
            </span>
            <Badge class="shrink-0 gap-1" :variant="badge(row)">
              <MdiAlert v-if="endsSoon(row)" class="size-3.5" aria-hidden="true" />
              {{ status(row) }}
            </Badge>
          </template>
        </OverviewItemList>
      </template>
    </BaseContainer>
  </div>
</template>
