<script setup lang="ts">
  // Construction and shielding are free text, but a new profile stores the word
  // "unknown" in them. That reads as an empty field. It is stored until the
  // first edit; after that the text is saved as typed.
  const UNKNOWN = "unknown";
  defineProps<{ label: string }>();
  const stored = defineModel<string>({ required: true });
  const { optionLabel } = useCableDisplay();
  const text = ref(stored.value === UNKNOWN ? "" : stored.value);
  watch(text, value => {
    stored.value = value;
  });
</script>

<template>
  <label class="cable-label"
    >{{ label }}<input v-model="text" class="cable-field" :placeholder="optionLabel(UNKNOWN)"
  /></label>
</template>
