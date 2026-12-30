<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { editableLength, millimetres, units, type LengthUnit } from "~/lib/cable-profile";

  /** A length in the unit the reader thinks in. The value is whole millimetres, or null when empty. */
  const props = defineProps<{ label: string; min?: number; required?: boolean; placeholder?: string }>();
  const length = defineModel<number | null | undefined>({ required: true });

  const { isImperial } = useMeasurement();
  const id = useId();
  const preferred = () => (isImperial.value ? "ft" : "m") as LengthUnit;
  const amount = ref<number | "">("");
  const unit = ref<LengthUnit>(preferred());

  watch(
    length,
    value => {
      if ((value ?? null) === millimetres(amount.value, unit.value)) return;
      if (value == null) {
        amount.value = "";
        return;
      }
      const shown = editableLength(value, unit.value);
      amount.value = shown.value;
      unit.value = shown.unit;
    },
    { immediate: true }
  );
  watch([amount, unit], () => {
    const value = millimetres(amount.value, unit.value);
    if (value !== (length.value ?? null)) length.value = value;
  });
</script>

<template>
  <div class="cable-label">
    <label :for="id">{{ props.label }}</label>
    <div class="flex gap-2">
      <input
        :id="id"
        v-model.number="amount"
        class="cable-field"
        type="number"
        inputmode="decimal"
        step="any"
        :min="(min ?? 0) / units[unit]"
        :required="required"
        :placeholder="placeholder"
      />
      <div class="w-20 shrink-0">
        <FormSelect
          v-model="unit"
          class="border-foreground/70"
          :aria-label="$t('cables.ui.unit_of', { field: label })"
          :options="(Object.keys(units) as LengthUnit[]).map(value => ({ value, label: value }))"
        />
      </div>
    </div>
  </div>
</template>
