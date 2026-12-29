<script setup lang="ts">
  /** Names what an item has no value for, each opening the edit form at that field. */
  defineProps<{
    itemId: string;
    fields: { key: string; label: string; hash: string; id?: string }[];
  }>();
  const route = useRoute();
</script>

<template>
  <p v-if="fields.length" class="flex flex-wrap items-baseline gap-x-3 text-sm" data-testid="missing-fields">
    <span class="text-muted-foreground">{{ $t("items.not_filled_in_list") }}</span>
    <NuxtLink
      v-for="field in fields"
      :id="field.id"
      :key="field.key"
      v-write-guard
      class="inline-flex min-h-10 scroll-mt-24 items-center underline underline-offset-4 sm:min-h-8"
      :to="{
        path: `/item/${itemId}/edit`,
        hash: '#' + field.hash,
        state: { itemReturn: route.fullPath },
      }"
      >{{ field.label }}</NuxtLink
    >
  </p>
</template>
