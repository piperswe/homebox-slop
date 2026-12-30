<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MaintenanceEntry, MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
  import { MaintenanceFilterStatus } from "~~/lib/api/types/data-contracts";
  import type { StatsFormat } from "~~/components/global/StatCard/types";
  import MdiPlus from "~icons/mdi/plus";
  import MdiWrenchClock from "~icons/mdi/wrench-clock";
  import EntryCard from "./EntryCard.vue";
  import Filters from "./Filters.vue";
  import ServicePanel from "~/components/Garage/ServicePanel.vue";
  import type { MaintenanceFilters } from "~/lib/api/classes/maintenance";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import StatCard from "~/components/global/StatCard/StatCard.vue";
  import { dateOrEmpty } from "~~/lib/overview/dates";
  import { maintenanceUrgency, oldCost, urgencyCounts } from "~~/lib/overview/maintenance";

  const nuxt = useNuxtApp();
  const { t } = useI18n();

  const props = defineProps({
    acceptRecordLink: { type: Boolean, default: true },
    currentItemId: {
      type: String,
      default: undefined,
    },
  });

  const maintenanceFilterStatus = ref(MaintenanceFilterStatus.MaintenanceFilterStatusScheduled);
  const { tenant, session, readOnly } = useGarageContext();
  const emit = defineEmits<{ serviceChanged: []; recordLinkHandled: [kind: "appointment" | "visit", id: string] }>();
  const garageNavigation = useGarageNavigation();
  const servicePanel = ref<InstanceType<typeof ServicePanel>>();
  const applied = ref<MaintenanceFilters>({});
  const maintenanceDataList = ref<MaintenanceEntryWithDetails[]>([]);
  const allEntries = shallowRef<MaintenanceEntryWithDetails[] | null>(null);
  /** The filter that the listed entries belong to. After a failed load that is an earlier one. */
  const listedFor = shallowRef<{ status: string; filters: MaintenanceFilters }>();
  const outdated = computed(
    () =>
      !!listedFor.value &&
      (listedFor.value.status !== maintenanceFilterStatus.value || listedFor.value.filters !== applied.value)
  );
  const loadError = ref(false);
  const loading = ref(false);
  const { today, refresh: refreshToday } = useToday();
  let pending: AbortController | undefined;
  let requestedDay: string | undefined;

  async function load(): Promise<boolean> {
    refreshToday();
    pending?.abort();
    const groupId = tenant.value;
    const user = session.value;
    const item = props.currentItemId;
    const day = today.value;
    const asked = { status: maintenanceFilterStatus.value, filters: applied.value };
    requestedDay = day;
    if (!groupId || !user || readOnly.value) {
      loading.value = false;
      return false;
    }
    const controller = new AbortController();
    pending = controller;
    const { signal } = controller;
    const current = () =>
      !signal.aborted &&
      groupId === tenant.value &&
      user === session.value &&
      item === props.currentItemId &&
      day === today.value &&
      !readOnly.value;
    const api = await nuxt.runWithContext(() => useUserApi(groupId));
    if (!current()) return false;
    const get = (filters: MaintenanceFilters) => {
      const query = { ...filters, localDate: day };
      return item
        ? api.items.maintenance.getLog(item, query, groupId, signal)
        : api.maintenance.getAll(query, groupId, signal);
    };

    loading.value = true;
    allEntries.value = null;
    try {
      const entries = get({ ...asked.filters, status: asked.status });
      const unfiltered =
        maintenanceFilterStatus.value === MaintenanceFilterStatus.MaintenanceFilterStatusBoth &&
        !Object.values(applied.value).some(value => value != null && value !== "");
      const [list, summary] = await Promise.all([
        entries,
        unfiltered ? entries : get({ status: MaintenanceFilterStatus.MaintenanceFilterStatusBoth }),
      ]);
      if (!current()) return false;
      const listFresh = !list.error && !list.fromCache;
      const summaryFresh = !summary.error && !summary.fromCache;
      if (listFresh && summaryFresh) {
        maintenanceDataList.value = list.data;
        listedFor.value = asked;
        allEntries.value = summary.data;
      }
      loadError.value = !listFresh || !summaryFresh;
      return !loadError.value;
    } catch {
      if (current()) loadError.value = true;
      return false;
    } finally {
      if (current()) loading.value = false;
    }
  }

  function refresh() {
    void load();
  }

  function serviceChanged() {
    emit("serviceChanged");
    refresh();
  }
  defineExpose({ serviceChanged });

  watch(
    [tenant, session, () => props.currentItemId],
    () => {
      maintenanceDataList.value = [];
      listedFor.value = undefined;
      allEntries.value = null;
      applied.value = {};
      loadError.value = false;
      refresh();
    },
    { immediate: true, flush: "sync" }
  );
  // The form goes with Garage, and nothing else could clear what it applied.
  watch(garageNavigation.enabled, enabled => {
    if (!enabled) applied.value = {};
  });
  watch([maintenanceFilterStatus, applied, readOnly], refresh);
  watch(today, day => {
    if (day !== requestedDay) refresh();
  });
  onBeforeUnmount(() => pending?.abort());
  onPageVisible(refresh);
  onPageRefresh(async () => {
    if (!(await load())) throw new Error("failed to reload maintenance");
  });

  const urgencyCards = computed(() => {
    if (!allEntries.value || loading.value || loadError.value || readOnly.value) return [];
    const counts = urgencyCounts(allEntries.value, today.value);
    return (["overdue", "upcoming", "completed", "unscheduled"] as const)
      .filter(id => id !== "unscheduled" || counts[id])
      .map(id => ({ id, count: counts[id] }));
  });

  const isCompleted = (entry: MaintenanceEntryWithDetails) => maintenanceUrgency(entry, today.value) === "completed";
  const isOverdue = (entry: MaintenanceEntry) => maintenanceUrgency(entry, today.value) === "overdue";

  /** Entries whose old amount counts only after someone enters it as the actual cost. */
  const uncounted = computed(() => maintenanceDataList.value.filter(row => oldCost(row) === "unsure").length);
  const allLabelId = useId();
  const listLabelId = useId();

  const stats = computed(() => {
    const count = maintenanceDataList.value.length;
    const included = maintenanceDataList.value.filter(row => row.countsAsSpend);
    // Finished work without any recorded cost has a total that nobody knows. Without finished work it is 0.
    const nothing = maintenanceDataList.value.some(isCompleted) ? null : 0;
    const spend = (rows: MaintenanceEntryWithDetails[]) =>
      rows.length ? rows.reduce((sum, row) => sum + (row.spendAmount ?? parseFloat(row.cost)), 0) : nothing;
    const total = spend(included);
    const completed = included.filter(row => isCompleted(row) && dateOrEmpty(row.completedDate));
    const months = new Set(completed.map(row => dateOrEmpty(row.completedDate).slice(0, 7)));
    const completedSpend = spend(completed);
    const average = completedSpend && completedSpend / months.size;

    // What is listed is not what was asked for, or nothing was loaded yet.
    const known = (value: number | null) => (outdated.value || !listedFor.value ? null : value);

    return [
      {
        id: "count",
        title: t("maintenance.entries"),
        value: known(count),
        type: "number" as StatsFormat,
      },
      {
        id: "total",
        title: t("maintenance.total_cost"),
        value: known(total),
        type: "currency" as StatsFormat,
      },
      {
        id: "average",
        title: t("maintenance.monthly_average"),
        value: known(average),
        type: "currency" as StatsFormat,
      },
    ];
  });

  const showsAverage = computed(() => !!stats.value.find(stat => stat.id === "average")?.value);

  const { createEntry, editEntry, duplicateEntry, completeEntry, deleteEntry } = useMaintenanceWrites({
    itemId: () => props.currentItemId,
    isListed: id => maintenanceDataList.value.some(row => row.id === id),
    openAppointment: id => servicePanel.value?.openAppointment(id),
    changed: serviceChanged,
  });
