<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import TaskRow from "~/components/Maintenance/TaskRow.vue";
  import Filters, { type ServiceFilterDraft } from "~/components/Maintenance/Filters.vue";
  import CollectionAmount from "~/components/Garage/CollectionAmount.vue";
  import SchedulePanel from "~/components/Garage/SchedulePanel.vue";
  import ServiceAddMenu from "~/components/Garage/ServiceAddMenu.vue";
  import ServiceHistoryList from "~/components/Garage/ServiceHistoryList.vue";
  import ServicePanel from "~/components/Garage/ServicePanel.vue";
  import { Button } from "~/components/ui/button";
  import type { MaintenanceFilters } from "~/lib/api/classes/maintenance";
  import {
    matchesServiceFilters,
    parseServiceFilters,
    serviceHistoryRecords,
    serviceHistoryStats,
    upcomingServiceTasks,
  } from "~/lib/garage-service-history";
  import { maintenanceUrgency } from "~/lib/overview/maintenance";

  const props = defineProps<{ itemId: string; acceptRecordLink: boolean }>();
  const emit = defineEmits<{
    serviceChanged: [];
    scheduleChanged: [];
    recordLinkHandled: [kind: "appointment" | "visit", id: string];
  }>();
  const { t } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const garageNavigation = useGarageNavigation();
  const { records, loading, failed, today, load } = useVehicleServiceRecords(() => props.itemId);
  const schedule = ref<InstanceType<typeof SchedulePanel>>();
  const service = ref<InstanceType<typeof ServicePanel>>();
  const directoryTarget = ref<HTMLElement>();

  // The page answers with refresh(), as it does for a change on another of its tabs.
  function serviceChanged() {
    emit("serviceChanged");
  }

  const { createEntry, editEntry, duplicateEntry, completeEntry, deleteEntry } = useMaintenanceWrites({
    itemId: () => props.itemId,
    // Not the filtered list: the filters are for the history, and tasks can be changed whatever they are.
    isListed: id => !!records.value?.log.some(entry => entry.id === id),
    openAppointment: id => service.value?.openAppointment(id),
    changed: serviceChanged,
  });

  const tasks = computed(() =>
    upcomingServiceTasks(records.value?.log ?? [], today.value).filter(
      entry => !entry.appointmentId || !schedule.value?.shownAppointments?.has(entry.appointmentId)
    )
  );

  const shownTasks = 2;
  const allTasks = ref(false);

  const filters = ref<MaintenanceFilters>({});
  const filterError = ref(false);
  const filterForm = ref(0);
  function applyFilters(draft: ServiceFilterDraft) {
    const parsed = parseServiceFilters(draft);
    filterError.value = !parsed;
    if (parsed) filters.value = parsed;
  }
  function clearFilters() {
    filters.value = {};
    filterError.value = false;
    filterForm.value++;
  }
  watch([tenant, session, () => props.itemId, garageNavigation.enabled], clearFilters, { flush: "sync" });

  const history = computed(() => (records.value ? serviceHistoryRecords(records.value, today.value) : []));
  const matching = computed(() => history.value.filter(record => matchesServiceFilters(record, filters.value)));
  const stats = computed(() =>
    serviceHistoryStats(
      matching.value,
      records.value?.currency ?? "",
      records.value?.today ?? "",
      records.value?.currencyExponent
    )
  );

  const problem = computed(() => {
    if (!failed.value || readOnly.value) return "";
    if (!records.value) return t("service_log.load_error");
    return t(records.value.complete ? "service_log.stale" : "service_log.incomplete");
  });

  const commands: Record<string, () => unknown> = {
    visit: () => service.value?.add("visit"),
    history: () => service.value?.add("history"),
    invoice: () => service.value?.add("invoice"),
    condition: () => schedule.value?.addCondition(),
    task: createEntry,
    book: () => schedule.value?.book(),
    event: () => schedule.value?.addEvent(),
    catalog: () => schedule.value?.findRecommendations(),
    plan: () => schedule.value?.addPlan(),
    rule: () => schedule.value?.addRule(),
  };

  const choices = computed(() => {
    const unavailable = t("service_log.add.unavailable");
    const saving = service.value?.busy ? t("service_log.add.busy") : undefined;
    const record = service.value?.canWrite ? saving : unavailable;
    const visit = record ?? (service.value?.active ? undefined : t("service_log.add.not_active"));
    const blocked = schedule.value?.limited ? t("service_log.add.limited") : unavailable;
    const setup = schedule.value?.canAdd ? undefined : blocked;
    const choice = (id: string, label: string, help: string, reason?: string) => ({
      id,
      label: t(label),
      help: t(`service_log.add.${help}`),
      unavailable: reason,
    });
    return [
      {
        id: "past",
        label: t("service_log.add.past"),
        choices: [
          choice("visit", "service_log.new_visit", "visit_help", visit),
          choice("history", "service_log.new_history", "history_help", record),
          choice("invoice", "service_log.add.invoice", "invoice_help", visit),
          choice("condition", "garage.schedules.add_condition", "condition_help", setup),
        ],
      },
      {
        id: "ahead",
        label: t("service_log.add.ahead"),
        choices: [
          choice("task", "service_log.add.task", "task_help"),
          choice(
            "book",
            "garage.appointments.book",
            "book_help",
            setup ??
              (schedule.value?.rescheduling
                ? t("service_log.add.rescheduling")
                : schedule.value?.canBook
                  ? undefined
                  : t("service_log.add.nothing_to_book"))
          ),
          choice("event", "garage.schedules.add_event", "event_help", setup),
        ],
      },
      {
        id: "schedule",
        label: t("service_log.add.schedule"),
        choices: [
          choice("catalog", "garage.catalog.find", "catalog_help", schedule.value?.canBrowse ? undefined : blocked),
          choice("plan", "garage.schedules.add_plan", "plan_help", setup),
          choice(
            "rule",
            "garage.schedules.add_rule",
            "rule_help",
            setup ?? (schedule.value?.hasPlans ? undefined : t("service_log.add.no_plan"))
          ),
        ],
      },
    ];
  });

  function editDirectory() {
    void service.value?.add("directory");
  }

  defineExpose({
    refresh() {
      // A corrected odometer reading changes the history too.
      void load();
      return schedule.value?.refresh();
    },
  });
