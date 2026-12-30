<script setup lang="ts">
  import Markdown from "~/components/global/Markdown.vue";

  /** The text of a planned record. A long one is opened on request, so that it does not push the rest away. */
  const props = defineProps<{ source: string; label: string }>();
  const long = computed(() => {
    const text = props.source.trim();
    // An image or HTML can be of any height.
    return text.length > 160 || text.split(/\r\n?|\n/).filter(line => line.trim()).length > 2 || /!\[|<\w/.test(text);
  });
</script>

<template>
  <details v-if="long" class="text-sm">
    <summary class="cursor-pointer coarse:py-3">{{ label }}</summary>
    <Markdown :source="source" class="pt-1" />
  </details>
  <Markdown v-else :source="source" />
</template>
