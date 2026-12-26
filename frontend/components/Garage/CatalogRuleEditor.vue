<script setup lang="ts">
  import { Input } from "~/components/ui/input";
  import { catalogLimitLabel, catalogOverride, catalogUsageValue, normalizedCatalogLabel } from "~/lib/garage-catalog";
  import {
    GarageMeterMode,
    type CatalogObservationView,
    type CatalogRule,
    type CatalogSelection,
    type MeterSummary,
    type ScheduleRuleView,
    type ServiceRole,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    rule: CatalogRule;
    meters: MeterSummary[];
    roles: ServiceRole[];
    observations: CatalogObservationView[];
    previous: ScheduleRuleView | undefined;
  }>();

  const draft = defineModel<CatalogSelection>({ required: true });

  const limits = computed(() => props.rule.limits ?? []);
  const hasFirstService = computed(() =>
    limits.value.some(limit => ["initial", "severe_initial"].includes(limit.variant))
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
        normalizedCatalogLabel(obs.make) === normalizedCatalogLabel(component.make) &&
        normalizedCatalogLabel(obs.model) === normalizedCatalogLabel(component.model)
      );
    })
  );

  function resolvedMeter(index: number) {
    const compatible = props.meters.filter(meter => meter.dimension === limits.value[index]?.dimension);
    const selected = draft.value.limits[index]?.meterId;
    if (selected) return compatible.find(meter => meter.id === selected);
    if (compatible.length === 1) return compatible[0];
    const primary = compatible.filter(meter => meter.primary);
    return primary.length === 1 ? primary[0] : undefined;
  }

  const baselineUnits = computed(() =>
    limits.value.map((limit, index) => {
      const meter = resolvedMeter(index);
      if (meter?.mode === GarageMeterMode.Trips) return "";
      return (
        draft.value.limits[index]?.override?.unit ?? catalogUsageValue(limit, meter?.displayUnit ?? "")?.unit ?? ""
      );
    })
  );

  // A verified amount belongs to the unit shown when it was entered.
  watch(baselineUnits, (units, previous) => {
    for (const [index, choice] of draft.value.limits.entries()) {
      if (units[index] !== previous[index] && choice.baselineLifetime) choice.baselineLifetime = "";
    }
  });

  function changeOverride(index: number, enabled: boolean) {
    const choice = draft.value.limits[index];
    const limit = limits.value[index];
    if (!choice || !limit) return;
    const saved = props.previous?.limits.find(line => line.variant === choice.variant);
    if (!enabled) {
      choice.override = undefined;
    } else if (saved) {
      choice.override = {
        months: saved.months ?? 0,
        days: saved.days ?? 0,
        amount: saved.amount ?? "",
        unit: saved.unit ?? "",
      };
    } else {
      choice.override = catalogOverride(limit, resolvedMeter(index)?.displayUnit ?? "");
    }
  }
</script>

<template>
  <div class="grid gap-3 rounded border bg-muted/20 p-3 text-sm">
    <div v-if="rule.applies.component" class="grid gap-2 sm:grid-cols-2">
      <label class="grid gap-1"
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
    <label v-if="!draft.ruleId && hasFirstService" class="grid gap-1"
      >{{ $t("garage.schedules.starting_phase") }}
      <select v-model="draft.baselinePhase" class="h-9 rounded-md border bg-background px-2">
        <option value="">{{ $t("garage.schedules.unknown") }}</option>
        <option value="initial">{{ $t("garage.schedules.variant.initial") }}</option>
        <option value="subsequent">{{ $t("garage.schedules.variant.subsequent") }}</option>
      </select>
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
      <p>{{ catalogLimitLabel(limits[index]!) }}</p>
      <label v-if="limits[index]?.usage?.length && !draft.ruleId" class="grid gap-1"
        >{{ $t("garage.catalog.meter") }}
        <select v-model="choice.meterId" class="h-9 rounded-md border bg-background px-2">
          <option :value="undefined">
            {{ $t("garage.catalog.default_meter") }}
          </option>
          <option
            v-for="meter in meters.filter(meter => meter.dimension === limits[index]?.dimension)"
            :key="meter.id"
            :value="meter.id"
          >
            {{ meter.name }} · {{ meter.displayUnit }}
          </option>
        </select>
      </label>
      <label v-if="!draft.ruleId && baselineUnits[index]" class="grid gap-1"
        >{{ $t("garage.catalog.baseline_amount", { unit: baselineUnits[index] }) }}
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
        <template v-if="limits[index]?.calendar?.length">
          <label
            >{{ $t("garage.catalog.months")
            }}<Input v-model.number="choice.override.months" type="number" min="0" max="1200"
          /></label>
          <label
            >{{ $t("garage.catalog.days")
            }}<Input v-model.number="choice.override.days" type="number" min="0" max="36600"
          /></label>
        </template>
        <label v-if="limits[index]?.usage?.length" class="grid gap-1"
          >{{ $t("garage.catalog.usage_amount", { unit: choice.override.unit })
          }}<Input v-model="choice.override.amount" inputmode="decimal"
        /></label>
      </div>
    </fieldset>
  </div>
</template>
