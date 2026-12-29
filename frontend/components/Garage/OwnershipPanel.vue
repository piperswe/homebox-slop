<script setup lang="ts">
  import { useDebounceFn } from "@vueuse/core";
  import { Button } from "@/components/ui/button";
  import OwnershipDocuments from "~/components/Garage/OwnershipDocuments.vue";
  import OwnershipRenewals from "~/components/Garage/OwnershipRenewals.vue";
  import OwnershipProvenance from "~/components/Garage/OwnershipProvenance.vue";
  import OwnershipWarranties from "~/components/Garage/OwnershipWarranties.vue";
  import { ServerEvent, onServerEvent } from "~/composables/use-server-events";
  import type { GarageOwnershipSnapshot } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{
    itemId: string;
    showOffline?: boolean;
    mode?: "documents" | "coverage";
    /** The section that the address asks for. */
    requested?: string;
  }>();
  /** A renewed or linked item warranty changes the item itself. */
  const emit = defineEmits<{ itemChanged: [] }>();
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
  const warrantiesRequested = () => route.hash === "#garage-ownership" || props.requested === "warranties";
  const section = ref<(typeof options)[number]>(
    props.mode === "coverage" || (!files.value && warrantiesRequested()) ? "warranties" : "documents"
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

  let latest: { scope: number; result: Promise<boolean> } | undefined;
  let scope = 0;

  function load(reset = false) {
    controller?.abort();
    if (reset) {
      scope++;
      data.value = undefined;
    }
    failed.value = false;
    busy.value = false;
    const group = tenant.value;
    const who = session.value;
    const item = props.itemId;
    if (!current || !group || !who || !item || readOnly.value) return;

    const ctl = new AbortController();
    controller = ctl;
    const isCurrent = () =>
      current &&
      controller === ctl &&
      !ctl.signal.aborted &&
      group === tenant.value &&
      who === session.value &&
      item === props.itemId &&
      !readOnly.value;
    busy.value = true;
    const result = (async () => {
      try {
        const res = await garageRequest(api.garage.ownership(group, item, ctl.signal), ctl.signal);
        if (!res || !isCurrent()) return false;
        if (res.error || res.data.groupId !== group || res.data.itemId !== item) {
          failed.value = true;
          return false;
        }
        data.value = res.data;
        await nextTick();
        if (!isCurrent()) return false;
        const documents = documentsPanel.value;
        if (!documents) return true;
        const refreshed = await documents.refresh();
        return isCurrent() && (documentsPanel.value !== documents || refreshed === true);
      } catch {
        if (isCurrent()) failed.value = true;
        return false;
      } finally {
        if (isCurrent()) busy.value = false;
      }
    })();
    latest = { scope, result };
    return latest;
  }

  const refreshAfterChange = useDebounceFn(() => load(), 350);
  onServerEvent(ServerEvent.EntityMutation, refreshAfterChange);
  onPageRefresh(async () => {
    let refresh = load();
    while (refresh) {
      const refreshed = await refresh.result;
      if (refresh.scope !== scope || !current) return;
      if (latest === refresh) {
        if (refreshed) return;
        break;
      }
      refresh = latest;
    }
    throw new Error("Could not refresh ownership records.");
  });
  watch([tenant, session, readOnly, () => props.itemId], () => load(true), { immediate: true, flush: "sync" });
  watch(warrantiesRequested, requested => {
    if (!files.value && requested) section.value = "warranties";
  });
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
    <p v-if="files" class="text-sm text-muted-foreground">{{ $t("garage.ownership.documents_hint") }}</p>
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
        @changed="
          refreshAfterChange();
          emit('itemChanged');
        "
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
