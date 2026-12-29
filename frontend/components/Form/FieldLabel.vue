<script setup lang="ts">
  import { Label } from "~/components/ui/label";

  /** A field's label, with how much of the limit is used when that is nearly all of it. */
  defineProps<{ label?: string | null; counter: string; counterId: string; invalid?: boolean }>();
</script>

<template>
  <Label class="flex w-full min-w-0 items-baseline gap-2 px-1">
    <span class="min-w-0 grow">{{ label }}</span>
    <span v-if="counter" :id="counterId" class="tabular-nums" :class="{ 'text-destructive': invalid }">{{
      counter
    }}</span>
  </Label>
</template>
