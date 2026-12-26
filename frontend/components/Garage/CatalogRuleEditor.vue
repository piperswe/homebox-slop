<script setup lang="ts">
  import { Input } from "~/components/ui/input";
  import { catalogLimitLabel, catalogOverride } from "~/lib/garage-catalog";
  import type {
    CatalogObservationView,
    CatalogRule,
    CatalogSelection,
    MeterSummary,
    ServiceRole,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    rule: CatalogRule;
    operationComponent: string;
    meters: MeterSummary[];
    roles: ServiceRole[];
    observations: CatalogObservationView[];
  }>();

  const draft = defineModel<CatalogSelection>({ required: true });

  const compatibleRoles = computed(() =>
    props.roles.filter(
      role =>
        !role.retired &&
        role.component === props.operationComponent &&
        (!props.rule.applies.component || props.rule.applies.component.positions.includes(role.position ?? ""))
    )
  );
  const compatibleObservations = computed(() =>
    props.observations.filter(obs => {
      const component = props.rule.applies.component;
      const assembly = props.roles.find(role => role.id === obs.roleId);
      const target = props.roles.find(role => role.id === draft.value.roleId);
      return (
        component &&
        assembly &&
        target &&
        obs.current &&
        assembly.component === component.assembly &&
        assembly.position === target.position &&
        obs.make.toLowerCase() === component.make.toLowerCase() &&
        obs.model.toLowerCase() === component.model.toLowerCase()
      );
    })
  );

  function changeOverride(index: number, enabled: boolean) {
    const choice = draft.value.limits[index];
    const limit = props.rule.limits[index];
    if (!choice || !limit) return;
    const meter =
      props.meters.find(meter => meter.id === choice.meterId) ??
      props.meters.find(meter => meter.dimension === limit.dimension && meter.primary);
    choice.override = enabled ? catalogOverride(limit, meter?.displayUnit ?? "") : undefined;
  }
</script>

<template>
  <div class="grid gap-3 rounded border bg-muted/20 p-3 text-sm">
    <div v-if="rule.applies.component || (!draft.ruleId && compatibleRoles.length)" class="grid gap-2 sm:grid-cols-2">
      <label class="grid gap-1"
        >{{ $t("garage.catalog.task_position") }}
        <select
          v-model="draft.roleId"
          class="h-9 rounded-md border bg-background px-2"
          :disabled="!!draft.ruleId"
          @change="draft.observationRoleId = undefined"
        >
          <option :value="undefined">
            {{ $t(rule.applies.component ? "garage.catalog.choose" : "garage.schedules.whole_item") }}
          </option>
          <option v-for="role in compatibleRoles" :key="role.id" :value="role.id">
            {{ role.name }}
          </option>
        </select>
      </label>
      <label v-if="rule.applies.component" class="grid gap-1"
        >{{ $t("garage.catalog.observed_assembly") }}
        <select v-model="draft.observationRoleId" class="h-9 rounded-md border bg-background px-2">
          <option :value="undefined">{{ $t("garage.catalog.choose") }}</option>
          <option v-for="obs in compatibleObservations" :key="obs.id" :value="obs.roleId">
            {{ obs.make }} {{ obs.model }} · {{ obs.observedOn }}
          </option>
        </select>
      </label>
    </div>
    <label v-if="!draft.ruleId && rule.mode !== 'condition'" class="grid gap-1"
      >{{ $t("garage.catalog.baseline_day") }}
      <Input
        :model-value="draft.baseline.earliest"
        type="date"
        @update:model-value="draft.baseline = { earliest: String($event), latest: String($event) }"
      />
    </label>
    <label v-if="draft.ruleId" class="grid gap-1"
      >{{ $t("garage.catalog.occurrence_decisions") }}
      <select v-model="draft.decisionChoice" class="h-9 rounded-md border bg-background px-2">
        <option value="">{{ $t("garage.catalog.choose") }}</option>
        <option value="carry">
          {{ $t("garage.catalog.carry_decisions") }}
        </option>
        <option value="clear">
          {{ $t("garage.catalog.clear_decisions") }}
        </option>
      </select>
    </label>
    <fieldset v-for="(choice, index) in draft.limits" :key="choice.variant" class="space-y-2 rounded border p-2">
      <legend class="px-1 font-medium">
        {{ $t(`garage.schedules.variant.${choice.variant}`) }}
      </legend>
      <p>{{ catalogLimitLabel(rule.limits[index]!) }}</p>
      <label v-if="rule.limits[index]?.usage?.length && !draft.ruleId" class="grid gap-1"
        >{{ $t("garage.catalog.meter") }}
        <select v-model="choice.meterId" class="h-9 rounded-md border bg-background px-2">
          <option :value="undefined">
            {{ $t("garage.catalog.default_meter") }}
          </option>
          <option
            v-for="meter in meters.filter(meter => meter.dimension === rule.limits[index]?.dimension)"
            :key="meter.id"
            :value="meter.id"
          >
            {{ meter.name }} · {{ meter.displayUnit }}
          </option>
        </select>
      </label>
      <label v-if="rule.mode === 'once' && rule.limits[index]?.usage?.length && !draft.ruleId" class="grid gap-1"
        >{{ $t("garage.catalog.baseline_amount") }}
        <Input v-model="choice.baselineLifetime" inputmode="decimal" />
      </label>
      <label class="flex items-center gap-2"
        ><input
          type="checkbox"
          :checked="!!choice.override"
          @change="changeOverride(index, ($event.target as HTMLInputElement).checked)"
        />{{ $t("garage.catalog.override_interval") }}</label
      >
      <div v-if="choice.override" class="grid gap-2 sm:grid-cols-2">
        <template v-if="rule.limits[index]?.calendar?.length">
          <label
            >{{ $t("garage.catalog.months")
            }}<Input v-model.number="choice.override.months" type="number" min="0" max="1200"
          /></label>
          <label
            >{{ $t("garage.catalog.days")
            }}<Input v-model.number="choice.override.days" type="number" min="0" max="36600"
          /></label>
        </template>
        <label v-if="rule.limits[index]?.usage?.length" class="grid gap-1"
          >{{ $t("garage.catalog.usage_amount", { unit: choice.override.unit })
          }}<Input v-model="choice.override.amount" inputmode="decimal"
        /></label>
      </div>
    </fieldset>
  </div>
</template>
