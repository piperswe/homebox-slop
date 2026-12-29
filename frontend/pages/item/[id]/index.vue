<script setup lang="ts">
  import ItemShell from "~/components/Detail/ItemShell.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const { tenant, session } = useGarageContext();
</script>

<template>
  <ItemShell v-if="tenant && session" :key="JSON.stringify([tenant, session, route.params.id])" />
  <DetailStatus v-else :failed="false" />
</template>
