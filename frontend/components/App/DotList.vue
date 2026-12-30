<script setup lang="ts">
  /**
   * Short facts with a "·" between them. The dot that starts a line hangs outside
   * the box and is cut off, so a wrapped list neither ends nor begins with one.
   */
  const props = defineProps<{ parts: (string | null | undefined | false)[] }>();
  const shown = computed(() => props.parts.filter((part): part is string => !!part));
</script>

<template>
  <span class="block min-w-0 overflow-hidden">
    <span class="-ml-4 flex flex-wrap">
      <span v-for="(part, index) in shown" :key="index" class="min-w-0 pl-4 [overflow-wrap:anywhere]"
        ><span v-if="index" class="-ml-4 inline-block w-4 whitespace-pre text-center"> · </span
        ><slot :part="part" :index="index">{{ part }}</slot></span
      >
    </span>
  </span>
</template>
