<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { useI18n } from "vue-i18n";
  import {
    GarageServiceConditionComparison,
    type MeterList,
    type ScheduleLimitSettings,
    type ScheduleRuleUpdate,
    type ServiceOperation,
    type ServiceRole,
  } from "~/lib/api/types/data-contracts";
  import { searchServiceOperations } from "~/lib/garage-service";
  import {
    changeScheduleLimitMeter,
    initialScheduleLimit,
    scheduleLimitDraft,
    wholeItemRole,
  } from "~/lib/garage-schedules";

  const props = defineProps<{
    operations: ServiceOperation[];
    roles: ServiceRole[];
    meters?: MeterList;
    busy: boolean;
  }>();
  const draft = defineModel<ScheduleRuleUpdate>({ required: true });
  const emit = defineEmits<{ save: []; preview: []; cancel: [] }>();
  const { t } = useI18n();
  const { operationLabel } = useServiceOperationLabels();
  const query = ref("");
  const includeAll = ref(false);
  const filtered = computed(() =>
    searchServiceOperations(
      props.operations.filter(op => !op.retired && (includeAll.value || op.suggested)),
      query.value,
      op => operationLabel(op, op)
    )
  );
  const selectedOperation = computed(() => props.operations.find(op => op.key === draft.value.target.operation));
  const modes = [
    "rolling",
    "once",
    "fixed",
    "condition",
    "preparation",
    "pre_session",
    "post_event",
    "pre_ride",
    "storage_prep",
    "storage_return",
  ];
  const variants = computed(() =>
    ["initial", "subsequent", "severe_initial", "severe_subsequent"].filter(
      variant => draft.value.mode !== "once" || !initialScheduleLimit(variant)
    )
  );
  const isInterval = computed(() => ["rolling", "once", "fixed"].includes(draft.value.mode));
  function roleMatches(role: ServiceRole, operation: ServiceOperation | undefined): boolean {
    return (
      !role.retired &&
      role.component === operation?.component &&
      (!role.position || !operation?.positions?.length || operation.positions.includes(role.position))
    );
  }

  const selectableRoles = computed(() =>
    props.roles.filter(role => role.id === draft.value.target.roleId || roleMatches(role, selectedOperation.value))
  );

  function operationChanged() {
    const operation = selectedOperation.value;
    if (!operation) return;
    draft.value.operationRevision = operation.revision;
    draft.value.target.effect = operation.effect;
    if (!props.roles.some(role => role.id === draft.value.target.roleId && roleMatches(role, operation))) {
      draft.value.target.roleId = wholeItemRole;
    }
  }

  function triggerChanged() {
    if (draft.value.mode === "once") {
      draft.value.limits = draft.value.limits.filter(limit => !initialScheduleLimit(limit.variant));
    }
  }

  function addVariant(variant: string) {
    draft.value.limits.push(scheduleLimitDraft(variant));
  }

  function meterChanged(limit: ScheduleLimitSettings) {
    changeScheduleLimitMeter(
      limit,
      props.meters?.meters.find(meter => meter.id === limit.meterId)
    );
  }
</script>

