<script setup lang="ts">
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import MarkdownEditor from "~/components/Form/MarkdownEditor.vue";
  import FormDatePicker from "~/components/Form/DatePicker.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import type { ItemFormField } from "~/lib/item-form";

  defineProps<{ field: ItemFormField }>();
  // eslint-disable-next-line @typescript-eslint/no-explicit-any -- the field's kind decides the value's type
  const value = defineModel<any>({ required: true });
</script>

<template>
  <div :id="`edit-${field.ref}`" class="scroll-mt-32 border-b px-4 pb-4 pt-2 last:border-b-0 sm:px-6">
    <FormTextArea
      v-if="field.type === 'textarea'"
      v-model="value"
      :label="$t(field.label)"
      inline
      :max-length="field.maxLength"
      :min-length="field.minLength"
    />
    <MarkdownEditor
      v-else-if="field.type === 'markdown'"
      v-model="value"
      :label="$t(field.label)"
      :max-length="field.maxLength"
      :min-length="field.minLength"
    />
    <FormTextField
      v-else-if="field.type === 'text'"
      v-model="value"
      :label="$t(field.label)"
      inline
      type="text"
      :max-length="field.maxLength"
      :min-length="field.minLength"
    />
    <FormTextField
      v-else-if="field.type === 'number'"
      v-model.number="value"
      type="number"
      step="any"
      :min="field.min"
      :label="$t(field.label)"
      inline
    />
    <FormDatePicker v-else-if="field.type === 'date'" v-model="value" :label="$t(field.label)" inline />
    <FormCheckbox v-else v-model="value" :label="$t(field.label)" inline />
  </div>
</template>
