<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MountedUsageView } from "~/lib/api/types/data-contracts";

  const props = defineProps<{ itemId: string; unit: string; refreshVersion: number }>();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const { t } = useI18n();
  const open = ref(false);
  const usage = ref<MountedUsageView>();
  const error = ref(false);
  const loading = ref(false);
  watch(
    [open, tenant, session, readOnly, () => props.itemId, () => props.unit, () => props.refreshVersion],
    async ([shown, group, user, offline, item, unit], _, cleanup) => {
      usage.value = undefined;
      error.value = false;
      loading.value = false;
      if (!shown || !group || !user || offline) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      loading.value = true;
      const result = await garageRequest(
        api.garage.componentUsage(group, item, "distance", unit, undefined, controller.signal),
        controller.signal
      );
      if (!result || controller.signal.aborted) return;
      loading.value = false;
      if (result.error) error.value = true;
      else usage.value = result.data;
    },
    { flush: "sync" }
  );
</script>

<template>
  <details @toggle="open = ($event.target as HTMLDetailsElement).open">
    <summary class="min-h-8 cursor-pointer font-medium">{{ t("garage_wheels.mounted_distance") }}</summary>
    <p v-if="loading" role="status">{{ t("global.loading") }}</p>
    <p v-else-if="error" role="alert">{{ t("garage_wheels.load_error") }}</p>
    <dl v-else-if="usage" class="space-y-1">
      <div>
        <dt class="inline font-medium">{{ t("garage_wheels.confirmed") }}</dt>
        <dd class="ms-1 inline">{{ usage.known == null ? t("garage.missing") : `${usage.known} ${usage.unit}` }}</dd>
        <dd v-if="usage.measuredThrough">
          {{ t("garage_parts.usage_through", { date: fmtDate(usage.measuredThrough) }) }}
        </dd>
      </div>
      <div v-if="usage.prior">
        <dt class="inline font-medium">{{ t("garage_wheels.starting_distance") }}</dt>
        <dd class="ms-1 inline">
          {{ usage.prior.value }} {{ usage.prior.unit }}
          <span v-if="!usage.prior.complete">({{ t("garage_wheels.incomplete") }})</span>
        </dd>
      </div>
      <div v-if="usage.gaps.length">
        <dt class="font-medium">{{ t("garage_wheels.incomplete") }}</dt>
        <dd>
          <ul class="list-disc ps-5">
            <li v-for="gap in usage.gaps" :key="gap">{{ t(`garage_parts.${gap}`, gap) }}</li>
          </ul>
        </dd>
      </div>
    </dl>
  </details>
</template>
