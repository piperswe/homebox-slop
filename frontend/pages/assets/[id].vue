<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import BaseContainer from "@/components/Base/Container.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import ItemCard from "~/components/Item/Card.vue";
  import { onVerifiedReachability } from "~/composables/use-connectivity";
  import { isAssetId, isRecordId } from "~~/lib/record-state";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();
  const pageName = useRoute().name;
  const router = useRouter();
  const app = useNuxtApp();
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  const items = shallowRef<EntitySummary[]>([]);
  const { state, loading, checked, lost } = useRecordState({
    validId: isAssetId,
    scope: () => JSON.stringify([auth.sessionVersion, preferences.value.collectionId]),
  });
  let active: AbortController | undefined;
  let stopRecovery: (() => void) | undefined;

  const assetId = computed(() => {
    const route = router.currentRoute.value;
    return route.name === pageName && typeof route.params.id === "string" ? route.params.id : null;
  });

  function cancelLookup() {
    active?.abort();
    active = undefined;
    stopRecovery?.();
    stopRecovery = undefined;
  }

  async function load(id: string, collection: string | null) {
    cancelLookup();
    const controller = new AbortController();
    active = controller;
    const { signal } = controller;
    const current = () => active === controller && !signal.aborted && assetId.value === id;
    items.value = [];
    loading();

    try {
      const api = await app.runWithContext(() => useUserApi(collection));
      if (!current()) return;
      const response = await api.assets.get(id, -1, -1, { signal });
      if (!current()) return;
      const result = checked(id, response);
      if (result.error || !result.data) {
        lost(id, result);
        if (result.networkError) {
          toast.error(t("offline.not_cached"), { id: "offline-not-cached" });
          stopRecovery = onVerifiedReachability(() => {
            if (current()) void load(id, collection);
          });
        }
        return;
      }
      const rows = result.data.items;
      if (!Array.isArray(rows) || !rows.every(row => isRecordId(row?.id))) throw new Error("Malformed asset response");
      if (rows.length === 0) {
        // An unknown asset ID is answered with an empty list, not a 404.
        lost(id, { status: 404 });
      } else if (rows.length === 1) {
        const entity = rows[0]!;
        const page = entity.entityType?.isLocation ? "location" : "item";
        await router.replace(`/${page}/${entity.id}`);
      } else {
        items.value = rows;
      }
    } catch (error) {
      if (!current()) return;
      console.error("[asset-lookup] lookup failed", error);
      lost(id, null);
    }
  }

  function reload() {
    if (assetId.value) void load(assetId.value, preferences.value.collectionId ?? null);
  }

  watch(
    [assetId, () => preferences.value.collectionId, () => auth.sessionVersion],
    ([id, collection]) => {
      if (id) void load(id, collection ?? null);
      else cancelLookup();
    },
    { immediate: true, flush: "sync" }
  );
  onScopeDispose(cancelLookup);
</script>

<template>
  <BaseContainer>
    <section v-if="items.length > 1">
      <AppPageHeader
        :title="$t('items.associated_with_multiple')"
        :back="{ to: '/search', label: $t('menu.search') }"
      />
      <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <ItemCard v-for="item in items" :key="item.id" :item="item" />
      </div>
    </section>
    <DetailStatus v-else-if="assetId" record="asset" :state="state" @retry="reload" />
  </BaseContainer>
</template>
