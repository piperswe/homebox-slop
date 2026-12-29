<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  const scope = defineModel<"none" | "read" | "write">({ required: true });
</script>

<template>
  <label class="mb-2 flex flex-col gap-1 text-sm">
    {{ $t("cables.access.label") }}
    <FormSelect
      v-model="scope"
      :options="[
        { value: 'none', label: $t('cables.access.none') },
        { value: 'read', label: $t('cables.access.read') },
        { value: 'write', label: $t('cables.access.write') },
      ]"
    />
  </label>
</template>
