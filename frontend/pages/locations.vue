<script setup lang="ts">
  import { parseTreeState } from "~/lib/search-route";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { useShowItems, useTreeState } from "~~/components/Location/Tree/tree-state";
  import MdiCollapseAllOutline from "~icons/mdi/collapse-all-outline";
  import MdiPlus from "~icons/mdi/plus";
  import MdiExpandAllOutline from "~icons/mdi/expand-all-outline";
  import MdiPackageVariant from "~icons/mdi/package-variant";

  import { Button, ButtonGroup } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import type { TreeItem } from "~/lib/api/types/data-contracts";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import BaseContainer from "@/components/Base/Container.vue";
  import LocationTreeRoot from "~/components/Location/Tree/Root.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import { createLiveTree } from "~/components/Location/Tree/live-tree";
  import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
  import AlphabetJumpRail from "@/components/global/AlphabetJumpRail.vue";
  import ListControls from "@/components/global/ListControls.vue";
  import { countNodes, countTreeItems, onlyLocations, prepareTree, type ListSort } from "~/lib/list-controls";
  import { showAlphabetRail } from "~/lib/list-settings";

  const { t } = useI18n();
  const { openDialog } = useDialog();

  // TODO: eventually move to https://reka-ui.com/docs/components/tree#draggable-sortable-tree

  definePageMeta({
    middleware: ["auth"],
  });

  useHead({
    title: "HomeBox | " + t("menu.locations"),
  });

  const api = useUserApi();

  const { tree, refresh, failed } = createLiveTree(
    async () => {
      const { data, error } = await api.items.getTree({
        withItems: true,
      });
      return error ? null : data;
    },
    onChange => onServerEvent(ServerEvent.EntityMutation, onChange)
  );
  refresh();
  onPageRefresh(async () => {
    await refresh();
    if (failed.value) {
      throw new Error("failed to reload the location tree");
    }
  });

  const locationTreeId = "locationTree";
  const showItemsKey = "showItems";

  const treeState = useTreeState(locationTreeId);
  const showItems = useShowItems(locationTreeId);

  // Kept across visits, like the tree's expanded state.
  const listQuery = useState("locations.query", () => "");
  const listSort = useState<ListSort>("locations.sort", () => "name");
  const hideEmpty = useState("locations.hideEmpty", () => false);

  // Counted over the whole tree, so hiding items doesn't empty every location,
  // nor does it hide one that only holds archived items.
  const listed = computed(() => countTreeItems(tree.value ?? []));
  const shownTree = computed(() => {
    if (!tree.value) return null;
    return prepareTree(showItems.value ? tree.value : onlyLocations(tree.value), {
      query: listQuery.value,
      sort: listSort.value,
      hideEmpty: hideEmpty.value,
      count: node => node.containedItemCount ?? 0,
      isEmpty: node => !listed.value.get(node.id),
      isEntry: node => node.type === "location",
    });
  });
  const filtered = computed(() => listQuery.value.trim() !== "" || hideEmpty.value);

  const preferences = useViewPreferences();
  const showRail = computed(
    () =>
      listSort.value === "name" &&
      showAlphabetRail(countNodes(shownTree.value ?? []), preferences.value.alphabetRailThreshold)
  );
  const list = ref<HTMLElement | null>(null);
  const { available, jumpTo } = useTreeRail(() => shownTree.value ?? [], treeState, list);

  const route = useRouter();

  onMounted(() => {
    // set tree state from query params
    const query = route.currentRoute.value.query;

    if (query && query[locationTreeId]) {
      const data = parseTreeState(query[locationTreeId]);
      if (data) treeState.value = data;
    }

    if (query[showItemsKey] === "true" || query[showItemsKey] === "false") {
      showItems.value = query[showItemsKey] === "true";
    }
  });

  function syncTreeState() {
    const { query, hash } = route.currentRoute.value;
    void route.replace({
      query: {
        ...query,
        [locationTreeId]: JSON.stringify(treeState.value),
        [showItemsKey]: showItems.value.toString(),
      },
      hash,
    });
  }

  watch(treeState, syncTreeState, { deep: true });
  watch(showItems, syncTreeState);

  let pendingExpandAll = false;
  watch(tree, () => {
    if (pendingExpandAll) openAll();
  });

  function closeAll() {
    pendingExpandAll = false;
    for (const key in treeState.value) {
      treeState.value[key] = false;
    }
  }

  function openItemChildren(items: TreeItem[]) {
    for (const item of items) {
      if (item.children.length > 0) {
        treeState.value[item.id.replace(/-/g, "").substring(0, 8)] = true;
        openItemChildren(item.children);
      }
    }
  }

  function openAll() {
    if (!tree.value) {
      pendingExpandAll = true;
      return;
    }
    pendingExpandAll = false;

    openItemChildren(tree.value ?? []);
  }
</script>

<template>
  <BaseContainer :class="showRail ? 'pr-7 md:pr-4' : ''">
    <AppPageHeader :title="$t('menu.locations')">
      <template #actions>
        <Button v-write-guard @click="openDialog(DialogID.CreateEntity, { params: { baseType: 'location' } })">
          <MdiPlus />
          {{ $t("global.create") }}
        </Button>
      </template>
    </AppPageHeader>
    <ListControls
      v-model:query="listQuery"
      v-model:sort="listSort"
      v-model:hide-empty="hideEmpty"
      :search-label="$t('locations.search')"
      :hide-empty-label="$t('locations.hide_empty')"
    >
      <TooltipProvider :delay-duration="0">
        <ButtonGroup>
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                size="icon"
                variant="outline"
                data-pos="start"
                :aria-label="$t('locations.expand_tree')"
                @click="openAll"
              >
                <MdiExpandAllOutline />
              </Button>
            </TooltipTrigger>
            <TooltipContent>
              <p>{{ $t("locations.expand_tree") }}</p>
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                size="icon"
                variant="outline"
                data-pos="middle"
                :aria-label="$t('locations.collapse_tree')"
                @click="closeAll"
              >
                <MdiCollapseAllOutline />
              </Button>
            </TooltipTrigger>
            <TooltipContent>
              <p>{{ $t("locations.collapse_tree") }}</p>
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                size="icon"
                :variant="showItems ? 'default' : 'outline'"
                data-pos="end"
                :aria-label="$t('locations.show_items')"
                :aria-pressed="showItems"
                @click="showItems = !showItems"
              >
                <MdiPackageVariant />
              </Button>
            </TooltipTrigger>
            <TooltipContent>
              <p>
                {{ showItems ? $t("locations.hide_items") : $t("locations.show_items") }}
              </p>
            </TooltipContent>
          </Tooltip>
        </ButtonGroup>
      </TooltipProvider>
    </ListControls>
    <p v-if="shownTree?.length" class="mb-2 text-sm text-muted-foreground">{{ $t("locations.count_hint") }}</p>
    <BaseCard>
      <div ref="list" class="p-2">
        <LocationTreeRoot
          v-if="shownTree"
          :locs="shownTree"
          :tree-id="locationTreeId"
          :show-items="showItems"
          :filtered="filtered"
        />
      </div>
    </BaseCard>
    <AlphabetJumpRail v-if="showRail" :available="available" @jump="jumpTo" />
  </BaseContainer>
</template>