<template>
  <form class="space-y-3 rounded-lg border p-3" @submit.prevent="emit('save')">
    <div class="grid gap-3 sm:grid-cols-2">
      <label class="grid gap-1"
        >{{ t("garage.schedules.name") }}<Input v-model="draft.name" required maxlength="200"
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.trigger") }}
        <select v-model="draft.mode" class="h-9 rounded-md border bg-background px-2" @change="triggerChanged">
          <option v-for="mode in modes" :key="mode" :value="mode">{{ t(`garage.schedules.mode.${mode}`) }}</option>
        </select>
      </label>
      <div class="space-y-2">
        <label class="grid gap-1">
          {{ t("service_log.search_operations") }}
          <Input v-model="query" type="search" />
        </label>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="includeAll" type="checkbox" />{{ t("service_log.all_operations") }}
        </label>
      </div>
      <label class="grid gap-1"
        >{{ t("garage.schedules.operation") }}
        <select
          v-model="draft.target.operation"
          class="h-9 rounded-md border bg-background px-2"
          required
          @change="operationChanged"
        >
          <option value="" disabled>{{ t("garage.schedules.select_operation") }}</option>
          <option
            v-if="draft.target.operation && !filtered.some(op => op.key === draft.target.operation)"
            :value="draft.target.operation"
          >
            {{ selectedOperation ? operationLabel(selectedOperation, selectedOperation) : draft.target.operation }}
          </option>
          <option v-for="op in filtered" :key="op.key" :value="op.key">
            {{ operationLabel(op, op) }}
          </option>
        </select>
      </label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.target") }}
        <select v-model="draft.target.roleId" class="h-9 rounded-md border bg-background px-2">
          <option :value="wholeItemRole">{{ t("garage.schedules.whole_item") }}</option>
          <option v-for="role in selectableRoles" :key="role.id" :value="role.id">
            {{ role.name }}{{ role.position ? ` · ${role.position}` : "" }}
          </option>
        </select>
      </label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.effective_from") }}<Input v-model="draft.effectiveFrom" type="date"
      /></label>
      <label v-if="isInterval" class="grid gap-1"
        >{{ t("garage.schedules.eligible_from") }}<Input v-model="draft.eligibleFrom" type="date"
      /></label>
    </div>
    <template v-if="isInterval">
      <details class="rounded border p-2">
        <summary class="cursor-pointer font-medium">{{ t("garage.schedules.baseline") }}</summary>
        <div class="mt-2 grid gap-2 sm:grid-cols-3">
          <label class="grid gap-1"
            >{{ t("garage.schedules.earliest_date") }}<Input v-model="draft.baseline.earliest" type="date"
          /></label>
          <label class="grid gap-1"
            >{{ t("garage.schedules.latest_date") }}<Input v-model="draft.baseline.latest" type="date"
          /></label>
          <label class="grid gap-1"
            >{{ t("garage.schedules.starting_phase") }}
            <select v-model="draft.baselinePhase" class="h-9 rounded-md border bg-background px-2">
              <option value="">{{ t("garage.schedules.unknown") }}</option>
              <option value="initial">{{ t("garage.schedules.variant.initial") }}</option>
              <option value="subsequent">{{ t("garage.schedules.variant.subsequent") }}</option>
            </select>
          </label>
          <label v-if="draft.mode === 'fixed'" class="grid gap-1"
            >{{ t("garage.schedules.early_days")
            }}<Input
              :model-value="draft.fixedEarlyDays"
              type="number"
              min="0"
              @update:model-value="draft.fixedEarlyDays = Number($event)"
          /></label>
          <label v-if="draft.mode === 'fixed'" class="grid gap-1"
            >{{ t("garage.schedules.early_usage") }}<Input v-model="draft.fixedEarlyUsage" inputmode="decimal"
          /></label>
        </div>
      </details>
      <fieldset v-for="(limit, index) in draft.limits" :key="limit.variant" class="rounded border px-2 pb-2">
        <legend class="px-1 text-sm font-medium">{{ t(`garage.schedules.variant.${limit.variant}`) }}</legend>
        <div class="grid gap-2 sm:grid-cols-3">
          <label class="grid gap-1"
            >{{ t("garage.schedules.months")
            }}<Input
              :model-value="limit.months"
              type="number"
              min="0"
              max="1200"
              @update:model-value="limit.months = Number($event)"
          /></label>
          <label class="grid gap-1"
            >{{ t("garage.schedules.days")
            }}<Input
              :model-value="limit.days"
              type="number"
              min="0"
              max="36600"
              @update:model-value="limit.days = Number($event)"
          /></label>
          <label class="grid gap-1"
            >{{ t("garage.schedules.lead_days")
            }}<Input
              :model-value="limit.leadDays"
              type="number"
              min="0"
              max="36600"
              @update:model-value="limit.leadDays = Number($event)"
          /></label>
          <label class="grid gap-1"
            >{{ t("garage.schedules.meter") }}
            <select
              v-model="limit.meterId"
              class="h-9 rounded-md border bg-background px-2"
              @change="meterChanged(limit)"
            >
              <option :value="undefined">{{ t("garage.schedules.no_meter") }}</option>
              <option v-for="meter in meters?.meters" :key="meter.id" :value="meter.id">{{ meter.name }}</option>
            </select>
          </label>
          <template v-if="limit.meterId">
            <label class="grid gap-1"
              >{{ t("garage.schedules.threshold") }}<Input v-model="limit.amount" inputmode="decimal" required
            /></label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.unit") }}
              <select v-model="limit.unit" class="h-9 rounded-md border bg-background px-2" required>
                <option
                  v-for="unit in meters?.units.filter(unit => unit.dimension === limit.dimension)"
                  :key="unit.key"
                  :value="unit.key"
                >
                  {{ unit.key }}
                </option>
              </select>
            </label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.lead_usage") }}<Input v-model="limit.leadUsage" inputmode="decimal"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.starting_lifetime") }}<Input v-model="limit.baselineLifetime" inputmode="decimal"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.starting_reading")
              }}<Input
                :model-value="limit.baselineReadingId ?? ''"
                @update:model-value="value => (limit.baselineReadingId = String(value) || undefined)"
            /></label>
          </template>
        </div>
        <details class="mt-2">
          <summary class="cursor-pointer text-sm">{{ t("garage.schedules.original_guidance") }}</summary>
          <div class="mt-2 grid gap-2 sm:grid-cols-2">
            <label class="grid gap-1"
              >{{ t("garage.schedules.months")
              }}<Input
                :model-value="limit.sourceMonths"
                type="number"
                min="0"
                max="1200"
                @update:model-value="limit.sourceMonths = Number($event)"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.days")
              }}<Input
                :model-value="limit.sourceDays"
                type="number"
                min="0"
                max="36600"
                @update:model-value="limit.sourceDays = Number($event)"
            /></label>
            <label v-if="limit.meterId" class="grid gap-1"
              >{{ t("garage.schedules.threshold") }}<Input v-model="limit.sourceAmount" inputmode="decimal"
            /></label>
            <label v-if="limit.meterId" class="grid gap-1"
              >{{ t("garage.schedules.unit") }}<Input v-model="limit.sourceUnit"
            /></label>
          </div>
        </details>
        <Button
          v-if="limit.variant !== 'subsequent'"
          type="button"
          variant="ghost"
          size="sm"
          @click="draft.limits.splice(index, 1)"
          >{{ t("global.remove") }}</Button
        >
      </fieldset>
      <div class="flex flex-wrap gap-2">
        <Button
          v-for="variant in variants.filter(
            value =>
              value !== 'subsequent' &&
              !draft.limits.some(limit => limit.variant === value) &&
              (draft.mode !== 'once' || !value.endsWith('initial'))
          )"
          :key="variant"
          type="button"
          variant="outline"
          size="sm"
          @click="addVariant(variant)"
        >
          {{ t("garage.schedules.add_variant", { variant: t(`garage.schedules.variant.${variant}`) }) }}
        </Button>
      </div>
    </template>
    <div v-else-if="draft.mode === 'condition'" class="grid gap-2 sm:grid-cols-2">
      <label class="grid gap-1"
        >{{ t("garage.schedules.signal") }}<Input v-model="draft.conditionSignal" required maxlength="120"
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.comparison") }}
        <select v-model="draft.conditionComparison" class="h-9 rounded-md border bg-background px-2">
          <option
            v-for="comparison in Object.values(GarageServiceConditionComparison)"
            :key="comparison"
            :value="comparison"
          >
            {{ t(`garage.schedules.comparison_type.${comparison}`) }}
          </option>
        </select>
      </label>
      <template v-if="draft.conditionComparison !== 'reported_due'">
        <label class="grid gap-1"
          >{{ t("garage.schedules.threshold") }}<Input v-model="draft.conditionThreshold" inputmode="decimal" required
        /></label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.unit") }}<Input v-model="draft.conditionUnit" required
        /></label>
      </template>
    </div>
    <label
      v-else-if="['preparation', 'post_event', 'storage_prep', 'storage_return'].includes(draft.mode)"
      class="grid gap-1 sm:max-w-64"
    >
      {{ t("garage.schedules.task_days")
      }}<Input
        :model-value="draft.taskDays"
        type="number"
        min="0"
        max="36600"
        @update:model-value="draft.taskDays = Number($event)"
      />
    </label>
    <div class="grid gap-2 sm:grid-cols-2">
      <label class="grid gap-1"
        >{{ t("garage.schedules.source") }}<Input v-model="draft.sourceName" maxlength="255"
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.reference") }}<Input v-model="draft.sourceReference" maxlength="500"
      /></label>
    </div>
    <label class="flex items-center gap-2"
      ><input v-model="draft.confirmed" type="checkbox" />{{ t("garage.schedules.confirm_intervals") }}</label
    >
    <label class="flex items-center gap-2"
      ><input v-model="draft.ridingOnly" type="checkbox" />{{ t("garage.schedules.riding_only") }}</label
    >
    <label v-if="draft.expectedRevision" class="flex items-center gap-2"
      ><input v-model="draft.retired" type="checkbox" />{{ t("garage.schedules.retire_rule") }}</label
    >
    <div class="flex flex-wrap gap-2">
      <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button>
      <Button type="button" variant="outline" :disabled="busy" @click="emit('preview')">{{
        t("garage.schedules.preview_rule")
      }}</Button>
      <Button type="button" variant="ghost" @click="emit('cancel')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
