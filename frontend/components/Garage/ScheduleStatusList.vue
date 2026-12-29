<script setup lang="ts">
  import type { GarageServiceOccurrenceKey, GarageServicePlanProgress } from "~/lib/api/types/data-contracts";
  import { maintenanceRecordLocation, serviceDayRange, wholeItemRole } from "~/lib/garage-schedules";
  import { Button } from "~/components/ui/button";
  import { useI18n } from "vue-i18n";

  defineProps<{
    itemId?: string;
    statuses: GarageServicePlanProgress[];
    planNames?: Record<string, string>;
    ruleNames?: Record<string, string>;
    roleNames?: Record<string, string>;
    contextNames?: Record<string, string>;
    canWrite?: boolean;
  }>();
  const emit = defineEmits<{
    select: [status: GarageServicePlanProgress];
    undo: [occurrence: GarageServiceOccurrenceKey];
  }>();
  const { t, te } = useI18n();

  const route = useRoute();
  const { operationLabel } = useServiceOperationLabels();

  function label(section: string, key: string) {
    const path = `garage.schedules.${section}.${key}`;
    return te(path) ? t(path) : key.replaceAll(/[_.]+/g, " ");
  }
</script>

<template>
  <ul class="divide-y">
    <li
      v-for="status in statuses"
      :key="`${status.occurrence.revisionId}/${status.occurrence.contextId}/${status.occurrence.session}`"
      class="space-y-2 py-3"
    >
      <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
        <div>
          <p class="font-medium">
            {{ ruleNames?.[status.ruleId] || status.ruleName || label("operation", status.target.operation) }}
          </p>
          <p class="text-sm text-muted-foreground">
            {{
              [
                planNames?.[status.planId] || status.planName,
                roleNames?.[status.target.roleId],
                contextNames?.[status.occurrence.contextId],
                status.occurrence.session &&
                  t("garage.schedules.session_number", { number: status.occurrence.session }),
              ]
                .filter(Boolean)
                .join(" · ")
            }}
          </p>
        </div>
        <p class="text-sm font-semibold" :class="status.state === 'overdue' ? 'text-destructive' : ''">
          {{ label("state", status.state) }}
          <span v-if="status.decision"> · {{ label("decision", status.decision.kind) }}</span>
        </p>
      </div>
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
                    ? [status.condition.value, status.condition.unit, status.condition.method].filter(Boolean).join(" ")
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
      <p v-if="status.reasons?.length" class="text-sm text-muted-foreground">
        {{ status.reasons.map(reason => label("reason", reason)).join(" · ") }}
      </p>
      <p v-if="status.suppression" class="text-sm text-muted-foreground">
        {{ label("suppression", status.suppression) }}
      </p>
      <Button
        v-if="
          canWrite &&
          !status.applicabilityReview &&
          status.state !== 'cancelled' &&
          (status.state !== 'completed' || (status.checklistLinkId && status.checklistLinkId !== wholeItemRole))
        "
        variant="outline"
        size="sm"
        @click="emit('select', status)"
      >
        {{ t(status.state === "completed" ? "garage.schedules.correct_link" : "garage.schedules.manage_occurrence") }}
      </Button>
      <Button
        v-for="skipped in status.skipped ?? []"
        v-show="canWrite"
        :key="skipped.slot"
        variant="ghost"
        size="sm"
        @click="emit('undo', skipped)"
      >
        {{ t("garage.schedules.undo_skip", { number: skipped.slot }) }}
      </Button>
    </li>
  </ul>
</template>
