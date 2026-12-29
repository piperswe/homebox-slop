<script setup lang="ts">
  import type { EntityOut } from "~~/lib/api/types/data-contracts";
  import BaseContainer from "@/components/Base/Container.vue";
  import MaintenanceListView from "~/components/Maintenance/ListView.vue";
  import SchedulePanel from "~/components/Garage/SchedulePanel.vue";
  import { itemMeterRevision } from "~/lib/garage-usage";

  const props = defineProps<{
    item: EntityOut;
    showPlans?: boolean;
  }>();
  const schedulePanel = ref<InstanceType<typeof SchedulePanel>>();
  const meterRevision = inject(itemMeterRevision, ref(0));
  watch(meterRevision, () => void schedulePanel.value?.refresh());
</script>

<template>
  <BaseContainer class="flex flex-col gap-8">
    <SchedulePanel v-if="showPlans" ref="schedulePanel" :item-id="props.item.id" />
    <MaintenanceListView :current-item-id="props.item.id" @service-changed="schedulePanel?.refresh()" />
  </BaseContainer>
</template>
