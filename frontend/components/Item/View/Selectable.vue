<script setup lang="ts">
  import type { ViewType } from "~~/composables/use-preferences";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";
  import MdiCardTextOutline from "~icons/mdi/card-text-outline";
  import MdiTable from "~icons/mdi/table";
  import MdiTableCog from "~icons/mdi/table-cog";
  import { Badge } from "@/components/ui/badge";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import { CardTitle } from "@/components/ui/card";
  import DotList from "~/components/App/DotList.vue";
  import { DialogID, useDialog } from "~/components/ui/dialog-provider/utils";
  import DataTable from "./table/data-table.vue";
  import { makeColumns } from "./table/columns";
  import { useI18n } from "vue-i18n";
  import type { ItemBrowseView } from "./browse";
  import type { Pagination } from "./pagination";
  import ItemChangeDetails from "./ItemChangeDetails.vue";

  const props = defineProps<{
    view?: ViewType;
    items: EntitySummary[];
    locationFlatTree?: FlatTreeItem[];
    pagination?: Pagination;
    disableSort?: boolean;
    title?: string;
    loading?: boolean;
    browse?: ItemBrowseView;
    hideCount?: boolean;
    /** The list holds locations too, so "items" would be the wrong word for its count. */
    mixed?: boolean;
  }>();

  const emit = defineEmits<{
    (e: "refresh"): void;
  }>();

  const preferences = useViewPreferences();
  const { t } = useI18n();
  const columns = computed(() =>
    makeColumns({
      t,
      refresh: () => emit("refresh"),
      disableSort: !!props.browse || props.disableSort,
      details: props.browse?.details,
    })
  );

  const itemColumns = computed(() =>
    !props.browse && preferences.value.quickActions.enabled
      ? columns.value
      : columns.value.filter(column => column.enableHiding !== false)
  );

  const viewSet = computed(() => {
    return !!props.view;
  });

  const itemView = computed(() => {
    return props.view ?? preferences.value.itemDisplayView;
  });

  function setViewPreference(view: ViewType) {
    preferences.value.itemDisplayView = view;
  }

  const views = [
    { view: "card", label: "components.item.view.selectable.card", icon: MdiCardTextOutline },
    { view: "table", label: "components.item.view.selectable.table", icon: MdiTable },
  ] as const;

  const externalPagination = computed(() => !!props.pagination);

  const facts = computed(() => {
    const total = props.pagination?.totalSize ?? 0;
    if (!total) return [];
    const { page, pageSize } = props.pagination!;
    const pages = Math.ceil(total / pageSize);
    return [
      props.mixed ? t("items.results", { total }, total) : t("items.count", { count: total }, total),
      pages > 1 && t("items.pages", { page, totalPages: pages }),
    ];
  });

  // A list that is only looked at has columns to choose, and nothing else.
  const { openDialog } = useDialog();
  const hasSettings = computed(() => !props.browse || itemView.value === "table");
</script>

<template>
  <section>
    <ItemChangeDetails v-if="!browse" />

    <!-- What is listed on the left, how it is listed on the right. -->
    <div class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2" :class="{ 'mt-4': !externalPagination }">
      <div class="flex min-w-0 grow flex-wrap items-baseline gap-x-3">
        <CardTitle as="h2" class="flex items-center gap-2">
          {{ title ?? $t("components.item.view.selectable.items") }}
          <Badge v-if="!externalPagination && !hideCount">
            {{ items.length }}
          </Badge>
        </CardTitle>
        <p v-if="!loading && facts.length" class="text-sm text-muted-foreground" data-list-count>
          <DotList :parts="facts" />
        </p>
      </div>
      <div v-if="$slots.order || !viewSet || hasSettings" class="flex min-w-0 items-center gap-2">
        <slot name="order" />
        <ButtonGroup v-if="!viewSet">
          <Button
            v-for="choice in views"
            :key="choice.view"
            size="sm"
            :variant="itemView === choice.view ? 'default' : 'outline'"
            :aria-pressed="itemView === choice.view"
            @click="setViewPreference(choice.view)"
          >
            <component :is="choice.icon" class="size-5" aria-hidden="true" />
            <span :class="{ 'sr-only sm:not-sr-only': !!$slots.order }">{{ $t(choice.label) }}</span>
          </Button>
        </ButtonGroup>
        <Button
          v-if="hasSettings"
          size="icon"
          variant="outline"
          :aria-label="$t('components.item.view.list_settings')"
          @click="openDialog(DialogID.ItemTableSettings)"
        >
          <MdiTableCog />
        </Button>
      </div>
    </div>

    <DataTable
      :view="itemView"
      :columns="itemColumns"
      :browse="browse"
      :data="items"
      :location-flat-tree="locationFlatTree"
      :external-pagination="pagination"
      :loading="loading"
      @refresh="$emit('refresh')"
    />
  </section>
</template>

<style scoped></style>
