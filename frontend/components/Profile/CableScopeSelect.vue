<script setup lang="ts">
  const scope = defineModel<"none" | "read" | "write">({ required: true });
</script>

<template>
  <label class="mb-2 flex flex-col gap-1 text-sm">
    {{ $t("cables.access.label") }}
    <select v-model="scope" class="rounded-md border bg-background p-2">
      <option value="none">{{ $t("cables.access.none") }}</option>
      <option value="read">{{ $t("cables.access.read") }}</option>
      <option value="write">{{ $t("cables.access.write") }}</option>
    </select>
  </label>
</template>
