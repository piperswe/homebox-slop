<template>
  <div v-if="!inline" class="flex w-full flex-col gap-1.5">
    <Label :for="id" class="flex w-full px-1">
      <span>{{ label }}</span>
      <span class="grow" />
      <span :class="{ 'text-destructive': isLengthInvalid }">
        {{ lengthIndicator }}
      </span>
    </Label>
    <Textarea
      :id="id"
      ref="field"
      v-model="value"
      :placeholder="placeholder"
      :maxlength="maxLength >= 0 ? maxLength : undefined"
      class="min-h-[112px] w-full resize-none"
      @input="handleInput"
      @keydown="handleKeyDown"
    />
  </div>
  <div v-else class="sm:grid sm:grid-cols-4 sm:items-start sm:gap-4">
    <Label :for="id" class="flex w-full px-1 py-2">
      <span>{{ label }}</span>
      <span class="grow" />
      <span :class="{ 'text-destructive': isLengthInvalid }">
        {{ lengthIndicator }}
      </span>
    </Label>
    <Textarea
      :id="id"
      ref="field"
      v-model="value"
      autosize
      :placeholder="placeholder"
      :maxlength="maxLength >= 0 ? maxLength : undefined"
      class="col-span-3 mt-2 w-full resize-none"
      @input="handleInput"
      @keydown="handleKeyDown"
    />
  </div>
</template>

<script lang="ts" setup>
  import { computed } from "vue";
  import { useI18n } from "vue-i18n";
  import { fieldLengthIndicator, fieldLengthIssue } from "./field-length";
  import { Label } from "~/components/ui/label";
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
  const { t } = useI18n();

  const isLengthInvalid = computed(() => Boolean(fieldLengthIssue(value.value, props.minLength, props.maxLength)));
  const lengthIndicator = computed(() => {
    const minLabel = props.minLength >= 0 ? t("components.form.min_length", { min: props.minLength }) : "";
    return fieldLengthIndicator(value.value, props.maxLength, minLabel);
  });

  function updateValidity(element: HTMLTextAreaElement | null | undefined, text: string) {
    const issue = fieldLengthIssue(text, props.minLength, props.maxLength);
    let message = "";
    if (issue === "min") message = t("components.form.too_short_bytes", { min: props.minLength });
    if (issue === "max") message = t("components.form.too_long_bytes", { max: props.maxLength });
    element?.setCustomValidity(message);
  }

  function handleInput(event: Event) {
    if (event.target instanceof HTMLTextAreaElement) {
      updateValidity(event.target, event.target.value);
    }
  }

  watchPostEffect(() => updateValidity(field.value?.element, value.value));

  const handleKeyDown = (event: KeyboardEvent) => {
    if (!(event.ctrlKey || event.metaKey) || event.key !== "Enter" || event.isComposing || event.repeat) return;
    const form = field.value?.element?.form;
    if (!form) return;
    event.preventDefault();
    form.requestSubmit();
  };
</script>
