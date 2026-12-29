<script setup lang="ts">
  import { itemPath } from "~/lib/item-detail";
  import { Button } from "~/components/ui/button";
  import { TabsContent } from "reka-ui";
  import CablePanel from "~/components/Item/CablePanel.vue";
  import Activity from "./Activity.vue";
  import { GarageLifecycle, type EntityOut, type ItemDetailContext } from "~/lib/api/types/data-contracts";

  import MaintenanceListView from "~/components/Maintenance/ListView.vue";
  import OwnershipCostPanel from "~/components/Garage/OwnershipCostPanel.vue";
  import IssueWorkspace from "~/components/Garage/IssueWorkspace.vue";
  import VehicleUsage from "./VehicleUsage.vue";
  import ConnectorPanel from "~/components/Garage/ConnectorPanel.vue";
  import OwnershipPanel from "~/components/Garage/OwnershipPanel.vue";
  import SchedulePanel from "~/components/Garage/SchedulePanel.vue";
  import VehicleService from "~/components/Garage/VehicleService.vue";
  import CapturePanel from "~/components/Garage/CapturePanel.vue";
  import PartsPanel from "~/components/Garage/PartsPanel.vue";
  import WheelsPanel from "~/components/Garage/WheelsPanel.vue";

  const props = defineProps<{
    context: ItemDetailContext;
    opened: Set<string>;
    acceptRecordLink: boolean;
    section?: string;
    activeTab: string;
    meterRevision: number;
    showPlans: boolean;
    /** The item has not been read again since the edit form closed. */
    itemPending?: boolean;
  }>();
  const emit = defineEmits<{
    refresh: [];
    meterChanged: [id: string];
    recordLinkHandled: [kind: "appointment" | "visit", id: string];
  }>();
  const detail = computed(() => props.context.garage);
  const id = computed(() => props.context.item.id);
  const route = useRoute();
  const router = useRouter();
  const destinations = {
    activity: "garage.activity",
    contents: "detail_tabs.contents",
    imports: "garage.tabs.imports",
    connections: "garage.connectors.title",
  };
  const more = ref("activity");
  const visited = ref(new Set<string>());
  watch(
    () => [props.activeTab, props.section],
    () => {
      if (props.activeTab !== "more") return;
      more.value = props.section || "activity";
      visited.value.add(more.value);
      if (more.value === "imports") visited.value.add("connections");
    },
    { immediate: true }
  );
  function selectMore(section: string) {
    if (section !== more.value) void router.push(itemPath(route.fullPath, id.value, { tab: "more", section }));
  }
  const invalidateMeters = provideDetailMeters(id);
  const wheels = ref<InstanceType<typeof WheelsPanel>>();
  const parts = ref<InstanceType<typeof PartsPanel>>();
  const coverage = ref<InstanceType<typeof OwnershipPanel>>();

  const issueWorkspace = ref<InstanceType<typeof IssueWorkspace>>();
  const schedulePanel = ref<{ refresh: () => Promise<unknown> | undefined }>();
  const energyPanel = ref<InstanceType<typeof VehicleUsage>>();
  const ownershipPanel = ref<InstanceType<typeof OwnershipCostPanel>>();

  watch(
    () => props.meterRevision,
    () => {
      if (detail.value.profile) return;
      invalidateMeters();
      void schedulePanel.value?.refresh();
    }
  );
  function refreshVehicleService(origin: "service" | "meter" | "parts" | "wheels" = "service") {
    invalidateMeters();
    if (origin !== "wheels") void wheels.value?.refreshSnapshots();
    if (origin !== "parts") void parts.value?.refreshSnapshots();
    if (origin === "service") void issueWorkspace.value?.refreshSnapshots();
    void coverage.value?.load();
    emit("refresh");
    void schedulePanel.value?.refresh();
    void ownershipPanel.value?.refresh();
    void energyPanel.value?.refresh(origin !== "meter");
  }

  function readingChanged(item: string) {
    emit("meterChanged", item);
    refreshVehicleService("meter");
  }
