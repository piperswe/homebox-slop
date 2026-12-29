<template>
  <div v-if="!inline" v-bind="wrapperAttrs()" class="flex w-full flex-col gap-1.5" :class="wrapperClass()">
    <Label :for="fieldId" class="flex w-full px-1">
      <span> {{ label }} </span>
      <span class="grow" />
      <span
        :class="{
          'text-destructive': hasLengthError,
        }"
      >
        {{ characterCountText }}
      </span>
    </Label>
    <Input
      v-bind="inputAttrs()"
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
      @input="handleInput"
    />
  </div>
  <div v-else v-bind="wrapperAttrs()" class="sm:grid sm:grid-cols-4 sm:items-start sm:gap-4" :class="wrapperClass()">
    <Label class="flex w-full px-1 py-2" :for="fieldId">
      <span> {{ label }} </span>
      <span class="grow" />
      <span
        :class="{
          'text-destructive': hasLengthError,
        }"
      >
        {{ characterCountText }}
      </span>
    </Label>
    <Input
      v-bind="inputAttrs()"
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
      class="col-span-3 mt-2 w-full"
      @input="handleInput"
    />
  </div>
</template>

<script lang="ts" setup>
  import { useI18n } from "vue-i18n";
  import { fieldLengthIndicator, fieldLengthIssue } from "./field-length";
  import { countPasswordCharacters } from "~/lib/passwords";
  import { Label } from "~/components/ui/label";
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

  const { t } = useI18n();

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
  const isDirty = ref(false);
  const isText = computed(() => ["text", "search", "tel", "url", "email", "password"].includes(props.type));
  const nativeMaxLength = computed(() =>
    isText.value && !props.passwordLength && props.maxLength >= 0 ? props.maxLength : undefined
  );
  const measure = computed(() => (props.passwordLength ? countPasswordCharacters : undefined));

  function updateValidity(element: HTMLInputElement | null | undefined, text: string | number | null) {
    const issue =
      isText.value && typeof text === "string"
        ? fieldLengthIssue(text, props.minLength, props.maxLength, measure.value)
        : undefined;
    let message = "";
    if (issue === "min") {
      message = t(props.passwordLength ? "components.form.too_short_characters" : "components.form.too_short_bytes", {
        min: props.minLength,
      });
    }
    if (issue === "max") {
      message = t(props.passwordLength ? "components.form.too_long_characters" : "components.form.too_long_bytes", {
        max: props.maxLength,
      });
    }
    element?.setCustomValidity(message);
  }

  function handleInput(event: Event) {
    isDirty.value = true;
    if (event.target instanceof HTMLInputElement) {
      updateValidity(event.target, event.target.value);
    }
  }

  watchPostEffect(() => {
    if (props.triggerFocus) input.value?.element?.focus();
  });
  watchPostEffect(() => updateValidity(input.value?.element, value.value));

  const hasLengthError = computed(() => {
    return (
      isDirty.value &&
      isText.value &&
      typeof value.value === "string" &&
      Boolean(fieldLengthIssue(value.value, props.minLength, props.maxLength, measure.value))
    );
  });

  const characterCountText = computed(() => {
    if (!isText.value || typeof value.value !== "string") {
      return "";
    }
    const minLabel = props.minLength >= 0 ? t("components.form.min_length", { min: props.minLength }) : "";
    return fieldLengthIndicator(value.value, props.maxLength, minLabel, measure.value);
  });
</script>
