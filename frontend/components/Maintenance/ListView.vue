<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MaintenanceEntry, MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
  import { MaintenanceFilterStatus } from "~~/lib/api/types/data-contracts";
  import type { StatsFormat } from "~~/components/global/StatCard/types";
  import MdiCheck from "~icons/mdi/check";
  import MdiDelete from "~icons/mdi/delete";
  import MdiEdit from "~icons/mdi/edit";
  import MdiCalendar from "~icons/mdi/calendar";
  import MdiPlus from "~icons/mdi/plus";
  import MdiWrenchClock from "~icons/mdi/wrench-clock";
  import MdiContentDuplicate from "~icons/mdi/content-duplicate";
  import ServicePanel from "~/components/Garage/ServicePanel.vue";
  import type { MaintenanceFilters } from "~/lib/api/classes/maintenance";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Badge } from "@/components/ui/badge";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import StatCard from "~/components/global/StatCard/StatCard.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import Currency from "~/components/global/Currency.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import { toast } from "@/components/ui/sonner";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { toDateOnlyString } from "~/lib/datelib/dateOnly";
  import { formattedServiceAmount } from "~/lib/garage-service";
  import { maintenanceUrgency, urgencyCounts } from "~~/lib/overview/maintenance";
  import { DialogID } from "../ui/dialog-provider/utils";

  const api = useUserApi();
  const { t } = useI18n();
  const confirm = useConfirm();
  const { openDialog } = useDialog();

  const props = defineProps({
    acceptRecordLink: { type: Boolean, default: true },
    vehicle: { type: Boolean, default: false },
    currentItemId: {
      type: String,
      default: undefined,
    },
  });

  const maintenanceFilterStatus = ref(
    props.vehicle
      ? MaintenanceFilterStatus.MaintenanceFilterStatusBoth
      : MaintenanceFilterStatus.MaintenanceFilterStatusScheduled
  );
  const { tenant, session, readOnly } = useGarageContext();
  const emit = defineEmits<{ serviceChanged: []; recordLinkHandled: [kind: "appointment" | "visit", id: string] }>();
  const garageNavigation = useGarageNavigation();
  const servicePanel = ref<InstanceType<typeof ServicePanel>>();
  const draftFilters = reactive({
    operation: "",
    providerId: "",
    dateFrom: "",
    dateTo: "",
    mileageMin: "",
    mileageMax: "",
  });
  const applied = ref<MaintenanceFilters>({});
  const maintenanceDataList = ref<MaintenanceEntryWithDetails[]>([]);
  const allEntries = ref<MaintenanceEntryWithDetails[]>([]);
  const loadError = ref(false);
  const { today, refresh: refreshToday } = useToday();
  let refreshId = 0;

  async function refresh() {
    refreshToday();
    const token = ++refreshId;
    const groupId = tenant.value;
    const user = session.value;
    const item = props.currentItemId;
    if (!groupId || !user || readOnly.value) return;
    const get = (filters: MaintenanceFilters) => {
      const query = { ...filters, localDate: today.value };
      return item ? api.items.maintenance.getLog(item, query, groupId) : api.maintenance.getAll(query, groupId);
    };
    const entries = get({ ...applied.value, status: maintenanceFilterStatus.value });
    const unfiltered =
      maintenanceFilterStatus.value === MaintenanceFilterStatus.MaintenanceFilterStatusBoth &&
      !Object.values(applied.value).some(value => value != null && value !== "");
    const [list, summary] = await Promise.all([
      entries,
      unfiltered ? entries : get({ status: MaintenanceFilterStatus.MaintenanceFilterStatusBoth }),
    ]);
    if (
      token !== refreshId ||
      groupId !== tenant.value ||
      user !== session.value ||
      item !== props.currentItemId ||
      readOnly.value
    )
      return;
    loadError.value = list.error || summary.error;
    maintenanceDataList.value = list.error ? [] : list.data;
    allEntries.value = summary.error ? [] : summary.data;
  }

  function serviceChanged() {
    emit("serviceChanged");
    void refresh();
  }

  watch(
    [tenant, session, readOnly, () => props.currentItemId],
    () => {
      maintenanceDataList.value = [];
      allEntries.value = [];
      applied.value = {};
      Object.assign(draftFilters, {
        operation: "",
        providerId: "",
        dateFrom: "",
        dateTo: "",
        mileageMin: "",
        mileageMax: "",
      });
      loadError.value = false;
      void refresh();
    },
    { immediate: true, flush: "sync" }
  );
  watch([maintenanceFilterStatus, applied], () => void refresh());
  onPageVisible(refresh);
  onPageRefresh(refresh);

  const urgencyCards = computed(() => {
    const counts = urgencyCounts(allEntries.value, today.value);
    return (["overdue", "upcoming", "completed"] as const).map(id => ({ id, count: counts[id] }));
  });

  const displayedEntries = computed(() => {
    if (!props.vehicle) return maintenanceDataList.value;
    const date = (entry: MaintenanceEntryWithDetails) =>
      String((isCompleted(entry) ? entry.completedDate : entry.scheduledDate) || "");
    return [...maintenanceDataList.value].sort((a, b) => {
      const completed = isCompleted(a);
      if (completed !== isCompleted(b)) return completed ? 1 : -1;
      return (completed ? -1 : 1) * date(a).localeCompare(date(b)) || a.id.localeCompare(b.id);
    });
  });
  const isCompleted = (entry: MaintenanceEntryWithDetails) => maintenanceUrgency(entry, today.value) === "completed";
  const isOverdue = (entry: MaintenanceEntry) => maintenanceUrgency(entry, today.value) === "overdue";

  const stats = computed(() => {
    const count = maintenanceDataList.value.length;
    const included = maintenanceDataList.value.filter(row => row.countsAsSpend && (!props.vehicle || isCompleted(row)));
    const total = included.reduce((sum, row) => sum + parseFloat(row.cost), 0);
    const average = included.length > 0 ? total / included.length : 0;

    return [
      {
        id: "count",
        title: t("maintenance.total_entries"),
        value: count,
        type: "number" as StatsFormat,
      },
      {
        id: "total",
        title: t("maintenance.total_cost"),
        value: total,
        type: "currency" as StatsFormat,
      },
      {
        id: "average",
        title: t("maintenance.monthly_average"),
        value: average,
        type: "currency" as StatsFormat,
      },
    ];
  });

  async function deleteEntry(id: string) {
    const collectionId = tenant.value;
    const result = await confirm.open(t("maintenance.modal.delete_confirmation"));
    if (result.isCanceled) {
      return;
    }

    const { error } = await api.maintenance.delete(id, collectionId ?? undefined);

    if (error) {
      toast.error(t("maintenance.toast.failed_to_delete"));
      return;
    }
    serviceChanged();
  }

  async function completeEntry(maintenanceEntry: MaintenanceEntryWithDetails) {
    if (maintenanceEntry.appointmentId) {
      if (props.currentItemId) await servicePanel.value?.openAppointment(maintenanceEntry.appointmentId);
      else
        await navigateTo({
          path: `/item/${maintenanceEntry.itemID}/maintenance`,
          query: { appointment: maintenanceEntry.appointmentId },
        });
      return;
    }
    const { error } = await api.maintenance.update(
      maintenanceEntry.id,
      {
        name: maintenanceEntry.name,
        // Local YYYY-MM-DD — using a Date object would JSON-stringify to UTC and
        // shift the day for users east of UTC.
        completedDate: maintenanceEntry.today || toDateOnlyString(new Date()),
        scheduledDate: (maintenanceEntry.scheduledDate as string) ?? "",
        description: maintenanceEntry.description,
        cost: maintenanceEntry.cost,
      },
      tenant.value ?? undefined
    );
    if (error) {
      toast.error(t("maintenance.toast.failed_to_update"));
    }
    serviceChanged();
  }
