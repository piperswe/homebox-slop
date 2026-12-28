<script setup lang="ts">
  import ItemShell from "~/components/Detail/ItemShell.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const { tenant, session } = useGarageContext();
  const { mode: resolved, retry } = useDetailPresentation();
  // A connectivity transition can temporarily select the offline shell.
  // Keep the mounted editor until navigation or an actual scope change.
  const pinned = shallowRef<string>();
  const scope = computed(() => JSON.stringify([tenant.value, session.value, route.params.id]));
  watch(
    [scope, resolved, () => route.matched.some(record => record.path.endsWith("/edit"))],
    ([key, current, editing]) => {
      if (!editing || pinned.value !== key) pinned.value = undefined;
      if (editing && current === "adaptive") pinned.value = key;
    },
    { immediate: true, flush: "sync" }
  );
  const mode = computed(() => (pinned.value === scope.value ? "adaptive" : resolved.value));
</script>

<template>
  <ItemShell
    v-if="mode === 'legacy' || mode === 'adaptive'"
    :key="[mode, tenant, session, route.params.id].join('/')"
    :adaptive="mode === 'adaptive'"
  />
  <DetailStatus v-else :failed="mode === 'failed'" @retry="retry" />
</template>
