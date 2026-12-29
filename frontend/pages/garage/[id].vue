<script setup lang="ts">
  import BaseContainer from "~/components/Base/Container.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import { itemPath, resolveItemLink } from "~/lib/item-detail";

  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const router = useRouter();
  const api = useUserApi();
  const { tenant, session } = useGarageContext();
  const attempt = ref(0);
  const { state, loading, read, lost } = useRecordState();
  watch(
    [tenant, session, () => route.fullPath, attempt],
    async ([group, user, path], _, onCleanup) => {
      loading();
      if (!group || !user) return;
      const id = String(route.params.id);
      const controller = new AbortController();
      onCleanup(() => controller.abort());
      const response = await read(id, () => api.items.detailContext(id, group, controller.signal));
      if (controller.signal.aborted || router.currentRoute.value.fullPath !== path) return;
      if (!response || response.error || response.data.garage.groupId !== group || response.data.item.id !== id) {
        lost(id, response);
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
  <BaseContainer>
    <DetailStatus record="item" :state="state" @retry="attempt++" />
  </BaseContainer>
</template>
