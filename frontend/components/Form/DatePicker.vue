<template>
  <div ref="root" data-date-picker class="flex w-full flex-col gap-1.5">
    <Label :for="`dp-input-${uid}`" class="px-1">{{ label }}</Label>
    <VueDatePicker
      :key="dateOrderKey"
      v-model="selected"
      :uid="uid"
      :enable-time-picker="false"
      clearable
      :dark="isDark"
      :locale="pickerLocale"
      :select-text="t('global.select')"
      :cancel-text="t('global.cancel')"
      :format="formatDate"
      :aria-labels="{ input: label }"
      :state="describedby ? false : undefined"
    />
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { formatLocale } from "~/lib/format-locale";
  import VueDatePicker from "@vuepic/vue-datepicker";
  import "@vuepic/vue-datepicker/dist/main.css";
  import { isDateOnlyString, parseDateOnly, toDateOnlyString } from "~/lib/datelib/dateOnly";
  import { Label } from "@/components/ui/label";
  import { darkThemes } from "~/lib/data/themes";

  const emit = defineEmits(["update:modelValue", "update:text"]);

  const props = defineProps({
    modelValue: {
      type: [Date, String] as unknown as () => Date | string | null,
      required: false,
      default: null,
    },
    label: {
      type: String,
      default: "Date",
    },
    /** The message that says what is wrong with this date. */
    describedby: {
      type: String,
      default: undefined,
    },
  });

  const uid = useId();
  const isDark = useIsThemeInList(darkThemes);

  const { t, locale } = useI18n();
  const preferences = useViewPreferences();
  const pickerLocale = computed(() => formatLocale(preferences.value.overrideFormatLocale || locale.value));
  // The picker keeps the text it rendered, and loses the date behind it when only the
  // formatter changes, so a change of date order remounts it.
  const dateOrderKey = computed(() => preferences.value.dateFormat + " " + pickerLocale.value);
  // The picker has no property for the description of its input.
  const root = useTemplateRef<HTMLElement>("root");
  watch(
    [() => props.describedby, dateOrderKey, root],
    ([id]) => {
      const input = root.value?.querySelector("input");
      if (id) input?.setAttribute("aria-describedby", id);
      else input?.removeAttribute("aria-describedby");
    },
    { flush: "post" }
  );
  const formatDate = (date: Date | string | number) => fmtDate(date, "human", "date");

  const selected = computed<Date | null>({
    get() {
      // String
      if (typeof props.modelValue === "string") {
        // Empty string
        if (props.modelValue === "") {
          return null;
        }

        // Invalid Date string
        if (props.modelValue === "Invalid Date") {
          return null;
        }

        // YYYY-MM-DD is read through local components. `new Date("2026-04-18")`
        // would be UTC midnight, which the calendar then highlights as the
        // 17th for anyone west of Greenwich.
        if (isDateOnlyString(props.modelValue)) {
          // parseDateOnly also rejects impossible days. Those must not reach
          // the constructor below: `new Date("2026-02-30")` rolls over to
          // March 2 rather than failing, and the picker would then re-emit
          // that invented date on the next save.
          const parsed = parseDateOnly(props.modelValue);
          return parsed && parsed.getFullYear() >= 1000 ? parsed : null;
        }

        // Timestamps from older records still fall back to the plain
        // constructor.
        const parsed = new Date(props.modelValue);
        return isNaN(parsed.getTime()) || parsed.getFullYear() < 1000 ? null : parsed;
      }

      // Date
      if (props.modelValue instanceof Date) {
        if (props.modelValue.getFullYear() < 1000) {
          return null;
        }

        if (isNaN(props.modelValue.getTime())) {
          return null;
        }

        // Valid Date
        return props.modelValue;
      }

      return null;
    },
    set(value: Date | null) {
      // Always a YYYY-MM-DD string built from local components. Emitting a
      // Date instead would let JSON.stringify serialize it as a UTC instant,
      // which lands on the previous day for every user west of Greenwich and
      // shifts again on each subsequent save. Every field this picker drives
      // is a calendar date (types.Date on the backend), so there is no case
      // where a Date object is the right thing to emit — a timestamp field
      // should use VueDatePicker directly.
      emit("update:modelValue", value ? toDateOnlyString(value) : "");
    },
  });
</script>

<style scoped>
  /* The input looks like the other ones of a form. The calendar keeps the look of the library. */
  [data-date-picker] :deep(.dp__main),
  [data-date-picker] :deep(.dp__input) {
    font-family: inherit;
  }

  [data-date-picker] :deep(.dp__input) {
    height: 2.5rem;
    border-radius: calc(var(--radius) - 2px);
    background-color: hsl(var(--background));
    color: hsl(var(--foreground));
    font-size: 1rem;
    line-height: 1.5rem;
  }

  [data-date-picker] :deep(.dp__input:not(.dp__input_invalid)) {
    border-color: hsl(var(--input));
  }

  @media (min-width: 768px) {
    [data-date-picker] :deep(.dp__input) {
      font-size: 0.875rem;
    }
  }

  [data-date-picker] :deep(.dp__input:focus-visible) {
    outline: 2px solid hsl(var(--ring));
    outline-offset: 2px;
  }

  [data-date-picker] :deep(.dp__input_icon),
  [data-date-picker] :deep(.dp--clear-btn) {
    color: hsl(var(--muted-foreground));
  }
</style>
