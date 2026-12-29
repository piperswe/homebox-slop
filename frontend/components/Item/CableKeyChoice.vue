<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import type { FormSelectValue } from "~/lib/form-select";

  // The server accepts any text for these properties, so the values that have a
  // name are offered and everything else is typed.
  const OTHER = false;
  const props = defineProps<{ label: string; known: readonly string[] }>();
  const value = defineModel<string | null>();
  const { optionLabel } = useCableDisplay();
  const custom = ref(!!value.value && !props.known.includes(value.value));
  // Typing a known word under "Other" must not take the text field away.
  let own = value.value;
  watch(value, next => {
    if (next !== own) custom.value = !!next && !props.known.includes(next);
    own = next;
  });

  function choose(next: FormSelectValue) {
    custom.value = next === OTHER;
    set(typeof next === "string" ? next : null);
  }

  function set(next: string | null) {
    own = next;
    value.value = next;
  }
</script>

<template>
  <label class="cable-label"
    >{{ label }}
    <FormSelect
      :model-value="custom ? OTHER : (value as FormSelectValue)"
      required
      class="border-foreground/70"
      :options="[
        ...known.map(key => ({ value: key, label: optionLabel(key) })),
        { value: OTHER, label: optionLabel('other') },
      ]"
      @update:model-value="choose"
  /></label>
  <label v-if="custom" class="cable-label"
    >{{ $t("cables.ui.other_value") }}
    <input :value="value ?? ''" class="cable-field" required @input="set(($event.target as HTMLInputElement).value)"
  /></label>
</template>
