<script setup lang="ts">
  import type { Table as TableType } from "@tanstack/vue-table";
  import { useI18n } from "vue-i18n";
  import { useElementBounding, useElementSize } from "@vueuse/core";
  import { Button } from "@/components/ui/button";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  import { useDialog, DialogID } from "~/components/ui/dialog-provider/utils";
  import MdiAutoFix from "~icons/mdi/auto-fix";
  import MoreMenu from "./data-table-dropdown.vue";
  import { allMatchingItems, getSelectedItems, needsArchiveChange } from "~/lib/item-selection";
  import MdiArchive from "~icons/mdi/archive";
  import MdiArchiveArrowUp from "~icons/mdi/archive-arrow-up";
  import MdiClose from "~icons/mdi/close";
  import MdiDelete from "~icons/mdi/delete";
  import MdiDotsHorizontal from "~icons/mdi/dots-horizontal";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import MdiTagOutline from "~icons/mdi/tag-outline";

  const props = defineProps<{
    table: TableType<EntitySummary>;
    view: "table" | "card";
    /** How many items match, across every page. */
    total: number;
    /** Whether selection can reach past the listed page. */
    canSelectAll: boolean;
    selectingAll: boolean;
    /** Set while the listed entries are not on screen. Stays mounted, so a running action still reports. */
    hidden?: boolean;
  }>();

  const emit = defineEmits<{
    (e: "select-all" | "refresh"): void;
  }>();

  const { t } = useI18n();
  const { busy, setArchived, deleteItems, changeLocation, changeTags } = useItemBulkActions();

  const { openDialog } = useDialog();
  function enrich() {
    const itemIds = selected.value.map(item => item.id);
    openDialog(DialogID.Enrich, {
      params: { itemIds, explicit: allMatchingItems(props.table)?.length !== itemIds.length },
    });
  }
  const selected = computed(() => getSelectedItems(props.table));
  const canArchive = computed(() => needsArchiveChange(selected.value, true).length > 0);
  const canRestore = computed(() => needsArchiveChange(selected.value, false).length > 0);

  const done = () => {
    props.table.resetRowSelection();
    props.table.resetExpanded();
    emit("refresh");
  };

  const run = async (action: Promise<boolean>) => {
    if (await action) {
      done();
    }
  };

  // Until every match is loaded, an action would only reach part of what was asked for.
  const blocked = computed(() => busy.value || props.selectingAll);

  // The page scrolls inside a clipped <main>, where position: sticky has nothing to
  // stick to. So the bar is fixed, and follows the column that this placeholder marks,
  // which also keeps the end of the list reachable above the bar.
  const place = useTemplateRef<HTMLElement>("place");
  const bar = useTemplateRef<HTMLElement>("bar");
  const { left, width } = useElementBounding(place);
  const { height } = useElementSize(bar, undefined, { box: "border-box" });

  // Icons above the words on a phone and a tablet, beside them from there on.
  const actionClass =
    "h-auto min-h-11 flex-1 basis-0 flex-col gap-1 whitespace-normal px-0 py-1 text-xs [overflow-wrap:normal] lg:min-h-9 lg:flex-none lg:basis-auto lg:flex-row lg:gap-2 lg:whitespace-nowrap lg:px-3 lg:text-sm coarse:min-h-11";
</script>

<template>
  <div v-if="!hidden && selected.length > 0" ref="place" :style="{ height: `calc(${height}px + 1rem)` }">
    <div
      ref="bar"
      role="region"
      data-bulk-bar
      :aria-label="t('components.item.view.bulk_bar.label')"
      class="fixed bottom-[calc(max(var(--bottom-nav-height),env(safe-area-inset-bottom,0px))+var(--offline-banner-height,0px)+0.5rem)] z-30 flex flex-wrap items-center gap-2 rounded-lg border bg-background p-2 text-foreground shadow-lg"
      :style="{ left: `${left}px`, width: `${width}px` }"
      data-no-pull-refresh
    >
      <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 px-1">
        <span class="text-sm font-medium" aria-live="polite">
          {{ t("components.item.view.bulk_bar.selected", { count: selected.length }) }}
        </span>
        <Button
          v-if="!table.getIsAllPageRowsSelected()"
          size="sm"
          variant="link"
          class="px-0"
          :class="{ 'max-sm:hidden': canSelectAll }"
          :disabled="blocked"
          @click="table.toggleAllPageRowsSelected(true)"
        >
          {{ t("components.item.view.bulk_bar.select_page") }}
        </Button>
        <Button
          v-if="canSelectAll && selected.length < total"
          size="sm"
          variant="link"
          class="px-0"
          :disabled="selectingAll"
          @click="emit('select-all')"
        >
          {{ t("components.item.view.bulk_bar.select_all_matching", { count: total }) }}
        </Button>
      </div>
      <Button
        size="icon"
        variant="ghost"
        class="shrink-0 self-start xl:order-last"
        :aria-label="t('components.item.view.bulk_bar.clear')"
        @click="table.resetRowSelection()"
      >
        <MdiClose class="size-5" />
      </Button>
      <div class="flex w-full flex-wrap gap-1 xl:w-auto" data-bulk-actions>
        <Button
          v-write-guard
          variant="outline"
          :class="actionClass"
          :disabled="blocked"
          @click="changeLocation(selected, done)"
        >
          <MdiMapMarkerOutline class="size-4" />
          {{ t("components.item.view.bulk_bar.move") }}
        </Button>
        <Button
          v-write-guard
          variant="outline"
          :class="actionClass"
          :disabled="blocked"
          @click="changeTags(selected, done)"
        >
          <MdiTagOutline class="size-4" />
          {{ t("components.item.view.table.dropdown.change_tags") }}
        </Button>
        <Button v-write-guard variant="outline" :class="actionClass" :disabled="blocked" @click="enrich">
          <MdiAutoFix class="size-4" />{{ t("enrich.action") }}
        </Button>
        <Button
          v-if="canArchive"
          v-write-guard
          variant="outline"
          :class="actionClass"
          :disabled="blocked"
          @click="run(setArchived(selected, true))"
        >
          <MdiArchive class="size-4" />
          {{ t("components.item.view.bulk_bar.archive") }}
        </Button>
        <Button
          v-if="canRestore"
          v-write-guard
          variant="outline"
          :class="actionClass"
          :disabled="blocked"
          @click="run(setArchived(selected, false))"
        >
          <MdiArchiveArrowUp class="size-4" />
          {{ t("components.item.view.bulk_bar.restore") }}
        </Button>
        <Button
          v-write-guard
          variant="destructive-outline"
          :class="actionClass"
          :disabled="blocked"
          @click="run(deleteItems(selected))"
        >
          <MdiDelete class="size-4" />
          {{ t("global.delete") }}
        </Button>
        <MoreMenu multi :view="view" :table="table" @refresh="emit('refresh')">
          <template #trigger="{ disabled }">
            <Button variant="outline" :class="actionClass" :disabled="disabled || blocked">
              <MdiDotsHorizontal class="size-4" />
              {{ t("components.app.bottom_tab_bar.more") }}
            </Button>
          </template>
        </MoreMenu>
      </div>
    </div>
  </div>
</template>
