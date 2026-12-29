<template>
  <div class="flex w-full min-w-0 flex-col gap-1.5">
    <FormTextField
      v-if="field.type === 'number'"
      v-model.number="field.numberValue"
      type="number"
      step="1"
      :label="$t('global.value')"
    />
    <FormCheckbox v-else-if="field.type === 'boolean'" v-model="field.booleanValue" :label="$t('global.value')" />
    <FormDatePicker
      v-else-if="field.type === 'time'"
      :model-value="fieldCalendarDay(field.timeValue)"
      :label="$t('global.value')"
      @update:model-value="day => setFieldCalendarDay(field, day)"
    />
    <FormTextField v-else v-model="field.textValue" :label="$t('global.value')" :max-length="500" />
    <!-- This form once offered a text box for every type, so a typed field can hold text that nothing else shows. -->
    <p v-if="field.type !== 'text' && field.textValue" class="break-words px-1 text-sm text-muted-foreground">
      {{ $t("items.earlier_text", { text: field.textValue }) }}
    </p>
  </div>
</template>

<script setup lang="ts">
  import FormCheckbox from "./Checkbox.vue";
  import FormDatePicker from "./DatePicker.vue";
  import FormTextField from "./TextField.vue";
  import { fieldCalendarDay, setFieldCalendarDay } from "~/lib/custom-fields";
  import type { EntityFieldData } from "~~/lib/api/types/data-contracts";

  const field = defineModel<EntityFieldData>({ required: true });
</script>