</script>

<template>
  <div class="space-y-4">
    <div v-if="problem" class="flex flex-wrap items-center gap-2">
      <p role="alert" class="text-sm text-destructive">{{ problem }}</p>
      <Button size="sm" variant="outline" :disabled="loading" @click="load">{{ t("global.retry") }}</Button>
    </div>
    <SchedulePanel
      ref="schedule"
      :item-id="itemId"
      vehicle
      :log="records"
      @changed="emit('scheduleChanged')"
      @log-outdated="load"
    >
      <template #add>
        <ServiceAddMenu :groups="choices" @select="commands[$event]?.()" />
      </template>
      <template #tasks>
        <div v-if="tasks.length" class="space-y-2">
          <TaskRow
            v-for="entry in allTasks ? tasks : tasks.slice(0, shownTasks)"
            :key="entry.id"
            :entry="entry"
            :overdue="maintenanceUrgency(entry, today) === 'overdue'"
            :can-enrich="garageNavigation.enabled.value"
            :service-ready="service?.ready"
            :hide-complete="!!entry.appointmentId && schedule?.limited"
            @complete="completeEntry(entry)"
            @details="service?.openVisit(entry.serviceVisitId!, $event)"
            @enrich="service?.enrich(entry)"
            @edit="editEntry(entry)"
            @duplicate="duplicateEntry(entry)"
            @delete="deleteEntry(entry)"
          />
          <Button
            v-if="tasks.length > shownTasks"
            size="sm"
            variant="ghost"
            :aria-expanded="allTasks"
            @click="allTasks = !allTasks"
            >{{
              allTasks ? t("service_log.fewer_tasks") : t("service_log.more_tasks", tasks.length - shownTasks)
            }}</Button
          >
        </div>
        <p v-if="records && !tasks.length" class="text-sm text-muted-foreground">{{ t("service_log.no_tasks") }}</p>
      </template>
      <template #history>
        <ServicePanel
          ref="service"
          vehicle
          maintenance
          :show-history="false"
          :today="records?.today"
          :item-id="itemId"
          :accept-record-link="acceptRecordLink"
          :directory-target="directoryTarget"
          data-testid="service-history"
          @record-link-handled="(kind, id) => emit('recordLinkHandled', kind, id)"
          @changed="serviceChanged"
        >
          <p v-if="loading && !records" aria-live="polite" class="text-sm text-muted-foreground">
            {{ t("service_log.loading") }}
          </p>
          <template v-if="records">
            <dl class="flex flex-wrap gap-x-10 gap-y-3" data-testid="service-history-stats">
              <div>
                <dt class="text-sm text-muted-foreground">{{ t("service_log.stats.records") }}</dt>
                <dd class="text-xl font-semibold tabular-nums">{{ records.complete ? stats.records : "—" }}</dd>
                <dd v-if="records.complete" class="text-xs text-muted-foreground">
                  {{ t("service_log.stats.split", { completed: stats.completed, evidence: stats.evidence }) }}
                </dd>
              </div>
              <div>
                <dt class="text-sm text-muted-foreground">{{ t("maintenance.total_cost") }}</dt>
                <dd class="text-xl font-semibold tabular-nums">
                  <CollectionAmount
                    v-if="records.complete && stats.total !== null"
                    :amount="stats.total"
                    :currency="records.currency"
                    :exponent="records.currencyExponent"
                  />
                  <template v-else>—</template>
                </dd>
                <dd v-if="records.complete" class="text-xs text-muted-foreground">
                  {{ t("service_log.stats.priced", { priced: stats.priced, records: stats.records }) }}
                </dd>
              </div>
              <div v-if="records.complete && stats.average !== null">
                <dt class="text-sm text-muted-foreground">{{ t("maintenance.monthly_average") }}</dt>
                <dd class="text-xl font-semibold tabular-nums">
                  <CollectionAmount
                    :amount="stats.average"
                    :currency="records.currency"
                    :exponent="records.currencyExponent"
                  />
                </dd>
                <dd class="text-xs text-muted-foreground">{{ t("service_log.stats.average_help") }}</dd>
              </div>
            </dl>
            <Filters
              v-if="garageNavigation.enabled.value"
              v-show="!readOnly"
              :key="`${tenant}|${session}|${itemId}|${filterForm}`"
              @apply="applyFilters"
            >
              <Button v-if="Object.keys(filters).length" type="button" size="sm" variant="ghost" @click="clearFilters">
                {{ t("service_log.clear_filters") }}
              </Button>
              <p v-if="filterError" role="alert" class="text-sm text-destructive sm:col-span-3">
                {{ t("service_log.invalid_filters") }}
              </p>
            </Filters>
            <ServiceHistoryList
              v-if="matching.length"
              :records="matching"
              :currency="records.currency"
              :exponent="records.currencyExponent"
              :ready="!!service?.ready"
              :can-write="!!service?.canWrite"
              :can-enrich="garageNavigation.enabled.value"
              @details="
                (record, event) =>
                  service?.openDetails(record.entry?.serviceVisitId ?? record.id, record.kind === 'visit', event)
              "
              @source="(visitId, event) => service?.openSource(visitId, event)"
              @reconcile="service?.openReconciliation($event)"
              @enrich="service?.enrich($event)"
              @edit="editEntry"
              @duplicate="duplicateEntry"
              @delete="deleteEntry"
            />
            <p v-else-if="records.complete" class="text-sm text-muted-foreground">
              {{ t(history.length ? "service_log.no_matches" : "service_log.no_history") }}
            </p>
          </template>
        </ServicePanel>
      </template>
      <template v-if="service?.canWrite" #setup>
        <div class="space-y-3 border-t pt-4">
          <Button
            v-write-guard
            variant="outline"
            class="h-auto whitespace-normal"
            :disabled="service?.busy"
            @click="editDirectory"
            >{{ t("service_log.directory") }}</Button
          >
          <div ref="directoryTarget" />
        </div>
      </template>
    </SchedulePanel>
  </div>
</template>
