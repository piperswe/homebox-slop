<script setup lang="ts">
  import { legacyItemPath } from "~/lib/item-detail";
  import ItemShell from "~/components/Detail/ItemShell.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const { tenant, session, readOnly } = useGarageContext();
  const { mode: resolved, result, retry } = useDetailPresentation();
  // A mounted editor owns its presentation, even if settings change on
  // reconnect. Fresh offline routes only have a cached inventory snapshot.
  const scope = computed(() => JSON.stringify([tenant.value, session.value, route.params.id]));
  const mode = shallowRef<typeof resolved.value>("loading");
  watch(
    [
      scope,
      resolved,
      readOnly,
      () => route.matched.some(record => record.path.endsWith("/edit")),
      () => result.value?.cached,
    ],
    ([key, current, offline, editing, cached], previous) => {
      const mounted = previous?.[0] === key && (mode.value === "legacy" || mode.value === "adaptive");
      if (mounted && (editing || offline || (cached && mode.value === "adaptive"))) return;
      mode.value = offline ? "legacy" : current;
    },
    { immediate: true, flush: "sync" }
  );
  const router = useRouter();
  const api = useUserApi();
  watch(
    [mode, scope, readOnly, () => route.fullPath],
    async ([presentation, , offline, path], _, cleanup) => {
      if (presentation !== "legacy" || offline || !tenant.value) return;
      const id = String(route.params.id);
      let dest = legacyItemPath(path, id, false);
      if (dest !== legacyItemPath(path, id, true)) {
        const abort = new AbortController();
        cleanup(() => abort.abort());
        const result = await api.items.detailContext(id, tenant.value, abort.signal).catch(() => null);
        if (
          abort.signal.aborted ||
          !result ||
          result.error ||
          result.data.garage.groupId !== tenant.value ||
          result.data.item.id !== id
        )
          return;
        dest = legacyItemPath(path, id, result.data.profile === "vehicle");
      }
      if (dest && router.currentRoute.value.fullPath === path) await router.replace(dest);
    },
    { immediate: true }
  );
</script>

<template>
  <ItemShell
    v-if="mode === 'legacy' || mode === 'adaptive'"
    :key="[mode, tenant, session, route.params.id].join('/')"
    :adaptive="mode === 'adaptive'"
    @offline-inventory="mode = 'legacy'"
  />
  <DetailStatus v-else :failed="mode === 'failed'" @retry="retry" />
</template>
