<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { fromMicros, toMicros } from "~~/lib/ai-settings";

  // A dollar amount kept as millionths of a dollar. An empty box means
  // `blank`: either no limit (0) or a price that is not known (undefined).
  const props = defineProps<{ blank?: number; placeholder?: string; field?: string }>();
  const micros = defineModel<number | undefined>();
  const { t } = useI18n();
  const text = ref(fromMicros(micros.value));
  const parse = (value: string) => (value.trim() ? toMicros(value) : props.blank);
  const invalid = computed(() => !!text.value.trim() && toMicros(text.value) === undefined);
  watch(micros, value => {
    if (invalid.value || parse(text.value) !== value) text.value = fromMicros(value);
  });
  function typed(event: Event) {
    text.value = (event.target as HTMLInputElement).value;
    if (!invalid.value) micros.value = parse(text.value);
  }
</script>

<template>
  <input
    :value="text"
    inputmode="decimal"
    autocomplete="off"
    :placeholder="placeholder"
    :data-field="field"
    :aria-invalid="invalid"
    @input="typed"
  />
  <small v-if="invalid" role="alert" data-ai-money-error>{{ t("ai.money_invalid") }}</small>
</template>
