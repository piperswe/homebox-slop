<template>
  <div
    ref="el"
    class="grid h-24 w-full place-content-center border-2 border-dashed border-primary"
    :class="highlighted ? 'bg-primary bg-opacity-10' : ''"
  >
    <slot />
  </div>
</template>

<script setup lang="ts">
  const props = defineProps({
    modelValue: {
      type: Boolean,
      required: false,
    },
  });

  const emit = defineEmits(["update:modelValue", "drop"]);

  const el = ref<HTMLDivElement>();
  const { isOverDropZone } = useDropZone(el, files => {
    emit("drop", files);
  });

  const highlighted = ref(props.modelValue);
  watch(
    () => props.modelValue,
    value => (highlighted.value = value)
  );
  watch(isOverDropZone, value => {
    highlighted.value = value;
    emit("update:modelValue", value);
  });
  onBeforeUnmount(() => {
    if (isOverDropZone.value) emit("update:modelValue", false);
  });
</script>

<style scoped></style>
