<script setup lang="ts">
  import { useDebounceFn } from "@vueuse/core";
  import { Button } from "@/components/ui/button";
  import OwnershipDocuments from "~/components/Garage/OwnershipDocuments.vue";
  import OwnershipRenewals from "~/components/Garage/OwnershipRenewals.vue";
  import OwnershipProvenance from "~/components/Garage/OwnershipProvenance.vue";
  import OwnershipWarranties from "~/components/Garage/OwnershipWarranties.vue";
  import { ServerEvent, onServerEvent } from "~/composables/use-server-events";
  import type { GarageOwnershipSnapshot } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{ itemId: string; showOffline?: boolean; mode?: "documents" | "coverage" }>();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const data = shallowRef<GarageOwnershipSnapshot>();
  const documentsPanel = ref<InstanceType<typeof OwnershipDocuments>>();
  const failed = ref(false);
  const busy = ref(false);
  const route = useRoute();
  const options = ["documents", "warranties", "renewals", "provenance"] as const;
  const sections = computed(() => options.filter(option => props.mode !== "coverage" || option !== "documents"));
  const files = computed(() => props.mode === "documents");
  const section = ref<(typeof options)[number]>(
    props.mode === "coverage" || (!files.value && route.hash === "#garage-ownership") ? "warranties" : "documents"
  );
  let controller: AbortController | undefined;
  let current = true;

  const visible = computed(
    () =>
      data.value &&
      (data.value.enabled ||
        data.value.hasDocuments ||
        data.value.terms.length ||
        data.value.plates.length ||
        data.value.warranties.length ||
        data.value.provenance.length)
  );

  async function load(reset = false) {
    if (!current) return;
    controller?.abort();
    if (reset) data.value = undefined;
    failed.value = false;
    busy.value = false;
    const group = tenant.value;
    const who = session.value;
    const item = props.itemId;
    if (!group || !who || !item || readOnly.value) return;

    const ctl = new AbortController();
    controller = ctl;
    busy.value = true;
    try {
      const res = await garageRequest(api.garage.ownership(group, item, ctl.signal), ctl.signal);
      if (!res || group !== tenant.value || who !== session.value || item !== props.itemId || readOnly.value) return;
      if (res.error || res.data.groupId !== group || res.data.itemId !== item) {
        failed.value = true;
      } else {
        data.value = res.data;
        return await documentsPanel.value?.refresh();
      }
    } catch {
      if (!ctl.signal.aborted) failed.value = true;
    } finally {
      if (!ctl.signal.aborted) busy.value = false;
    }
  }

  const refreshAfterChange = useDebounceFn(() => load(), 350);
  onServerEvent(ServerEvent.EntityMutation, refreshAfterChange);
  onPageRefresh(async () => {
    const refreshed = await load();
    if (failed.value || refreshed === false) throw new Error("Could not refresh ownership records.");
  });
  watch([tenant, session, readOnly, () => props.itemId], () => load(true), { immediate: true });
  watch(
    () => route.hash,
    hash => {
      if (!files.value && hash === "#garage-ownership") section.value = "warranties";
    }
  );
  onBeforeUnmount(() => {
    current = false;
    controller?.abort();
  });
  const panelVisible = computed(() =>
    Boolean(visible.value || (props.showOffline && (readOnly.value || failed.value || busy.value)))
  );
  defineExpose({ load, panelVisible });
</script>

<template>
  <section
    v-if="panelVisible"
    :id="files ? 'garage-documents' : 'garage-ownership'"
    class="space-y-4 rounded-lg border bg-card p-4"
  >
    <h2 class="text-lg font-semibold">{{ $t(files ? "garage.ownership.documents" : "garage.ownership.title") }}</h2>
    <p v-if="readOnly" role="status">{{ $t("garage.offline") }}</p>
    <p v-else-if="failed" role="alert" class="text-sm text-destructive">
      {{ $t("garage.ownership.load_failed") }}
      <Button size="sm" variant="outline" @click="load()">{{ $t("components.overview.retry") }}</Button>
    </p>
    <p v-else-if="busy && !data" role="status">{{ $t("global.loading") }}</p>
    <div v-if="data && tenant && visible && !readOnly" :key="`${tenant}:${session}:${itemId}`" class="space-y-4">
      <nav v-if="!files" class="flex flex-wrap gap-2" :aria-label="$t('garage.ownership.title')">
        <Button
          v-for="option in sections"
          :key="option"
          type="button"
          size="sm"
          :variant="section === option ? 'default' : 'outline'"
          :aria-pressed="section === option"
          @click="section = option"
        >
          {{ $t(`garage.ownership.${option}`) }}
        </Button>
      </nav>
      <p v-if="!data.canWrite" class="text-sm text-muted-foreground">{{ $t("garage.ownership.read_only") }}</p>
      <OwnershipDocuments
        v-if="section === 'documents'"
        ref="documentsPanel"
        :show-uses="files"
        :item-id="itemId"
        :tenant="tenant"
        :ownership="data"
        @changed="refreshAfterChange"
      />
      <OwnershipWarranties
        v-else-if="section === 'warranties'"
        :item-id="itemId"
        :tenant="tenant"
        :ownership="data"
        @changed="refreshAfterChange"
      />
      <OwnershipRenewals
        v-else-if="section === 'renewals'"
        :item-id="itemId"
        :tenant="tenant"
        :ownership="data"
        @changed="refreshAfterChange"
      />
      <OwnershipProvenance v-else :item-id="itemId" :tenant="tenant" :ownership="data" @changed="refreshAfterChange" />
    </div>
  </section>
</template>
