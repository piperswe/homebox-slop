<script setup lang="ts">
  import { useDebounceFn } from "@vueuse/core";
  import { Button } from "@/components/ui/button";
  import OwnershipDocuments from "~/components/Garage/OwnershipDocuments.vue";
  import OwnershipRenewals from "~/components/Garage/OwnershipRenewals.vue";
  import OwnershipProvenance from "~/components/Garage/OwnershipProvenance.vue";
  import OwnershipWarranties from "~/components/Garage/OwnershipWarranties.vue";
  import { ServerEvent, onServerEvent } from "~/composables/use-server-events";
  import type { GarageOwnershipSnapshot } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{ itemId: string; showOffline?: boolean }>();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const data = shallowRef<GarageOwnershipSnapshot>();
  const failed = ref(false);
  const busy = ref(false);
  const route = useRoute();
  const sections = ["documents", "warranties", "renewals", "provenance"] as const;
  const section = ref<(typeof sections)[number]>(route.hash === "#garage-ownership" ? "warranties" : "documents");
  let controller: AbortController | undefined;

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
      }
    } catch {
      if (!ctl.signal.aborted) failed.value = true;
    } finally {
      if (!ctl.signal.aborted) busy.value = false;
    }
  }

  watch([tenant, session, readOnly, () => props.itemId], () => load(true), { immediate: true });
  watch(
    () => route.hash,
    hash => {
      if (hash === "#garage-ownership") section.value = "warranties";
    }
  );
  onBeforeUnmount(() => controller?.abort());
  onServerEvent(
    ServerEvent.EntityMutation,
    useDebounceFn(() => load(), 350)
  );
  defineExpose({ load });
</script>

<template>
  <section
    v-if="visible || (showOffline && (readOnly || failed || busy))"
    id="garage-ownership"
    class="space-y-4 rounded-lg border bg-card p-4"
  >
    <h2 class="text-lg font-semibold">{{ $t("garage.ownership.title") }}</h2>
    <p v-if="readOnly" role="status">{{ $t("garage.offline") }}</p>
    <p v-else-if="failed" role="alert" class="text-sm text-destructive">
      {{ $t("garage.ownership.load_failed") }}
      <Button size="sm" variant="outline" @click="load()">{{ $t("components.overview.retry") }}</Button>
    </p>
    <p v-else-if="busy && !data" role="status">{{ $t("global.loading") }}</p>
    <div v-if="data && tenant && visible && !readOnly" :key="`${tenant}:${session}:${itemId}`" class="space-y-4">
      <nav class="flex flex-wrap gap-2" :aria-label="$t('garage.ownership.title')">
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
        :item-id="itemId"
        :tenant="tenant"
        :ownership="data"
        @changed="load()"
      />
      <OwnershipWarranties
        v-else-if="section === 'warranties'"
        :item-id="itemId"
        :tenant="tenant"
        :ownership="data"
        @changed="load()"
      />
      <OwnershipRenewals
        v-else-if="section === 'renewals'"
        :item-id="itemId"
        :tenant="tenant"
        :ownership="data"
        @changed="load()"
      />
      <OwnershipProvenance v-else :item-id="itemId" :tenant="tenant" :ownership="data" @changed="load()" />
    </div>
  </section>
</template>
