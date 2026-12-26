<script setup lang="ts">
  import type { EntityOut } from "~~/lib/api/types/data-contracts";
  import BaseContainer from "@/components/Base/Container.vue";
  import MaintenanceListView from "~/components/Maintenance/ListView.vue";
  import SchedulePanel from "~/components/Garage/SchedulePanel.vue";

  const props = defineProps<{
    item: EntityOut;
  }>();
  const schedulePanel = ref<InstanceType<typeof SchedulePanel>>();
</script>

<template>
  <BaseContainer class="flex flex-col gap-8">
    <SchedulePanel ref="schedulePanel" :item-id="props.item.id" />
    <MaintenanceListView :current-item-id="props.item.id" @service-changed="schedulePanel?.refresh()" />
  </BaseContainer>
</template>
