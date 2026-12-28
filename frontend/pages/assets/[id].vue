<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import ItemCard from "~/components/Item/Card.vue";
  import { onVerifiedReachability } from "~/composables/use-connectivity";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });

  const pageName = useRoute().name;
  const router = useRouter();
  const app = useNuxtApp();
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  const items = shallowRef<EntitySummary[]>([]);
  const pending = ref(true);
  const offline = ref(false);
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
    pending.value = true;
    offline.value = false;

    try {
      const api = await app.runWithContext(() => useUserApi(collection));
      if (!current()) return;
      const result = await api.assets.get(id, -1, -1, { signal });
      if (!current()) return;
      if (result.networkError) {
        offline.value = true;
        toast.error(t("offline.not_cached"), { id: "offline-not-cached" });
        stopRecovery = onVerifiedReachability(() => {
          if (current()) void load(id, collection);
        });
        return;
      }
      if (result.error || !result.data) {
        toast.error(t("items.toast.failed_to_load_asset"));
        await router.replace("/home");
        return;
      }
      const rows = result.data.items;
      if (rows.length === 0) {
        toast.error(t("items.toast.asset_not_found"));
        await router.replace("/home");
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
      toast.error(t("items.toast.failed_to_load_asset"));
    } finally {
      if (current()) pending.value = false;
    }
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
    <p v-if="offline" role="status">{{ $t("offline.not_cached") }}</p>
    <section v-else-if="!pending && items.length > 1">
      <BaseSectionHeader class="mb-5"> {{ $t("items.associated_with_multiple") }} </BaseSectionHeader>
      <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <ItemCard v-for="item in items" :key="item.id" :item="item" />
      </div>
    </section>
  </BaseContainer>
</template>
