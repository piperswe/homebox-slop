<template>
  <Card class="flex flex-col items-center bg-secondary p-3 text-secondary-foreground shadow">
    <CardHeader class="p-0">
      <CardTitle as="h2" class="text-sm font-medium">{{ title }}</CardTitle>
    </CardHeader>
    <CardContent class="w-full p-0 text-2xl font-bold">
      <FitText>
        <template v-if="value === null">—</template>
        <Currency v-else-if="type === 'currency'" :amount="value" />
        <template v-else-if="type === 'percent'">{{ percentFormatter.format(value / 100) }}</template>
        <template v-else>{{ value }}</template>
      </FitText>
    </CardContent>
    <CardFooter v-if="subtitle" class="p-0 text-center text-xs">{{ subtitle }}</CardFooter>
  </Card>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import Currency from "../Currency.vue";
  import FitText from "../FitText.vue";
  import type { StatsFormat } from "./types";
  import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";

  type Props = {
    title: string;
    value: number | null;
    subtitle?: string;
    type?: StatsFormat;
  };

  const { locale } = useI18n();
  const percentFormatter = computed(() => new Intl.NumberFormat(locale.value, { style: "percent" }));

  withDefaults(defineProps<Props>(), {
    type: "number",
    subtitle: undefined,
  });
</script>

<style></style>
