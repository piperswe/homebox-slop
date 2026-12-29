<template>{{ text }}</template>

<script setup lang="ts">
  import { computed, shallowRef } from "vue";
  import { useI18n } from "vue-i18n";
  import { onReconnect } from "~/composables/use-connectivity";
  import type { MoneyAmount } from "~/lib/money";

  /** An amount in the collection's currency. One that is not known shows as a dash. */
  const props = defineProps<{ amount: MoneyAmount }>();

  const { t } = useI18n();
  const app = useNuxtApp();
  const format = shallowRef<(value: MoneyAmount) => string>();
  let disposed = false;
  let loading = false;

  async function loadFormatter() {
    if (loading || disposed) return;
    loading = true;
    try {
      const loaded = await app.runWithContext(() => useFormatCurrency());
      if (!disposed) format.value = value => app.runWithContext(() => loaded(value)) as string;
    } catch {
      if (!disposed) format.value ??= value => app.runWithContext(() => fmtMoney(value, "")) as string;
    } finally {
      loading = false;
    }
  }

  const stop = onReconnect(() => void loadFormatter());
  onBeforeUnmount(() => {
    disposed = true;
    stop();
  });
  void loadFormatter();

  const text = computed(() => (format.value ? format.value(props.amount) : t("global.loading")));
</script>
