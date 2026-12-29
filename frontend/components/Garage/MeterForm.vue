<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import {
    GarageDimension,
    GarageMeterMode,
    type MeterList,
    type MeterSummary,
    type MeterUpdate,
  } from "~/lib/api/types/data-contracts";
  import { inputUsageDecimal, usageRequestKey } from "~/lib/garage-usage";

  const props = defineProps<{
    data: MeterList;
    meter?: MeterSummary;
    hasReadings?: boolean;
    vehicleUnit?: string;
  }>();
  const emit = defineEmits<{ cancel: []; saved: [meter: MeterSummary] }>();
  const { t, locale } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const name = ref(props.meter?.name ?? "");
  const dimension = ref(
    props.meter?.dimension ?? (props.vehicleUnit ? GarageDimension.Distance : GarageDimension.Duration)
  );
  const mode = ref(
    props.meter?.mode ?? (props.vehicleUnit === "none" ? GarageMeterMode.Trips : GarageMeterMode.Counter)
  );
  const display = ref(props.meter?.displayUnit ?? (props.vehicleUnit === "none" ? "km" : props.vehicleUnit || "h"));
  const primary = ref(props.meter?.primary ?? ["mi", "km"].includes(props.vehicleUnit ?? ""));
  const priorKnown = ref(props.meter?.priorKnown ?? false);
  const annual = ref(props.meter?.annualUse ?? "");
  const annualChanged = ref(false);
  watch(
    display,
    () => {
      if (!annualChanged.value) return;
      annual.value = "";
      annualChanged.value = false;
    },
    { flush: "sync" }
  );
  const saving = ref(false);
  const error = ref("");
  const units = computed(() => props.data.units.filter(unit => unit.dimension === dimension.value));
  const canBePrimary = computed(
    () => dimension.value === GarageDimension.Distance && mode.value === GarageMeterMode.Counter
  );
  const availablePrimary = computed(
    () => !!props.meter?.primary || (!props.data.hasPrimaryMeter && !props.data.meters.some(meter => meter.primary))
  );
  const controller = new AbortController();
  let pending: { body: string; key: string } | undefined;

  const unitsByDimension = new Map<GarageDimension, string>();
  watch(dimension, (next, previous) => {
    unitsByDimension.set(previous, display.value);
    const preferred = unitsByDimension.get(next) ?? (next === GarageDimension.Distance ? props.vehicleUnit : "");
    display.value = units.value.find(unit => unit.key === preferred)?.key ?? units.value[0]?.key ?? "";
  });
  onScopeDispose(() => controller.abort());

  async function save() {
    const group = tenant.value;
    const user = session.value;
    const item = props.data.entityId;
    if (!user || !group || group !== props.data.groupId || readOnly.value || saving.value) return;
    const settings: Omit<MeterUpdate, "requestKey"> = {
      name: name.value.trim(),
      dimension: dimension.value,
      mode: mode.value,
      displayUnit: display.value,
      primary: canBePrimary.value && availablePrimary.value && primary.value,
      priorKnown: mode.value === GarageMeterMode.Counter && priorKnown.value,
      expectedRevision: props.meter?.revision ?? 0,
      annualUse: annualChanged.value ? inputUsageDecimal(annual.value, locale.value) : undefined,
    };
    const body = JSON.stringify(settings);
    if (body !== pending?.body) pending = { body, key: usageRequestKey() };
    error.value = "";
    saving.value = true;
    try {
      const request = api.garage.saveMeter(
        group,
        item,
        props.meter?.id,
        {
          ...settings,
          requestKey: pending.key,
        },
        controller.signal
      );
      const result = await request;
      if (
        group !== tenant.value ||
        user !== session.value ||
        item !== props.data.entityId ||
        readOnly.value ||
        controller.signal.aborted
      )
        return;
      if (!result.error) {
        emit("saved", result.data);
        return;
      }
      const response = result.data as unknown as { error?: string } | null;
      error.value = response?.error ?? t("garage.usage.save_failed");
    } catch {
      if (!controller.signal.aborted) error.value = t("garage.usage.save_failed");
    } finally {
      saving.value = false;
    }
  }
</script>

<template>
  <form class="space-y-4 rounded-lg border p-4" @submit.prevent="save">
    <h3 class="font-semibold">{{ $t(meter ? "garage.usage.edit_meter" : "garage.usage.add_meter") }}</h3>
    <fieldset :disabled="saving || readOnly" class="space-y-4">
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.name") }}</span>
          <input v-model="name" class="form-field" required maxlength="100" />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.dimension") }}</span>
          <FormSelect
            v-model="dimension"
            :disabled="!!meter"
            :options="
              Object.values(GarageDimension).map(value => ({
                value: value,
                label: $t(`garage.usage.dimensions.${value}`),
              }))
            "
          />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.mode") }}</span>
          <FormSelect
            v-model="mode"
            :disabled="!!meter"
            :options="
              Object.values(GarageMeterMode).map(value => ({ value: value, label: $t(`garage.usage.modes.${value}`) }))
            "
          />
        </label>
        <label class="space-y-1">
          <span class="text-sm font-medium">{{ $t("garage.usage.display_unit") }}</span>
          <FormSelect
            v-model="display"
            :options="units.map(unit => ({ value: unit.key, label: $t(`garage.usage.units.${unit.key}`) }))"
          />
        </label>
        <label v-if="canBePrimary && availablePrimary" class="flex items-center gap-2">
          <Checkbox v-model="primary" />{{ $t("garage.usage.primary") }}
        </label>
        <label v-if="mode === GarageMeterMode.Counter" class="flex items-center gap-2">
          <Checkbox v-model="priorKnown" :disabled="hasReadings" />{{ $t("garage.usage.prior_known") }}
        </label>
        <label class="space-y-1 sm:col-span-2">
          <span class="text-sm font-medium">{{
            $t("garage.usage.annual_override", { unit: $t(`garage.usage.units.${display}`) })
          }}</span>
          <input v-model="annual" class="form-field" inputmode="decimal" maxlength="20" @input="annualChanged = true" />
        </label>
        <p
          v-if="meter?.annualUse && display !== meter.displayUnit && !annualChanged"
          class="text-sm text-muted-foreground sm:col-span-2"
        >
          {{ $t("garage.usage.annual_kept") }}
        </p>
      </div>
      <p v-if="error" role="alert" class="break-words text-sm text-destructive">{{ error }}</p>
      <div class="flex flex-wrap gap-2">
        <Button type="submit">{{ $t("global.save") }}</Button>
        <Button type="button" variant="outline" @click="emit('cancel')">{{ $t("global.cancel") }}</Button>
      </div>
    </fieldset>
  </form>
</template>