</script>

<template>
  <section class="space-y-6">
    <div v-if="urgencyCards.length" class="grid grid-cols-3 gap-2 md:gap-6">
      <div
        v-for="card in urgencyCards"
        :key="card.id"
        :data-testid="`maintenance-urgency-${card.id}`"
        class="flex min-w-0 flex-col items-center rounded-lg bg-secondary p-2 text-center text-secondary-foreground shadow"
      >
        <h2 class="text-sm font-medium">{{ $t(`maintenance.urgency.${card.id}`) }}</h2>
        <span
          class="text-2xl font-bold tabular-nums"
          :class="{ 'text-destructive': card.id === 'overdue' && card.count > 0 }"
        >
          {{ card.count }}
        </span>
      </div>
    </div>
    <div class="grid grid-cols-1 gap-6 md:grid-cols-3">
      <StatCard v-for="stat in stats" :key="stat.id" :title="stat.title" :value="stat.value" :type="stat.type" />
    </div>
    <div class="flex">
      <ButtonGroup>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusScheduled ? 'default' : 'outline'
          "
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusScheduled"
        >
          {{ $t("maintenance.filter.scheduled") }}
        </Button>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusCompleted ? 'default' : 'outline'
          "
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusCompleted"
        >
          {{ $t("maintenance.filter.completed") }}
        </Button>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusBoth ? 'default' : 'outline'
          "
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusBoth"
        >
          {{ $t("maintenance.filter.both") }}
        </Button>
      </ButtonGroup>
      <Button
        v-if="props.currentItemId"
        v-write-guard
        class="ml-auto"
        size="sm"
        @click="
          openDialog(DialogID.EditMaintenance, {
            params: { type: 'create', itemId: props.currentItemId },
            onClose: result => {
              if (result) {
                serviceChanged();
              }
            },
          })
        "
      >
        <MdiPlus />
        {{ $t("maintenance.list.new") }}
      </Button>
    </div>
  </section>
  <ServicePanel
    v-if="
      vehicle ||
      garageNavigation.enabled.value ||
      maintenanceDataList.some(row => row.serviceVisitId || row.appointmentId)
    "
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
    <p v-else-if="loadError" role="alert" class="text-sm text-destructive">{{ t("service_log.load_error") }}</p>
    <details v-if="garageNavigation.enabled.value && !readOnly" class="mb-4 rounded border p-3">
      <summary>{{ t("service_log.filters") }}</summary>
      <form class="mt-3 grid gap-2 sm:grid-cols-3" @submit.prevent="applied = { ...draftFilters }">
        <label
          v-for="[field, label] in Object.entries({
            operation: 'operation_filter',
            providerId: 'provider_filter',
            dateFrom: 'from',
            dateTo: 'to',
            mileageMin: 'min_miles',
            mileageMax: 'max_miles',
          })"
          :key="field"
          class="grid gap-1"
        >
          {{ t(`service_log.${label}`)
          }}<input
            v-model="draftFilters[field as keyof typeof draftFilters]"
            :type="field.startsWith('date') ? 'date' : 'text'"
            class="min-w-0 rounded border bg-background p-2"
          />
        </label>
        <Button type="submit" size="sm">{{ t("service_log.apply_filters") }}</Button>
      </form>
    </details>
    <div class="container space-y-6" :role="vehicle ? 'list' : undefined">
      <BaseCard
        v-for="e in displayedEntries"
        :key="e.id"
        :role="vehicle ? 'listitem' : undefined"
        :class="{ 'border-destructive': isOverdue(e) }"
      >
        <BaseSectionHeader class="border-b p-6">
          <span class="mb-2">
            <span v-if="!props.currentItemId">
              <NuxtLink class="hover:underline" :to="`/item/${(e as MaintenanceEntryWithDetails).itemID}/maintenance`">
                {{ (e as MaintenanceEntryWithDetails).itemName }}
              </NuxtLink>
              -
            </span>
            {{ e.name }}
          </span>
          <template #description>
            <div class="flex flex-wrap gap-2">
              <Badge v-if="isOverdue(e)" variant="destructive">{{ $t("maintenance.urgency.overdue") }}</Badge>
              <Badge v-if="isCompleted(e)" variant="outline">
                <MdiCheck class="mr-2" />
                <DateTime :date="e.completedDate" format="human" datetime-type="date" />
              </Badge>
              <Badge v-else-if="validDate(e.scheduledDate)" variant="outline">
                <MdiCalendar class="mr-2" />
                <DateTime :date="e.scheduledDate" format="human" datetime-type="date" />
              </Badge>
              <Badge v-if="e.providerName" variant="outline">{{ e.providerName }}</Badge>
              <Badge v-if="e.legacyCostOmitted" variant="outline">{{ t("ownership.foreign_omitted") }}</Badge>
              <Badge v-if="e.serviceCost && !e.countsAsSpend" variant="outline">
                {{ t(`service_log.payers.${e.serviceCost.payer}`) }} ·
                {{ t(`service_log.costs.${e.serviceCost.costKind}`) }}
                <span v-if="e.serviceCost.totalMinor != null">
                  &nbsp;{{
                    formattedServiceAmount(
                      e.serviceCost.totalMinor,
                      e.currencyExponent ?? 0,
                      e.serviceCost.currency || "USD",
                      getLocaleCode()
                    )
                  }}
                </span>
              </Badge>
              <TooltipProvider v-if="e.countsAsSpend" :delay-duration="0">
                <Tooltip>
                  <TooltipTrigger>
                    <Badge>
                      <span v-if="e.serviceCost?.totalMinor != null && e.serviceCost.currency">{{
                        formattedServiceAmount(
                          e.serviceCost.totalMinor,
                          e.currencyExponent ?? 0,
                          e.serviceCost.currency,
                          getLocaleCode()
                        )
                      }}</span>
                      <Currency v-else :amount="e.cost" />
                    </Badge>
                  </TooltipTrigger>
                  <TooltipContent> {{ $t("maintenance.modal.cost") }} </TooltipContent>
                </Tooltip>
              </TooltipProvider>
            </div>
          </template>
        </BaseSectionHeader>
        <div :class="{ 'p-6': e.description }">
          <Markdown :source="e.description" />
        </div>
        <ButtonGroup class="flex flex-wrap justify-end p-4">
          <template v-if="e.appointmentId">
            <Button
              v-write-guard
              size="sm"
              :disabled="!!(e.appointmentId && currentItemId && !servicePanel?.ready)"
              @click="completeEntry(e)"
            >
              <MdiCheck />
              {{ $t("maintenance.list.complete") }}
            </Button>
          </template>
          <template v-else-if="e.serviceVisitId">
            <Button
              v-if="props.currentItemId"
              size="sm"
              :disabled="!servicePanel?.ready"
              @click="servicePanel?.openVisit(e.serviceVisitId)"
              >{{ t("service_log.details") }}</Button
            >
            <Button v-else as-child size="sm">
              <NuxtLink :to="{ path: `/item/${e.itemID}/maintenance`, query: { visit: e.serviceVisitId } }">{{
                t("service_log.details")
              }}</NuxtLink>
            </Button>
          </template>
          <template v-else>
            <Button
              v-if="garageNavigation.enabled.value && props.currentItemId"
              v-write-guard
              size="sm"
              variant="outline"
              :disabled="!servicePanel?.ready"
              @click="servicePanel?.enrich(e)"
              >{{ t("service_log.enrich") }}</Button
            >
            <Button
              size="sm"
              @click="
                openDialog(DialogID.EditMaintenance, {
                  params: { type: 'update', maintenanceEntry: e },
                  onClose: result => {
                    if (result) {
                      serviceChanged();
                    }
                  },
                })
              "
            >
              <MdiEdit />
              {{ $t("maintenance.list.edit") }}
            </Button>
            <Button
              v-if="!isCompleted(e)"
              v-write-guard
              size="sm"
              variant="outline"
              :disabled="!!(e.appointmentId && currentItemId && !servicePanel?.ready)"
              @click="completeEntry(e)"
            >
              <MdiCheck />
              {{ $t("maintenance.list.complete") }}
            </Button>
            <Button
              v-write-guard
              size="sm"
              variant="outline"
              @click="
                openDialog(DialogID.EditMaintenance, {
                  params: {
                    type: 'duplicate',
                    maintenanceEntry: e,
                    itemId: props.currentItemId ?? (e as MaintenanceEntryWithDetails).itemID,
                  },
                  onClose: result => {
                    if (result) {
                      serviceChanged();
                    }
                  },
                })
              "
            >
              <MdiContentDuplicate />
              {{ $t("maintenance.list.duplicate") }}
            </Button>
            <Button v-write-guard size="sm" variant="destructive" @click="deleteEntry(e.id)">
              <MdiDelete />
              {{ $t("maintenance.list.delete") }}
            </Button>
          </template>
        </ButtonGroup>
      </BaseCard>
      <div v-if="props.currentItemId" class="hidden first:block">
        <button
          v-write-guard
          type="button"
          class="relative block w-full rounded-lg border-2 border-dashed p-12 text-center"
          @click="
            openDialog(DialogID.EditMaintenance, {
              params: { type: 'create', itemId: props.currentItemId },
              onClose: result => {
                if (result) {
                  serviceChanged();
                }
              },
            })
          "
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
