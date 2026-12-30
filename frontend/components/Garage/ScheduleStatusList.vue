<script setup lang="ts">
  import type { GarageServiceOccurrenceKey, GarageServicePlanProgress } from "~/lib/api/types/data-contracts";
  import { GarageScheduleState } from "~/lib/api/types/data-contracts";
  import { maintenanceRecordLocation, serviceDayRange, wholeItemRole } from "~/lib/garage-schedules";
  import { focusLost } from "~/lib/focus-form";
  import { serviceStatusKey } from "~/lib/garage-service-status";
  import { Badge } from "~/components/ui/badge";
  import { Button } from "~/components/ui/button";
  import { useI18n } from "vue-i18n";
  import MdiChevronRight from "~icons/mdi/chevron-right";

  const props = defineProps<{
    itemId?: string;
    statuses: GarageServicePlanProgress[];
    planNames?: Record<string, string>;
    ruleNames?: Record<string, string>;
    roleNames?: Record<string, string>;
    contextNames?: Record<string, string>;
    canWrite?: boolean;
    /** Shows the details of every service at first. */
    open?: boolean;
    /** Names the plan in each line, for services of several plans. */
    showPlan?: boolean;
    /** The heading above the list already says what these services miss. */
    reasonSaid?: boolean;
    /** The service that the editor slot is about. Its details stay open. */
    selected?: string;
    /** That service is being saved, so no other one can take its editor. */
    saving?: boolean;
  }>();
  const emit = defineEmits<{
    select: [status: GarageServicePlanProgress];
    undo: [occurrence: GarageServiceOccurrenceKey];
  }>();
  defineSlots<{ editor?: () => unknown }>();
  const { t, te } = useI18n();
  const { dueText, possibleDates, reasonText } = useServiceDue();

  const route = useRoute();
  const { operationLabel } = useServiceOperationLabels();

  function label(section: string, key: string) {
    const path = `garage.schedules.${section}.${key}`;
    return te(path) ? t(path) : key.replaceAll(/[_.]+/g, " ");
  }

  function where(status: GarageServicePlanProgress) {
    return [
      props.showPlan && (props.planNames?.[status.planId] || status.planName),
      props.roleNames?.[status.target.roleId],
      props.contextNames?.[status.occurrence.contextId],
      status.occurrence.session && t("garage.schedules.session_number", { number: status.occurrence.session }),
    ]
      .filter(Boolean)
      .join(" · ");
  }

  /** What was decided about the service, instead of when it is due. */
  function decisionText({ decision }: GarageServicePlanProgress) {
    if (!decision) return "";
    return decision.kind === "snooze" && decision.untilDate
      ? t("garage.schedules.snoozed_until", { date: fmtDate(decision.untilDate) })
      : label("decided", decision.kind);
  }

  const badges: Partial<Record<GarageScheduleState, "destructive" | "outline">> = {
    [GarageScheduleState.ScheduleOverdue]: "destructive",
    [GarageScheduleState.ScheduleDue]: "destructive",
    [GarageScheduleState.ScheduleDueSoon]: "outline",
    [GarageScheduleState.ScheduleReview]: "outline",
  };
  function badge(status: GarageServicePlanProgress) {
    if (props.reasonSaid) return;
    // What was put off is not as urgent as its date.
    return badges[status.state] && (status.decision || status.suppression ? "outline" : badges[status.state]);
  }
  /** "Upcoming" says nothing beside a date. */
  const stateShown = (status: GarageServicePlanProgress) =>
    !props.reasonSaid && (status.state !== GarageScheduleState.ScheduleUpcoming || !line(status));
  function line(status: GarageServicePlanProgress) {
    if (status.suppression) return label("suppression", status.suppression);
    if (status.decision) return decisionText(status);
    if (props.reasonSaid) return possibleDates(status);
    return [GarageScheduleState.ScheduleCompleted, GarageScheduleState.ScheduleCancelled].includes(status.state)
      ? ""
      : dueText(status);
  }

  const manageable = (status: GarageServicePlanProgress) =>
    props.canWrite &&
    !status.applicabilityReview &&
    status.state !== GarageScheduleState.ScheduleCancelled &&
    (status.state !== GarageScheduleState.ScheduleCompleted ||
      (!!status.checklistLinkId && status.checklistLinkId !== wholeItemRole));

  /** The rows that are not as `open` says, because someone opened or closed them. */
  const toggled = defineModel<Set<string>>("toggled", { default: () => new Set<string>() });
  const isOpen = (key: string) => key === props.selected || toggled.value.has(key) !== !!props.open;
  function rowToggled(key: string, event: Event) {
    const open = (event.target as HTMLDetailsElement).open;
    // The event can come after the editor was opened in the row. The row stays open after it.
    if (open === (toggled.value.has(key) !== !!props.open)) return;
    const next = new Set(toggled.value);
    if (!next.delete(key)) next.add(key);
    toggled.value = next;
  }

  const list = ref<HTMLElement>();
  const row = (key: string) =>
    [...(list.value?.children ?? [])].find(item => (item as HTMLElement).dataset.service === key);
  // The button that opened the editor is gone then, and is back when the editor closes.
  watch(
    () => props.selected,
    async (now, before) => {
      const key = now ?? before;
      await nextTick();
      if (!key || !focusLost(list.value)) return;
      const place = now ? "[data-service-editor] :is([role='combobox'], select, input)" : "[data-service-manage]";
      row(key)?.querySelector<HTMLElement>(place)?.focus({ preventScroll: true });
    }
  );
