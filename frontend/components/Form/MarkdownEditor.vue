<script setup lang="ts">
  import { ref, watch } from "vue";
  import FieldLabel from "./FieldLabel.vue";
  import FieldMessage from "./FieldMessage.vue";
  import { useFieldLength } from "./field-length";
  import Markdown from "@/components/global/Markdown.vue";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Textarea } from "@/components/ui/textarea";

  const props = withDefaults(
    defineProps<{
      modelValue?: string | null;
      label?: string | null;
      maxLength?: number;
      minLength?: number;
    }>(),
    {
      modelValue: null,
      label: null,
      maxLength: -1,
      minLength: -1,
    }
  );

  const emit = defineEmits(["update:modelValue"]);

  const local = ref(props.modelValue ?? "");

  watch(
    () => props.modelValue,
    v => {
      if (v !== local.value) local.value = v ?? "";
    }
  );

  watch(local, v => emit("update:modelValue", v === "" ? null : v));

  const showPreview = ref(false);

  const id = useId();

  const field = useTemplateRef<InstanceType<typeof Textarea>>("field");
  const { counter, counterId, message, messageId, control } = useFieldLength({
    text: local,
    min: () => props.minLength,
    max: () => props.maxLength,
    element: () => field.value?.element,
  });
</script>

<template>
  <div class="w-full">
    <div class="mb-2 grid grid-cols-1 items-center gap-2 md:grid-cols-4">
      <div class="min-w-0">
        <FieldLabel :for="id" :label="label" :counter="counter" :counter-id="counterId" :invalid="!!message" />
      </div>

      <div class="col-span-1 flex items-center justify-start gap-2 md:col-span-3 md:justify-end">
        <label :for="`${id}-preview`" class="text-xs text-muted-foreground">{{ $t("global.preview") }}</label>
        <Checkbox :id="`${id}-preview`" v-model="showPreview" />
      </div>
    </div>

    <div class="flex w-full flex-col gap-4">
      <div class="flex flex-col gap-1.5">
        <Textarea v-bind="control" :id="id" ref="field" v-model="local" autosize class="resize-none" />
        <FieldMessage :id="messageId" :message="message" />
      </div>

      <div v-if="showPreview">
        <Markdown :source="local" />
      </div>
    </div>
  </div>
</template>
