<script setup lang="ts">
  import { sameNameIn } from "~~/lib/same-name";

  /** Says so when a record beside this one has the same name. It never stops anyone from using it. */
  const props = defineProps<{ name: string | null; siblings: { id: string; name: string }[]; self?: string }>();
  const existing = computed(() => sameNameIn(props.siblings, props.name, props.self));
</script>

<template>
  <p role="status" class="px-1 text-sm text-muted-foreground empty:hidden">
    {{ existing ? $t("global.same_name", { name: existing.name }) : "" }}
  </p>
</template>
