<script setup lang="ts">
  import TagChip from "~/components/Tag/Chip.vue";
  import type { Index } from "~~/lib/value/model";

  const props = defineProps<{ index: Index; tagIds: string[] }>();

  const emit = defineEmits<{ tag: [id: string] }>();

  const tags = computed(() =>
    props.tagIds.flatMap(id => {
      const tag = props.index.tags.get(id);
      return tag ? [tag] : [];
    })
  );

  // An item can have dozens of tags, which would make its row fill the screen.
  const LIMIT = 5;
  const all = ref(false);
  const hidden = computed(() => (all.value ? 0 : Math.max(0, tags.value.length - LIMIT)));
  const shown = computed(() => (hidden.value ? tags.value.slice(0, LIMIT) : tags.value));
  const list = ref<HTMLElement>();
  async function showAll() {
    all.value = true;
    await nextTick();
    // The button is gone, so the first tag that it revealed takes the focus.
    (list.value?.children[LIMIT] as HTMLElement | undefined)?.focus();
  }
</script>

<template>
  <div v-if="tags.length" ref="list" class="flex flex-wrap gap-1">
    <TagChip
      v-for="tag in shown"
      :key="tag.id"
      :tag="tag"
      size="sm"
      filter
      :title="$t('value.filter_by', { name: tag.name })"
      @click="emit('tag', tag.id)"
    />
    <button
      v-if="hidden"
      type="button"
      class="rounded px-1.5 text-xs text-muted-foreground underline underline-offset-2 hover:text-foreground coarse:min-h-11"
      :aria-label="$t('value.show_tags', { count: hidden })"
      @click="showAll"
    >
      +{{ hidden }}
    </button>
  </div>
</template>
