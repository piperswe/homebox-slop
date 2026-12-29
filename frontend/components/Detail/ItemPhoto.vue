<script setup lang="ts">
  const props = defineProps<{
    title: string;
    thumbnail?: string;
    original?: string;
    count: number;
  }>();
  defineEmits<{ open: []; all: [] }>();
  // A thumbnail can be missing or unreadable when the photo itself is fine.
  const sources = computed(() => [...new Set([props.thumbnail, props.original])].filter(source => !!source));
  const attempt = ref(0);
  watch(
    () => sources.value.join("\n"),
    () => (attempt.value = 0),
    { flush: "sync" }
  );
</script>

<template>
  <div v-if="sources[attempt]" class="space-y-2 lg:w-72 lg:shrink-0" data-testid="item-photo">
    <button
      type="button"
      class="block w-full overflow-hidden rounded-lg border bg-card focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      :aria-label="$t('items.open_photo', { title })"
      @click="$emit('open')"
    >
      <img
        class="mx-auto max-h-64 w-full object-contain lg:max-h-96"
        :src="sources[attempt]"
        :alt="title"
        @error="attempt++"
      />
    </button>
    <button
      v-if="count > 1"
      type="button"
      class="inline-flex min-h-10 items-center text-sm underline underline-offset-4"
      @click="$emit('all')"
    >
      {{ $t("items.all_photos", { count }) }}
    </button>
  </div>
</template>
