<script setup lang="ts">
  import ItemShell from "~/components/Detail/ItemShell.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const { tenant, session } = useGarageContext();
  const { mode, retry } = useDetailPresentation();
</script>

<template>
  <ItemShell
    v-if="mode === 'legacy' || mode === 'adaptive'"
    :key="[mode, tenant, session, route.params.id].join('/')"
    :adaptive="mode === 'adaptive'"
  />
  <DetailStatus v-else :failed="mode === 'failed'" @retry="retry" />
</template>
