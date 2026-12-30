<script setup lang="ts">
  /** What is wrong with a field, under it. */
  defineProps<{ id: string; message: string }>();
</script>

<template>
  <p v-if="message" :id="id" role="alert" class="px-1 text-sm text-destructive">{{ message }}</p>
</template>
