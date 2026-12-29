<script setup lang="ts">
  import ItemShell from "~/components/Detail/ItemShell.vue";
  import BaseContainer from "~/components/Base/Container.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  definePageMeta({ middleware: ["auth"] });
  const route = useRoute();
  const { tenant, session } = useGarageContext();
</script>

<template>
  <ItemShell v-if="tenant && session" :key="JSON.stringify([tenant, session, route.params.id])" />
  <BaseContainer v-else>
    <DetailStatus record="item" state="loading" />
  </BaseContainer>
</template>
