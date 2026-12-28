<template>
  <Suspense>
    <template #default>
      {{ formattedValue }}
    </template>
    <template #fallback> {{ $t("global.loading") }} </template>
  </Suspense>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";
  import { useI18n } from "vue-i18n";
  import { onReconnect } from "~/composables/use-connectivity";
  import { fmtCurrency } from "~/composables/utils";

  const { t } = useI18n();

  type Props = {
    amount: string | number;
  };

  const props = defineProps<Props>();

  type AsyncReturnType<T extends (...args: unknown[]) => unknown> = Awaited<ReturnType<T>>;

  const fmt = ref<AsyncReturnType<typeof useFormatCurrency> | null>(null);

  const app = useNuxtApp();
  const locale = getLocaleCode();
  let disposed = false;
  let loading = false;

  async function loadFormatter() {
    if (loading || disposed) return;
    loading = true;
    try {
      const format = await app.runWithContext(() => useFormatCurrency());
      if (!disposed) fmt.value = value => app.runWithContext(() => format(value)) as string;
    } catch {
      if (!disposed) fmt.value ??= value => fmtCurrency(value, "", locale);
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

  const formattedValue = computed(() => {
    if (!fmt.value) {
      return t("global.loading");
    }

    if (!props.amount || props.amount === "0") {
      return fmt.value(0);
    }

    return fmt.value(props.amount);
  });
</script>
