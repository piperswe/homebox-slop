<script setup lang="ts">
  import TagChip from "./Chip.vue";
  import { Button } from "@/components/ui/button";
  import type { TagSummary } from "~~/lib/api/types/data-contracts";

  /** The tags of a record. Many of them take two rows until all are asked for. */
  const props = defineProps<{
    tags: (Pick<TagSummary, "id" | "name" | "icon" | "color"> & { ancestors?: boolean })[];
  }>();

  const ROWS = 2;
  const list = useTemplateRef("list");
  const listId = useId();
  const all = ref(false);
  /** How many tags the first rows hold, and where these rows end. */
  const fits = ref<{ count: number; height: number }>();

  function measure() {
    const chips = [...(list.value?.children ?? [])] as HTMLElement[];
    const first = chips[0];
    if (!first || !first.offsetHeight) return;
    const tops: number[] = [];
    let count = 0;
    let height = 0;
    for (const chip of chips) {
      if (!tops.includes(chip.offsetTop)) tops.push(chip.offsetTop);
      if (tops.length > ROWS) break;
      count++;
      height = Math.max(height, chip.offsetTop + chip.offsetHeight - first.offsetTop);
    }
    fits.value = count < chips.length ? { count, height } : undefined;
  }

  onMounted(measure);
  watch(() => props.tags, measure, { flush: "post" });
  useResizeObserver(list, measure);

  const limit = computed(() => (all.value ? undefined : fits.value));
</script>

<template>
  <div>
    <ul
      :id="listId"
      ref="list"
      role="list"
      :aria-label="$t('global.tags')"
      class="flex flex-wrap gap-2 p-1"
      :class="{ 'overflow-hidden': limit }"
      :style="limit && { maxHeight: `calc(${limit.height}px + 0.5rem)` }"
    >
      <!-- Out of sight is also out of reach of the keyboard and a screen reader. -->
      <li
        v-for="(tag, idx) in tags"
        :key="tag.id"
        class="flex min-w-0 max-w-full"
        :class="{ invisible: limit && idx >= limit.count }"
      >
        <TagChip :tag="tag" size="sm" :ancestors="tag.ancestors" />
      </li>
    </ul>
    <Button
      v-if="fits"
      variant="link"
      size="sm"
      class="h-auto min-h-7 max-w-full whitespace-normal px-1 text-left coarse:min-h-11"
      :aria-expanded="all"
      :aria-controls="listId"
      @click="all = !all"
    >
      {{ all ? $t("tags.show_fewer") : $t("tags.show_all", { count: tags.length }) }}
    </Button>
  </div>
</template>
