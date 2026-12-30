<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";

  export type ServiceFilterDraft = Record<
    "operation" | "providerId" | "dateFrom" | "dateTo" | "mileageMin" | "mileageMax",
    string
  >;

  const emit = defineEmits<{ apply: [filters: ServiceFilterDraft] }>();
  const draft = reactive<ServiceFilterDraft>({
    operation: "",
    providerId: "",
    dateFrom: "",
    dateTo: "",
    mileageMin: "",
    mileageMax: "",
  });
  const { t } = useI18n();
</script>

<template>
  <details class="rounded border p-3">
    <summary>{{ t("service_log.filters") }}</summary>
    <form class="mt-3 grid gap-2 sm:grid-cols-3" @submit.prevent="emit('apply', { ...draft })">
      <label
        v-for="[field, label] in Object.entries({
          operation: 'operation_filter',
          providerId: 'provider_filter',
          dateFrom: 'from',
          dateTo: 'to',
          mileageMin: 'min_miles',
          mileageMax: 'max_miles',
        })"
        :key="field"
        class="grid gap-1"
      >
        {{ t(`service_log.${label}`)
        }}<input
          v-model="draft[field as keyof typeof draft]"
          :type="field.startsWith('date') ? 'date' : 'text'"
          class="min-w-0 rounded border bg-background p-2"
        />
      </label>
      <Button variant="outline" type="submit" size="sm">{{ t("service_log.apply_filters") }}</Button>
      <slot />
    </form>
  </details>
</template>