</script>
<template>
  <TabsContent
    v-if="opened.has(detail.profile ? 'service' : 'maintenance')"
    :value="detail.profile ? 'service' : 'maintenance'"
    class="space-y-4"
  >
    <VehicleService
      v-if="detail.profile"
      ref="schedulePanel"
      :item-id="id"
      :accept-record-link="acceptRecordLink"
      @record-link-handled="(kind, recordId) => emit('recordLinkHandled', kind, recordId)"
      @schedule-changed="emit('refresh')"
      @service-changed="refreshVehicleService()"
    />
    <template v-else>
      <SchedulePanel v-if="showPlans" ref="schedulePanel" :item-id="id" @changed="emit('refresh')" />
      <MaintenanceListView
        :current-item-id="id"
        :accept-record-link="acceptRecordLink"
        @record-link-handled="(kind, recordId) => emit('recordLinkHandled', kind, recordId)"
        @service-changed="refreshVehicleService()"
      />
    </template>
  </TabsContent>
  <TabsContent v-if="opened.has('issues')" value="issues">
    <IssueWorkspace
      ref="issueWorkspace"
      :group-id="detail.groupId"
      :item-id="id"
      :currency="detail.currency"
      :can-write="context.canCreateIssue"
      @count="
        count => {
          if (count !== detail.openIssues) emit('refresh');
        }
      "
    />
  </TabsContent>
  <TabsContent v-if="detail.profile && opened.has('equipment')" value="equipment" class="space-y-4">
    <NuxtLink
      :to="{ path: '/item/' + id, query: { ...$route.query, tab: 'usage', section: undefined } }"
      class="inline-flex min-h-10 items-center font-medium underline underline-offset-4"
      >{{ $t("detail_tabs.open_meters") }}</NuxtLink
    >
    <CablePanel
      v-if="context.cableAccess === 'write' || context.cableAccess === 'read'"
      :item="context.item as EntityOut"
      :readonly="context.cableAccess !== 'write'"
      ports-only
    />
    <WheelsPanel
      v-if="detail.profile.capabilities.wheelLayout !== 'none'"
      ref="wheels"
      :key="`wheels-${id}-${detail.profile.capabilities.wheelLayout}-${detail.lifecycle}`"
      :item-id="id"
      :vehicle-kind="detail.profile.kind"
      :distance-unit="detail.profile.capabilities.distanceUnit"
      @changed="refreshVehicleService('wheels')"
    />
    <PartsPanel
      ref="parts"
      :key="`parts-${id}`"
      :item-id="id"
      :show-empty="detail.enabled || detail.profile.capabilities.wheelLayout === 'none'"
      @changed="item => item === id && refreshVehicleService('parts')"
    />
  </TabsContent>
  <TabsContent v-if="detail.profile && opened.has('usage')" value="usage" class="space-y-4">
    <VehicleUsage
      ref="energyPanel"
      :key="`${id}:${detail.lifecycle}`"
      :item-id="id"
      :vehicle-unit="detail.profile.capabilities.distanceUnit"
      :propulsion="detail.profile.capabilities.propulsion"
      @reading="readingChanged"
      @energy="
        ownershipPanel?.refresh();
        emit('refresh');
      "
    />
  </TabsContent>
  <TabsContent v-if="detail.profile && opened.has('ownership')" value="ownership" class="space-y-4">
    <slot name="financial" />
    <OwnershipPanel
      ref="coverage"
      mode="coverage"
      :item-id="id"
      :requested="activeTab === 'ownership' ? section : undefined"
      show-offline
      @item-changed="emit('refresh')"
    />
    <OwnershipCostPanel
      ref="ownershipPanel"
      :item-id="id"
      :item-revision="String(context.item.updatedAt)"
      :item-pending="itemPending"
      :requested="activeTab === 'ownership' && section === 'costs'"
      @closed="router.replace(itemPath(route.fullPath, id, { tab: 'ownership' }))"
      @item-changed="runPageRefresh"
      @expense-changed="energyPanel?.refresh()"
    />
  </TabsContent>

  <TabsContent v-if="detail.profile && opened.has('more')" value="more" class="space-y-4">
    <nav class="flex flex-wrap gap-2" :aria-label="$t('detail_tabs.more')">
      <Button
        v-for="(label, key) in destinations"
        :key="key"
        :variant="more === key ? 'default' : 'outline'"
        :aria-pressed="more === key"
        @click="selectMore(key)"
        >{{ $t(label) }}</Button
      >
    </nav>
    <Activity
      v-if="visited.has('activity')"
      v-show="more === 'activity'"
      :revision="context"
      :disposition-kind="detail.disposition?.kind"
      :active="activeTab === 'more' && more === 'activity'"
      :item-id="id"
      :time-zone="detail.timeZone"
    />

    <section v-if="visited.has('contents')" v-show="more === 'contents'" class="space-y-3">
      <h2 class="text-lg font-semibold">{{ $t("detail_tabs.contents") }}</h2>
      <slot name="contents" />
    </section>
    <div v-if="visited.has('imports')" v-show="more === 'imports'">
      <CapturePanel v-if="detail.canWrite" :item-id="id" :currency="detail.currency" @changed="runPageRefresh" />
      <p v-else class="rounded-lg border bg-card p-4">{{ $t("garage.tabs.imports_unavailable") }}</p>
    </div>
    <div v-if="visited.has('connections')" v-show="more === 'connections' || more === 'imports'">
      <ConnectorPanel
        :item-id="id"
        :time-zone="detail.timeZone"
        :can-connect="detail.canWrite && detail.lifecycle === GarageLifecycle.Active"
        @observation-confirmed="issueWorkspace?.refreshObservation($event)"
      />
    </div>
  </TabsContent>
</template>
