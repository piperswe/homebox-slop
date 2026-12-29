<template>
  <div :class="inline ? 'sm:grid sm:grid-cols-4 sm:items-start sm:gap-4' : 'flex w-full flex-col gap-1.5'">
    <FieldLabel
      :for="id"
      :class="{ 'py-2': inline }"
      :label="label"
      :counter="counter"
      :counter-id="counterId"
      :invalid="!!message"
    />
    <div :class="inline ? 'col-span-3 mt-2 flex w-full flex-col gap-1.5' : 'contents'">
      <Textarea
        v-bind="control"
        :id="id"
        ref="field"
        v-model="value"
        :autosize="inline"
        :placeholder="placeholder"
        :maxlength="maxLength >= 0 ? maxLength : undefined"
        class="w-full resize-none"
        :class="{ 'min-h-[112px]': !inline }"
        @keydown="handleKeyDown"
      />
      <FieldMessage :id="messageId" :message="message" />
    </div>
  </div>
</template>

<script lang="ts" setup>
  import FieldLabel from "./FieldLabel.vue";
  import FieldMessage from "./FieldMessage.vue";
  import { useFieldLength } from "./field-length";
  import { Textarea } from "~/components/ui/textarea";

  const props = defineProps({
    label: {
      type: String,
      required: true,
    },
    modelValue: {
      type: String,
      required: true,
    },
    placeholder: {
      type: String,
      default: "",
    },
    inline: {
      type: Boolean,
      default: false,
    },
    maxLength: {
      type: Number,
      default: -1,
      required: false,
    },
    minLength: {
      type: Number,
      default: -1,
      required: false,
    },
  });

  const id = useId();
  const emit = defineEmits<{ "update:modelValue": [value: string] }>();
  const value = useVModel(props, "modelValue", emit);
  const field = useTemplateRef<InstanceType<typeof Textarea>>("field");

  const { counter, counterId, message, messageId, control } = useFieldLength({
    text: value,
    min: () => props.minLength,
    max: () => props.maxLength,
    element: () => field.value?.element,
  });

  const handleKeyDown = (event: KeyboardEvent) => {
    if (!(event.ctrlKey || event.metaKey) || event.key !== "Enter" || event.isComposing || event.repeat) return;
    const form = field.value?.element?.form;
    if (!form) return;
    event.preventDefault();
    form.requestSubmit();
  };
</script>
