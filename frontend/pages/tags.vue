<script setup lang="ts">
  import { parseTreeState } from "~/lib/search-route";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import MdiUnfoldLess from "~icons/mdi/unfold-less-horizontal";
  import MdiPlus from "~icons/mdi/plus";
  import MdiUnfoldMore from "~icons/mdi/unfold-more-horizontal";
  import { useTreeState } from "~~/components/Tag/Tree/tree-state";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import type { TagOut } from "~~/lib/api/types/data-contracts";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import TagTreeRoot from "~/components/Tag/Tree/Root.vue";
  import type { TagTreeItem } from "~/components/Tag/Tree/types";
  import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
  import AlphabetJump from "@/components/global/AlphabetJump.vue";
  import ListControls from "@/components/global/ListControls.vue";
  import { countNodes, prepareTree, type ListSort } from "~/lib/list-controls";
  import { showAlphabetRail } from "~/lib/list-settings";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();
  const { openDialog } = useDialog();

  usePageTitle(() => t("global.tags"));

  const store = useTagStore();
  const allTags = computed(() => store.allTags);
  watch(
    () => store.generation,
    () => {
      if (store.allTags === null || store.refreshAllTagsPromise) void store.ensureAllTagsFetched();
      else void store.refresh();
    },
    { immediate: true }
  );
  // The layout handles tag edits and pull-to-refresh. Entity edits also change counts.
  onServerEvent(ServerEvent.EntityMutation, () => void store.refresh());

  function buildTagTree(tags: TagOut[]): TagTreeItem[] {
    const nodes = new Map<string, TagTreeItem>();

    for (const tag of tags) {
      nodes.set(tag.id, {
        ...tag,
        children: [],
      });
    }

    const roots: TagTreeItem[] = [];

    for (const tag of tags) {
      const node = nodes.get(tag.id);

      if (!node) {
        continue;
      }

      const parent = tag.parentId ? nodes.get(tag.parentId) : undefined;

      if (parent && parent.id !== node.id) {
        parent.children.push(node);
      } else {
        roots.push(node);
      }
    }

    return roots;
  }

  const tree = computed(() => {
    if (!allTags.value || !Array.isArray(allTags.value)) {
      return [];
    }

    return buildTagTree(allTags.value);
  });

  const tagTreeId = "tagTree";
  const treeState = useTreeState(tagTreeId);

  // Kept across visits, like the tree's expanded state.
  const listQuery = useState("tags.query", () => "");
  const listSort = useState<ListSort>("tags.sort", () => "name");
  const hideEmpty = useState("tags.hideEmpty", () => false);

  const shownTree = computed(() =>
    prepareTree(tree.value, {
      query: listQuery.value,
      sort: listSort.value,
      hideEmpty: hideEmpty.value,
      // The server's count already covers the tags underneath.
      count: node => node.itemCount ?? 0,
    })
  );
  const filtered = computed(() => listQuery.value.trim() !== "" || hideEmpty.value);

  const preferences = useViewPreferences();
  const showRail = computed(
    () =>
      listSort.value === "name" &&
      showAlphabetRail(countNodes(shownTree.value), preferences.value.alphabetRailThreshold)
  );
  const list = ref<HTMLElement | null>(null);
  const { available, jumpTo } = useTreeRail(() => shownTree.value, treeState, list);

  const route = useRouter();

  onMounted(() => {
    const query = route.currentRoute.value.query;

    if (query && query[tagTreeId]) {
      const data = parseTreeState(query[tagTreeId]);
      if (data) treeState.value = data;
    }
  });

  function syncTreeState() {
    const { query, hash } = route.currentRoute.value;
    void route.replace({
      query: {
        ...query,
        [tagTreeId]: JSON.stringify(treeState.value),
      },
      hash,
    });
  }

  watch(treeState, syncTreeState, { deep: true });

  let pendingExpandAll = false;
  watch(allTags, () => {
    if (pendingExpandAll) openAll();
  });

  function closeAll() {
    pendingExpandAll = false;
    for (const key in treeState.value) {
      treeState.value[key] = false;
    }
  }

  function openTagChildren(items: TagTreeItem[]) {
    for (const item of items) {
      if (item.children.length > 0) {
        treeState.value[item.id.replace(/-/g, "").substring(0, 8)] = true;
        openTagChildren(item.children);
      }
    }
  }

  function openAll() {
    if (!allTags.value) {
      pendingExpandAll = true;
      return;
    }
    pendingExpandAll = false;

    openTagChildren(tree.value);
  }
</script>

<template>
  <BaseContainer>
    <AppPageHeader :title="$t('global.tags')">
      <template #actions>
        <Button v-write-guard @click="openDialog(DialogID.CreateTag)">
          <MdiPlus />
          {{ $t("global.add") }}
        </Button>
      </template>
    </AppPageHeader>
    <ListControls
      v-model:query="listQuery"
      v-model:sort="listSort"
      v-model:hide-empty="hideEmpty"
      :search-label="$t('tags.search')"
      :hide-empty-label="$t('tags.hide_empty')"
    >
      <ButtonGroup class="w-full sm:w-auto">
        <Button
          class="h-auto min-h-9 grow whitespace-normal px-2 sm:grow-0 sm:px-4"
          variant="outline"
          data-pos="start"
          @click="openAll"
        >
          <MdiUnfoldMore class="hidden sm:block" aria-hidden="true" />
          <span>{{ $t("locations.expand_tree") }}</span>
        </Button>
        <Button
          class="h-auto min-h-9 grow whitespace-normal px-2 sm:grow-0 sm:px-4"
          variant="outline"
          data-pos="end"
          @click="closeAll"
        >
          <MdiUnfoldLess class="hidden sm:block" aria-hidden="true" />
          <span>{{ $t("locations.collapse_tree") }}</span>
        </Button>
      </ButtonGroup>
    </ListControls>

    <BaseCard>
      <div ref="list" class="p-2">
        <div v-if="store.failed" role="alert" class="flex items-center gap-2 p-2 text-sm">
          {{ $t("tags.load_error") }}
          <Button variant="outline" size="sm" @click="store.ensureAllTagsFetched()">{{ $t("global.retry") }}</Button>
        </div>
        <p v-else-if="!allTags" role="status" class="py-6 text-center text-sm text-muted-foreground">
          {{ $t("global.loading") }}
        </p>
        <TagTreeRoot v-else :tags="shownTree" :tree-id="tagTreeId" :filtered="filtered" />
      </div>
    </BaseCard>
    <AlphabetJump v-if="showRail" :list="list" :available="available" @jump="jumpTo" />
  </BaseContainer>
</template>
