<script setup lang="ts">
  import { RouterLink } from "vue-router";
  import { useTreeState } from "./tree-state";
  import type { TreeItem } from "~~/lib/api/types/data-contracts";
  import type { PreparedNode } from "~/lib/list-controls";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import MdiMapMarker from "~icons/mdi/map-marker";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import LocationTreeNode from "./Node.vue";
  import { getIconComponent } from "~/lib/icons";
  import { getContrastTextColor } from "~/lib/utils";

  type Props = {
    treeId: string;
    item: PreparedNode<TreeItem>;
    showItems?: boolean;
  };
  const props = withDefaults(defineProps<Props>(), {
    showItems: true,
  });

  const link = computed(() => {
    return props.item.type === "location" ? `/location/${props.item.id}` : `/item/${props.item.id}`;
  });

  const state = useTreeState(props.treeId);

  const filteredChildren = computed(() => {
    const children = props.item.children ?? [];

    if (props.showItems) {
      return children;
    }

    return children.filter(child => child.type === "location");
  });

  const hasChildren = computed(() => filteredChildren.value.length > 0);

  const openRef = computed({
    get() {
      return props.item.open || (state.value[nodeHash.value] ?? false);
    },
    set(value: boolean) {
      // A search holds the way to its matches open.
      if (!props.item.open) {
        state.value[nodeHash.value] = value;
      }
    },
  });

  const nodeHash = computed(() => {
    // converts a UUID to a short hash
    return props.item.id.replace(/-/g, "").substring(0, 8);
  });
</script>

<template>
  <div>
    <div
      :data-rail-item="item.id"
      class="flex items-center gap-1 rounded p-1"
      :class="{
        'cursor-pointer hover:bg-accent hover:text-accent-foreground': hasChildren,
      }"
      @click="hasChildren && (openRef = !openRef)"
    >
      <div
        class="mr-1 flex shrink-0 items-center justify-center rounded p-0.5"
        :class="{
          'hover:bg-accent hover:text-accent-foreground': hasChildren,
        }"
      >
        <div v-if="!hasChildren" class="size-6" />
        <div v-else class="group/node relative size-6" :data-swap="openRef">
          <div
            class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-data-[swap=true]/node:rotate-90"
          >
            <MdiChevronRight class="size-6" />
          </div>
        </div>
      </div>
      <div
        class="mr-1 flex size-5 shrink-0 items-center justify-center rounded-full"
        :style="
          item.color
            ? { backgroundColor: item.color, color: getContrastTextColor(item.color) }
            : { backgroundColor: 'hsl(var(--accent))', color: 'hsl(var(--accent-foreground))' }
        "
      >
        <component :is="getIconComponent(item.icon, MdiMapMarker)" v-if="item.type === 'location'" class="size-3" />
        <component :is="getIconComponent(item.icon, MdiPackageVariant)" v-else class="size-3" />
      </div>
      <!-- These links are internal. Avoid registering thousands of prefetch observers on Expand All. -->
      <RouterLink class="min-w-0 break-words text-lg hover:underline" :to="link" @click.stop
        >{{ item.name }}
      </RouterLink>
      <span
        v-if="item.type === 'location' && item.containedItemCount != null"
        class="ml-1 shrink-0 text-sm text-muted-foreground"
        data-testid="location-count"
      >
        {{ item.containedItemCount }}
      </span>
    </div>
    <div v-if="hasChildren && openRef" class="ml-4">
      <LocationTreeNode
        v-for="child in filteredChildren"
        :key="child.id"
        :item="child"
        :tree-id="treeId"
        :show-items="showItems"
      />
    </div>
  </div>
</template>
