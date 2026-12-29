<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import ItemCard from "~/components/Item/Card.vue";
  import { isAssetId, isRecordId } from "~~/lib/record-state";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";

  definePageMeta({
    middleware: ["auth"],
  });

  const pageName = useRoute().name;
  const router = useRouter();
  const app = useNuxtApp();
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  // Until one is chosen it is the default one, so choosing that changes nothing.
  const collection = computed(() => preferences.value.collectionId ?? auth.user?.defaultGroupId ?? null);
  const items = shallowRef<EntitySummary[]>([]);
  const isResult = (data: unknown): data is { items: EntitySummary[] } => {
    const rows = (data as { items?: unknown } | null | undefined)?.items;
    return Array.isArray(rows) && rows.every(row => isRecordId(row?.id));
  };
  const unavailable = useUnavailableOffline(
    () => reload(),
    () => state.value === "loading"
  );
  const { state, loading, ask, checked, lost } = useRecordState({
    validId: isAssetId,
    isRecord: isResult,
    scope: () => JSON.stringify([auth.sessionVersion, collection.value]),
  });
  const { t } = useI18n();
  usePageTitle(() => (items.value.length ? t("items.associated_with_multiple") : null));
  let active: AbortController | undefined;

  const assetId = computed(() => {
    const route = router.currentRoute.value;
    return route.name === pageName && typeof route.params.id === "string" ? route.params.id : null;
  });

  function cancelLookup() {
    active?.abort();
    active = undefined;
  }

  async function load(id: string) {
    cancelLookup();
    const controller = new AbortController();
    active = controller;
    const { signal } = controller;
    const current = () => active === controller && !signal.aborted && assetId.value === id;
    items.value = [];
    loading();

    try {
      const api = await app.runWithContext(() => useUserApi(collection.value));
      if (!current()) return;
      const response = await ask(id, () => api.assets.get(id, -1, -1, { signal }));
      if (!current()) return;
      const result = checked(id, response);
      unavailable(result);
      if (result.error || !result.data) {
        lost(id, result);
        return;
      }
      if (!isResult(result.data)) throw new Error("Malformed asset response");
      const rows = result.data.items;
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
    if (assetId.value) void load(assetId.value);
  }

  watch(
    [assetId, collection, () => auth.sessionVersion],
    ([id]) => {
      // What the last lookup was waiting for no longer matters.
      unavailable({});
      if (id) void load(id);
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