</script>

<template>
  <section class="space-y-6">
    <div v-if="urgencyCards.length" role="group" :aria-labelledby="allLabelId" class="space-y-2">
      <p :id="allLabelId" class="text-sm font-medium text-muted-foreground">{{ $t("maintenance.all_entries") }}</p>
      <div class="grid gap-2 md:gap-4" :class="urgencyCards.length > 3 ? 'grid-cols-2 md:grid-cols-4' : 'grid-cols-3'">
        <StatCard
          v-for="card in urgencyCards"
          :key="card.id"
          :data-testid="`maintenance-urgency-${card.id}`"
          :title="$t(`maintenance.urgency.${card.id}`)"
        >
          <span :class="{ 'text-destructive': card.id === 'overdue' && card.count > 0 }">{{ card.count }}</span>
        </StatCard>
      </div>
    </div>
    <div class="flex">
      <ButtonGroup>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusScheduled ? 'default' : 'outline'
          "
          :aria-pressed="maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusScheduled"
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusScheduled"
        >
          {{ $t("maintenance.filter.scheduled") }}
        </Button>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusCompleted ? 'default' : 'outline'
          "
          :aria-pressed="maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusCompleted"
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusCompleted"
        >
          {{ $t("maintenance.filter.completed") }}
        </Button>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusBoth ? 'default' : 'outline'
          "
          :aria-pressed="maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusBoth"
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusBoth"
        >
          {{ $t("maintenance.filter.both") }}
        </Button>
      </ButtonGroup>
      <Button v-if="props.currentItemId" v-write-guard variant="outline" class="ml-auto" size="sm" @click="createEntry">
        <MdiPlus />
        {{ $t("global.add") }}
      </Button>
    </div>
  </section>
  <ServicePanel
    v-if="garageNavigation.enabled.value || maintenanceDataList.some(row => row.serviceVisitId || row.appointmentId)"
    ref="servicePanel"
    :accept-record-link="acceptRecordLink"
    maintenance
    :item-id="props.currentItemId"
    :show-history="maintenanceFilterStatus !== MaintenanceFilterStatus.MaintenanceFilterStatusScheduled"
    @record-link-handled="(kind, id) => emit('recordLinkHandled', kind, id)"
    @changed="serviceChanged"
  />
  <section>
    <p v-if="readOnly" class="text-sm text-muted-foreground">{{ t("service_log.offline") }}</p>
    <p v-else-if="loadError" role="alert" class="text-sm text-destructive">
      {{ t("service_log.load_error") }}
      <template v-if="outdated && maintenanceDataList.length">{{ t("maintenance.previous_filter") }}</template>
    </p>
    <Filters
      v-if="garageNavigation.enabled.value"
      v-show="!readOnly"
      :key="`${tenant}|${session}|${props.currentItemId}`"
      class="mb-4"
      @apply="applied = $event"
    />
    <div role="group" :aria-labelledby="listLabelId" class="mb-6 space-y-2" data-testid="maintenance-list-stats">
      <p :id="listLabelId" class="text-sm font-medium text-muted-foreground">{{ $t("maintenance.in_this_list") }}</p>
      <div class="grid grid-cols-3 gap-2 md:gap-4">
        <StatCard v-for="stat in stats" :key="stat.id" :title="stat.title" :value="stat.value" :type="stat.type" />
      </div>
      <template v-if="!outdated">
        <p v-if="showsAverage" class="text-sm text-muted-foreground">{{ $t("maintenance.average_hint") }}</p>
        <p v-if="uncounted" class="text-sm text-muted-foreground">
          {{ $t("maintenance.uncounted_costs", { count: uncounted }) }}
        </p>
      </template>
    </div>
    <div class="space-y-6" :class="{ 'opacity-60': outdated }" :aria-busy="outdated && loading">
      <EntryCard
        v-for="e in maintenanceDataList"
        :key="e.id"
        :entry="e"
        :on-item="!!props.currentItemId"
        :overdue="isOverdue(e)"
        :completed="isCompleted(e)"
        :can-enrich="garageNavigation.enabled.value && !!props.currentItemId"
        :service-ready="servicePanel?.ready"
        @complete="completeEntry(e)"
        @details="servicePanel?.openVisit(e.serviceVisitId!, $event)"
        @enrich="servicePanel?.enrich(e)"
        @edit="editEntry(e)"
        @duplicate="duplicateEntry(e)"
        @delete="deleteEntry(e)"
      />
      <div v-if="props.currentItemId && !readOnly && !loading && !loadError && allEntries?.length === 0">
        <button
          v-write-guard
          type="button"
          class="relative block w-full rounded-lg border-2 border-dashed p-12 text-center"
          @click="createEntry"
        >
          <MdiWrenchClock class="inline size-16" />
          <span class="mt-2 block text-sm font-medium text-foreground">
            {{ $t("maintenance.list.create_first") }}
          </span>
        </button>
      </div>
    </div>
  </section>
</template>
