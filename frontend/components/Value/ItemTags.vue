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
</script>

<template>
  <div v-if="tags.length" class="flex flex-wrap gap-1">
    <TagChip
      v-for="tag in tags"
      :key="tag.id"
      :tag="tag"
      size="sm"
      filter
      :title="$t('value.filter_by', { name: tag.name })"
      @click="emit('tag', tag.id)"
    />
  </div>
</template>
