<script setup lang="ts">
  import ItemShell from "~/components/Detail/ItemShell.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const { tenant, session, readOnly } = useGarageContext();
  const { mode: resolved, retry } = useDetailPresentation();
  // A mounted editor owns its presentation, even if settings change on
  // reconnect. Fresh offline routes only have a cached inventory snapshot.
  const scope = computed(() => JSON.stringify([tenant.value, session.value, route.params.id]));
  const mode = shallowRef<typeof resolved.value>("loading");
  watch(
    [scope, resolved, readOnly, () => route.matched.some(record => record.path.endsWith("/edit"))],
    ([key, current, offline, editing], previous) => {
      const mounted = previous?.[0] === key && (mode.value === "legacy" || mode.value === "adaptive");
      if (mounted && (editing || offline)) return;
      mode.value = offline ? "legacy" : current;
    },
    { immediate: true, flush: "sync" }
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
