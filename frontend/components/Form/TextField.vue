<template>
  <div
    v-bind="wrapperAttrs()"
    :class="[
      inline ? 'sm:grid sm:grid-cols-4 sm:items-start sm:gap-4' : 'flex w-full flex-col gap-1.5',
      wrapperClass(),
    ]"
  >
    <FieldLabel
      :for="fieldId"
      :class="{ 'py-2': inline }"
      :label="label"
      :counter="counter"
      :counter-id="counterId"
      :invalid="!!message"
    />
    <div :class="inline ? 'col-span-3 mt-2 flex w-full flex-col gap-1.5' : 'contents'">
      <Input
        v-bind="mergeProps(inputAttrs(), control)"
        :id="fieldId"
        ref="input"
        v-model="value"
        :name="name"
        :placeholder="placeholder"
        :type="type"
        :autocomplete="autocomplete"
        :min="min"
        :max="max"
        :step="step"
        :maxlength="nativeMaxLength"
        :passwordrules="passwordrules"
        :required="required"
        class="w-full"
      />
      <FieldMessage :id="messageId" :message="message" />
    </div>
  </div>
</template>

<script lang="ts" setup>
  import { mergeProps } from "vue";
  import FieldLabel from "./FieldLabel.vue";
  import FieldMessage from "./FieldMessage.vue";
  import { useFieldLength } from "./field-length";
  import { countPasswordCharacters } from "~/lib/passwords";
  import { Input } from "~/components/ui/input";

  defineOptions({
    inheritAttrs: false,
  });

  const attrs = useAttrs();

  const props = defineProps({
    id: {
      type: String,
      default: undefined,
    },
    label: {
      type: String,
      default: "",
    },
    modelValue: {
      type: [String, Number],
      default: null,
    },
    required: {
      type: [Boolean],
      default: null,
    },
    type: {
      type: String,
      default: "text",
    },
    name: {
      type: String,
      default: undefined,
    },
    autocomplete: {
      type: String,
      default: undefined,
    },
    passwordrules: {
      type: String,
      default: undefined,
    },
    triggerFocus: {
      type: Boolean,
      default: null,
    },
    inline: {
      type: Boolean,
      default: false,
    },
    placeholder: {
      type: String,
      default: "",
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
    min: {
      type: [String, Number],
      default: undefined,
    },
    max: {
      type: [String, Number],
      default: undefined,
    },
    step: {
      type: [String, Number],
      default: undefined,
    },
    passwordLength: Boolean,
  });

  const generatedId = useId();
  const fieldId = computed(() => props.id ?? generatedId);

  function wrapperClass() {
    return attrs.class;
  }

  function wrapperAttrs() {
    const testId = attrs["data-testid"];
    return testId ? { "data-testid": testId } : {};
  }

  function inputAttrs() {
    const { class: _class, "data-testid": _testId, ...rest } = attrs;
    return rest;
  }

  const input = useTemplateRef<InstanceType<typeof Input>>("input");
  const emit = defineEmits<{ "update:modelValue": [value: string | number | null] }>();
  const value = useVModel(props, "modelValue", emit);
  const isText = computed(() => ["text", "search", "tel", "url", "email", "password"].includes(props.type));
  const nativeMaxLength = computed(() =>
    isText.value && !props.passwordLength && props.maxLength >= 0 ? props.maxLength : undefined
  );
  const { counter, counterId, message, messageId, control } = useFieldLength({
    text: () => (isText.value ? value.value : null),
    min: () => props.minLength,
    max: () => props.maxLength,
    measure: () => (props.passwordLength ? countPasswordCharacters : undefined),
    element: () => input.value?.element,
    describedBy: () => attrs["aria-describedby"] as string | undefined,
  });

  // Only when it is asked for: an effect also runs when the dialog renders again, and would
  // take the focus from a list that was just opened there.
  watch(
    [() => props.triggerFocus, () => input.value?.element],
    ([wanted, element]) => {
      if (wanted) element?.focus();
    },
    { immediate: true, flush: "post" }
  );
</script>