</script>

<template>
  <ul ref="list" class="divide-y">
    <li v-for="status in statuses" :key="serviceStatusKey(status)" :data-service="serviceStatusKey(status)">
      <details
        class="group"
        :open="isOpen(serviceStatusKey(status))"
        @toggle="rowToggled(serviceStatusKey(status), $event)"
      >
        <!-- An editor and what it says stay in view until it is closed. -->
        <summary
          class="flex cursor-pointer list-none items-start gap-1 rounded py-2 text-sm hover:bg-muted coarse:min-h-11 coarse:py-3 [&::-webkit-details-marker]:hidden"
          @click="serviceStatusKey(status) === selected && $event.preventDefault()"
        >
          <MdiChevronRight class="size-5 shrink-0 text-muted-foreground group-open:rotate-90" aria-hidden="true" />
          <span class="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-0.5">
            <span class="min-w-0 break-words">
              <span class="font-medium">{{
                ruleNames?.[status.ruleId] || status.ruleName || label("operation", status.target.operation)
              }}</span>
              <span v-if="where(status)" class="text-muted-foreground"> · {{ where(status) }}</span>
            </span>
            <span class="ml-auto flex min-w-0 flex-wrap items-center gap-x-2 text-muted-foreground max-sm:ml-0">
              <span v-if="line(status)">{{ line(status) }}</span>
              <Badge v-if="badge(status)" :variant="badge(status)" class="shrink-0 py-0">{{
                label("state", status.state)
              }}</Badge>
              <span v-else-if="stateShown(status)" class="shrink-0">{{ label("state", status.state) }}</span>
            </span>
          </span>
        </summary>
        <div class="space-y-2 pb-3 pl-6">
          <p v-if="!showPlan" class="text-sm text-muted-foreground">
            {{ planNames?.[status.planId] || status.planName }}
          </p>
          <dl class="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] gap-x-2 gap-y-1 text-sm">
            <template v-if="status.baseline">
              <dt>{{ t("garage.schedules.baseline") }}</dt>
              <dd>{{ fmtDateRange(status.baseline?.earliest, status.baseline?.latest) }}</dd>
            </template>
            <template v-if="status.baselineSource">
              <dt>{{ t("garage.schedules.baseline_record") }}</dt>
              <dd>
                {{
                  operationLabel(
                    { key: status.target.operation, label: status.baselineSource.label },
                    status.baselineSource
                  )
                }}
                ·
                <NuxtLink
                  v-if="itemId && status.baselineSource.kind === 'visit'"
                  :to="maintenanceRecordLocation(itemId, 'visit', status.baselineSource.recordId, route)"
                  class="underline"
                  >{{ status.baselineSource.title }}</NuxtLink
                >
                <span v-else>{{ status.baselineSource.title }}</span>
              </dd>
            </template>
            <template v-if="status.calendar?.due || status.window">
              <dt>{{ t("garage.schedules.deadline") }}</dt>
              <dd>
                {{
                  fmtDateRange(
                    (status.calendar?.due ?? status.window)?.earliest,
                    (status.calendar?.due ?? status.window)?.latest
                  )
                }}
              </dd>
            </template>
            <template v-if="status.calendar?.elapsedDays">
              <dt>{{ t("garage.schedules.elapsed_days") }}</dt>
              <dd>{{ serviceDayRange(status.calendar.elapsedDays) }}</dd>
            </template>
            <template v-if="status.calendar?.remainingDays">
              <dt>{{ t("garage.schedules.remaining_days") }}</dt>
              <dd>{{ serviceDayRange(status.calendar.remainingDays) }}</dd>
            </template>
            <template v-if="status.usage">
              <dt>{{ t("garage.schedules.threshold") }}</dt>
              <dd>{{ status.usage.threshold }} {{ status.usage.unit }}</dd>
              <dt v-if="status.usage.remaining !== undefined">{{ t("garage.schedules.remaining_usage") }}</dt>
              <dd v-if="status.usage.remaining !== undefined">{{ status.usage.remaining }} {{ status.usage.unit }}</dd>
              <dt v-if="status.usage.elapsed !== undefined">{{ t("garage.schedules.elapsed_usage") }}</dt>
              <dd v-if="status.usage.elapsed !== undefined">
                {{ status.usage.lowerBound ? "≥ " : "" }}{{ status.usage.elapsed }} {{ status.usage.unit }}
              </dd>
              <dt v-if="status.usage.consumptionPercent">{{ t("garage.schedules.consumption") }}</dt>
              <dd v-if="status.usage.consumptionPercent">
                {{ status.usage.lowerBound ? "≥ " : "" }}{{ status.usage.consumptionPercent }}%
              </dd>
              <dt v-if="status.usage.measuredAt">{{ t("garage.schedules.measurement") }}</dt>
              <dd v-if="status.usage.measuredAt">
                {{ status.usage.measured }} {{ status.usage.unit }} · {{ fmtDate(status.usage.measuredAt) }} ({{
                  t("garage.schedules.days_old", { days: status.usage.measurementAgeDays })
                }})
              </dd>
              <dt v-if="status.usage.projectedDueDate">{{ t("garage.schedules.projected") }}</dt>
              <dd v-if="status.usage.projectedDueDate">{{ fmtDate(status.usage.projectedDueDate) }}</dd>
            </template>
            <template v-if="status.conditionThreshold">
              <dt>{{ t("garage.schedules.threshold") }}</dt>
              <dd>{{ status.conditionThreshold }} {{ status.conditionUnit || status.condition?.unit }}</dd>
            </template>
            <template v-if="status.condition">
              <dt>{{ t("garage.schedules.measurement") }}</dt>
              <dd>
                {{
                  [
                    status.conditionThreshold || status.condition.value || status.condition.unit
                      ? status.condition.value
                        ? [status.condition.value, status.condition.unit, status.condition.method]
                            .filter(Boolean)
                            .join(" ")
                        : [t("garage.schedules.reason.missing_condition_measurement"), status.condition.method]
                            .filter(Boolean)
                            .join(" · ")
                      : [
                          t(
                            status.condition.indicatedDue
                              ? "garage.schedules.reason.condition_reported_due"
                              : "garage.schedules.reason.condition_not_due"
                          ),
                          status.condition.method,
                        ]
                          .filter(Boolean)
                          .join(" · "),
                    fmtDateRange(status.condition.at.dates.earliest, status.condition.at.dates.latest),
                  ]
                    .filter(Boolean)
                    .join(" · ")
                }}
              </dd>
            </template>
          </dl>
          <p
            v-if="status.reasons?.length && !line(status).endsWith(reasonText(status.reasons))"
            class="text-sm text-muted-foreground"
          >
            {{ reasonText(status.reasons) }}
          </p>
          <p v-if="status.suppression && status.decision" class="text-sm text-muted-foreground">
            {{ decisionText(status) }}
          </p>
          <div v-if="canWrite" class="flex flex-wrap gap-2">
            <Button
              v-if="manageable(status) && serviceStatusKey(status) !== selected"
              variant="outline"
              size="sm"
              data-service-manage
              :disabled="saving"
              @click="emit('select', status)"
            >
              {{
                t(
                  status.state === "completed"
                    ? "garage.schedules.correct_link"
                    : contextNames?.[status.occurrence.contextId]
                      ? "garage.schedules.manage_task"
                      : "garage.schedules.manage_service"
                )
              }}
            </Button>
            <Button
              v-for="skipped in status.skipped ?? []"
              :key="skipped.slot"
              variant="ghost"
              size="sm"
              @click="emit('undo', skipped)"
            >
              {{ t("garage.schedules.undo_skip", { number: skipped.slot }) }}
            </Button>
          </div>
          <div v-if="canWrite && serviceStatusKey(status) === selected" data-service-editor>
            <slot name="editor" />
          </div>
        </div>
      </details>
    </li>
  </ul>
</template>
