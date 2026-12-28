<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  defineProps<{ failed: boolean }>();
  defineEmits<{ retry: [] }>();
</script>

<template>
  <div v-if="failed" class="flex flex-wrap items-center gap-3 p-4" role="alert">
    {{ $t("items.toast.failed_load_item") }}
    <Button variant="outline" @click="$emit('retry')">{{ $t("garage.retry") }}</Button>
  </div>
  <p v-else class="p-4" role="status">{{ $t("global.loading") }}</p>
</template>
