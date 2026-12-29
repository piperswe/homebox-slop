<script setup lang="ts">
  import LegacyGarage from "~/components/Detail/LegacyGarage.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import { itemPath, resolveItemLink } from "~/lib/item-detail";

  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const router = useRouter();
  const api = useUserApi();
  const { tenant, session } = useGarageContext();
  const { mode, retry, attempt } = useDetailPresentation();
  const failed = ref(false);
  watch(
    [mode, tenant, session, () => route.fullPath, attempt],
    async ([state, group, user, path], _, onCleanup) => {
      failed.value = false;
      if (state !== "adaptive" || !group || !user) return;
      const id = String(route.params.id);
      const controller = new AbortController();
      onCleanup(() => controller.abort());
      const response = await api.items.detailContext(id, group, controller.signal).catch(() => null);
      if (controller.signal.aborted || router.currentRoute.value.fullPath !== path) return;
      if (!response || response.error || response.data.garage.groupId !== group || response.data.item.id !== id) {
        failed.value = true;
        return;
      }
      const detail = response.data;
      const target = resolveItemLink(path, {
        profile: detail.profile,
        issues: detail.canCreateIssue || detail.garage.hasIssueHistory,
        inventory: ["financial", "equipment", "ownership", "contents"],
      });
      await router.replace(itemPath(path, id, target, target.record));
    },
    { immediate: true, flush: "sync" }
  );
</script>

<template>
  <LegacyGarage v-if="mode === 'legacy'" />
  <DetailStatus v-else :failed="failed || mode === 'failed'" @retry="retry" />
</template>
