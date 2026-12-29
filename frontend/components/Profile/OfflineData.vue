<template>
  <BaseCard plain-title>
    <template #title>
      <BaseSectionHeader>
        <MdiCloudOffOutline class="-mt-1 mr-2" aria-hidden="true" />
        <span>{{ $t("offline.data.title") }}</span>
        <template #description>{{ $t("offline.data.description") }}</template>
      </BaseSectionHeader>
    </template>

    <div class="space-y-4 px-4 pb-4 text-sm" data-testid="offline-data">
      <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
        <dt class="font-medium">{{ $t("offline.data.connection") }}</dt>
        <dd>{{ connection }}</dd>
        <dt class="font-medium">{{ $t("offline.data.worker") }}</dt>
        <dd>{{ $t(`offline.data.worker_${worker}`) }}</dd>
        <dt class="font-medium">{{ $t("offline.data.entries") }}</dt>
        <dd data-testid="cached-responses">{{ stats?.api ?? $t("offline.data.unknown") }}</dd>
        <dt class="font-medium">{{ $t("offline.data.images") }}</dt>
        <dd>{{ stats?.images ?? $t("offline.data.unknown") }}</dd>
        <dt class="font-medium">{{ $t("offline.data.storage") }}</dt>
        <dd>{{ usage ?? $t("offline.data.unknown") }}</dd>
      </dl>

      <label class="flex flex-wrap items-center gap-2">
        <span class="font-medium">{{ $t("offline.data.retention") }}</span>
        <select v-model.number="retention" class="rounded-md border bg-background px-2 py-1">
          <option v-for="days in RETENTION_OPTIONS" :key="days" :value="days">
            {{ $t("offline.data.days", { count: days }) }}
          </option>
        </select>
      </label>

      <div class="flex flex-wrap gap-2">
        <div v-write-guard>
          <Button variant="secondary" size="sm" :disabled="refreshing || worker !== 'active'" @click="refresh">
            {{ $t("offline.data.refresh") }}
          </Button>
        </div>
        <Button variant="destructive" size="sm" @click="clear">{{ $t("offline.data.clear") }}</Button>
      </div>
    </div>
  </BaseCard>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "~/components/ui/button";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import MdiCloudOffOutline from "~icons/mdi/cloud-off-outline";
  import { cacheOwner, staleData, useConnectivity } from "~~/composables/use-connectivity";
  import {
    cacheStorage,
    clearInventoryCaches,
    getCacheStats,
    loadRetention,
    pruneCaches,
    refreshCachedData,
    RETENTION_OPTIONS,
    saveRetention,
    formatBytes,
  } from "~~/lib/offline/cache";

  const { t } = useI18n();
  const confirm = useConfirm();
  const preferences = useViewPreferences();
  const { status } = useConnectivity();

  const connection = computed(() =>
    status.value === "online" ? t("offline.data.online") : t(`offline.data.status_${status.value}`)
  );

  const worker = ref<"active" | "inactive" | "unavailable">("unavailable");
  const stats = ref<{ api: number; images: number } | null>(null);
  const usage = ref<string | null>(null);
  const refreshing = ref(false);
  const retention = ref(loadRetention());
  let loadSequence = 0;
  let disposed = false;
  let controllerSource: ServiceWorkerContainer | undefined;

  async function load() {
    if (disposed) return;
    const sequence = ++loadSequence;
    const serviceWorker = navigator.serviceWorker;
    worker.value = serviceWorker && cacheStorage() ? (serviceWorker.controller ? "active" : "inactive") : "unavailable";
    const counts = await getCacheStats();
    let size = null;
    try {
      const estimate = await navigator.storage?.estimate();
      if (estimate?.usage !== undefined) size = formatBytes(estimate.usage);
    } catch {
      // Storage usage is optional in some browsers.
    }
    if (!disposed && sequence === loadSequence) {
      stats.value = counts;
      usage.value = size;
    }
  }
  onMounted(() => {
    controllerSource = navigator.serviceWorker;
    controllerSource?.addEventListener?.("controllerchange", load);
    void load();
  });
  onBeforeUnmount(() => {
    disposed = true;
    controllerSource?.removeEventListener?.("controllerchange", load);
  });

  watch(
    retention,
    async (days, _, onCleanup) => {
      let superseded = false;
      const current = () => !superseded && !disposed;
      onCleanup(() => (superseded = true));
      await saveRetention(days);
      if (!current()) return;
      await pruneCaches(days, undefined, undefined, current);
      if (current()) await load();
    },
    { flush: "sync" }
  );

  async function refresh() {
    refreshing.value = true;
    try {
      const result = await refreshCachedData({
        apiBase: `${useAppBase()}api/v1`,
        owner: cacheOwner.get(),
        tenant: preferences.value.collectionId ?? null,
        fetcher: window.fetch.bind(window),
      });
      // Clearing has said what became of the data.
      if (disposed || result.cancelled) return;
      if (result.failed > 0) {
        const total = result.failed + result.refreshed + result.removed;
        toast.error(t("offline.data.refresh_partial", { failed: result.failed, total }));
      } else {
        toast.success(t("offline.data.refreshed"));
      }
    } catch {
      if (!disposed) toast.error(t("offline.data.refresh_failed"));
    } finally {
      refreshing.value = false;
      await load();
    }
  }

  async function clear() {
    const { isCanceled } = await confirm.open({
      title: t("offline.data.clear"),
      message: t("offline.data.clear_confirm"),
      tone: "destructive",
    });
    if (isCanceled) return;

    if (await clearInventoryCaches()) {
      staleData.clear();
      toast.success(t("offline.data.cleared"));
    } else {
      toast.error(t("offline.data.clear_failed"));
    }
    await load();
  }
</script>
