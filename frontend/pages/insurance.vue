<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import StatCard from "~/components/global/StatCard/StatCard.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import OverviewItemList from "~/components/Overview/ItemList.vue";
  import ItemPhotoPlaceholder from "~/components/Item/PhotoPlaceholder.vue";
  import { Badge } from "@/components/ui/badge";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import type { CoverageItem } from "~~/lib/api/types/data-contracts";
  import { coverageValue, filterInsurance, insuranceSummary } from "~~/lib/overview/insurance";
  import { oneOf, pageNumber, searchText } from "~~/lib/query-state";
  import { indexLocations } from "~~/lib/value/model";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  usePageTitle(() => t("menu.insurance"));

  const api = useUserApi();
  const { items, locations, failed, money, load } = useCoverage();

  const filters = useQueryState({
    tab: oneOf(["all", "insured", "uninsured"]),
    q: searchText,
    sort: oneOf(["desc", "asc", "name"]),
    page: pageNumber,
  });
  useScrollReturn(() => items.value);
  const places = computed(() => indexLocations(locations.value));
  const shown = computed(() => filterInsurance(items.value ?? [], filters, places.value.locationPath));
  const photo = (item: CoverageItem) =>
    item.imageId ? api.authURL(`/entities/${item.id}/attachments/${item.thumbnailId || item.imageId}`) : undefined;
  const summary = computed(() => insuranceSummary(items.value ?? []));

  const tabs = computed(() => [
    { id: "all" as const, label: t("insurance.tabs.all"), count: items.value?.length ?? 0 },
    { id: "insured" as const, label: t("insurance.tabs.insured"), count: summary.value.insuredCount },
    { id: "uninsured" as const, label: t("insurance.tabs.uninsured"), count: summary.value.uninsuredCount },
  ]);

  const cards = computed(() => [
    {
      id: "total",
      label: t("insurance.cards.total"),
      text: money.value(summary.value.totalValue),
      hint: t("insurance.cards.total_hint"),
    },
    {
      id: "insured",
      label: t("insurance.cards.insured"),
      text: money.value(summary.value.insuredValue),
      hint: t("insurance.cards.items", { count: summary.value.insuredCount }),
    },
    {
      id: "uninsured",
      label: t("insurance.cards.uninsured"),
      text: money.value(summary.value.uninsuredValue),
      hint: t("insurance.cards.items", { count: summary.value.uninsuredCount }),
    },
    {
      id: "percent",
      label: t("insurance.cards.percent"),
      text: t("insurance.cards.share", { insured: summary.value.insuredCount, count: items.value?.length ?? 0 }),
      hint: `${summary.value.percentInsured}%`,
    },
  ]);
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <AppPageHeader :title="$t('menu.insurance')" class="mb-0">
        <template #description>{{ $t("insurance.intro") }}</template>
      </AppPageHeader>

      <p v-if="failed" role="alert" class="text-sm text-destructive">
        {{ $t("insurance.load_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ $t("components.overview.retry") }}</Button>
      </p>
      <p v-if="!items && !failed" class="text-sm">{{ $t("global.loading") }}</p>

      <template v-if="items">
        <section class="grid grid-cols-2 gap-2 md:grid-cols-4 md:gap-4">
          <StatCard
            v-for="card in cards"
            :key="card.id"
            :data-testid="`insurance-card-${card.id}`"
            :title="card.label"
            :subtitle="card.hint"
            >{{ card.text }}</StatCard
          >
        </section>

        <div class="flex flex-wrap gap-2">
          <Button
            v-for="tab in tabs"
            :key="tab.id"
            size="sm"
            :variant="filters.tab === tab.id ? 'default' : 'outline'"
            :aria-pressed="filters.tab === tab.id"
            @click="filters.tab = tab.id"
          >
            {{ tab.label }} ({{ tab.count }})
          </Button>
        </div>

        <div class="flex flex-wrap gap-2">
          <Input
            v-model="filters.q"
            type="search"
            class="w-full sm:w-64"
            :placeholder="$t('insurance.search')"
            :aria-label="$t('insurance.search')"
          />
          <Select v-model="filters.sort">
            <SelectTrigger class="w-full sm:w-52" :aria-label="$t('insurance.sort.label')">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="desc">{{ $t("insurance.sort.desc") }}</SelectItem>
              <SelectItem value="asc">{{ $t("insurance.sort.asc") }}</SelectItem>
              <SelectItem value="name">{{ $t("insurance.sort.name") }}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <p v-if="shown.length === 0" class="text-sm">{{ $t("items.no_results") }}</p>
        <OverviewItemList v-else v-model:page="filters.page" :rows="shown">
          <template #default="{ row }">
            <img
              v-if="photo(row)"
              class="size-12 shrink-0 rounded-md object-cover"
              loading="lazy"
              :src="photo(row)"
              alt=""
            />
            <ItemPhotoPlaceholder v-else class="size-12 shrink-0 rounded-md [&_svg]:size-6" />
            <span class="min-w-0 grow">
              <span class="block font-medium [overflow-wrap:anywhere]">{{ row.name }}</span>
              <span
                v-if="places.locationPath(row.locationId)"
                class="block text-sm text-muted-foreground [overflow-wrap:anywhere]"
              >
                {{ places.locationPath(row.locationId) }}
              </span>
            </span>
            <span class="flex shrink-0 flex-col items-end gap-1">
              <span class="text-sm tabular-nums">{{ money(coverageValue(row)) }}</span>
              <Badge :variant="row.insured ? 'default' : 'outline'">
                {{ row.insured ? $t("global.insured") : $t("insurance.not_insured") }}
              </Badge>
            </span>
          </template>
        </OverviewItemList>
      </template>
    </BaseContainer>
  </div>
</template>
