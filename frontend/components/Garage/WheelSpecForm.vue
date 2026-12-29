<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { parseDateOnly } from "~/lib/datelib/dateOnly";
  import { utf8Length } from "~/lib/utils";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { Button } from "~/components/ui/button";
  import type {
    GarageWheelLayout,
    WheelItemInput,
    WheelItemView,
    WheelStartingDistance,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    tenant: string;
    itemId: string;
    item?: WheelItemView | null;
    layouts: GarageWheelLayout[];
    today: string;
    distanceUnit: "mi" | "km";
    defaultLayout?: string;
  }>();
  const emit = defineEmits<{ saved: [item: WheelItemView]; cancel: [] }>();
  const api = useUserApi();
  const { tenant: activeTenant, session, readOnly } = useGarageContext();
  const { t, locale } = useI18n();
  const kindOptions = ["tire_set", "wheel", "tire", "inner_tube"];
  const constructions = ["radial", "bias", "bias_belted", "other"];
  const fieldNames = ["size", "rearSize", "loadRating", "speedRating", "manufactureCode"] as const;
  const fields = computed(() =>
    fieldNames
      .filter(field => field !== "rearSize" || draft.value.kind === "tire_set")
      .filter(field => !(draft.value.kind === "inner_tube" && ["loadRating", "speedRating"].includes(field)))
  );
  const busy = ref(false);
  const error = ref("");
  const original = props.item;
  const draft = ref<WheelItemInput>({
    kind: original?.kind ?? "tire_set",
    layout: original?.layout || props.defaultLayout || "four",
    positions: original ? [...original.positions] : [],
    size: original?.size ?? "",
    rearSize: original?.rearSize ?? "",
    loadRating: original?.loadRating ?? "",
    speedRating: original?.speedRating ?? "",
    direction: original?.direction ?? "",
    construction: original?.construction ?? "",
    manufactureCode: original?.manufactureCode ?? "",
    manufacturedOn: original?.manufacturedOn ?? "",
    breakInDistance: original?.breakInDistance ?? "",
    breakInUnit: original?.breakInUnit || props.distanceUnit,
    expectedRevision: original?.revision ?? 0,
    requestKey: crypto.randomUUID(),
  });
  const originalPrior: WheelStartingDistance = {
    value: "",
    unit: props.distanceUnit,
    complete: false,
    ...original?.startingDistance,
  };
  const prior = ref<WheelStartingDistance>({ ...originalPrior });
  const coverage = computed(() => props.layouts.find(layout => layout.key === draft.value.layout)?.positions ?? []);

  const positionsByLayout = new Map<string, string[]>();
  watch(
    () => draft.value.layout,
    (layout, previous) => {
      positionsByLayout.set(previous, [...draft.value.positions]);
      draft.value.positions = [...(positionsByLayout.get(layout) ?? [])];
    },
    { flush: "sync" }
  );
  let current = true;
  onBeforeUnmount(() => {
    current = false;
  });

  async function save() {
    const user = session.value;
    if (!user || activeTenant.value !== props.tenant || readOnly.value || busy.value) return;
    error.value = "";
    const payload = { ...draft.value, positions: [...draft.value.positions] };
    for (const field of fieldNames) {
      if (!fields.value.includes(field)) payload[field] = "";
      if (utf8Length(payload[field] ?? "") > 80) {
        error.value = t("garage_wheels.marking_length");
        return;
      }
    }
    if (
      payload.manufacturedOn &&
      (!parseDateOnly(payload.manufacturedOn) ||
        payload.manufacturedOn < "1800-01-01" ||
        payload.manufacturedOn > props.today)
    ) {
      error.value = t("garage_wheels.invalid_manufactured_date");
      return;
    }
    if (payload.kind !== "tire" && payload.kind !== "tire_set") {
      payload.construction = "";
      payload.direction = "";
    }
    if (payload.kind !== "tire_set") {
      payload.layout = "";
      payload.positions = [];
      payload.rearSize = "";
    }
    busy.value = true;
    try {
      payload.breakInDistance = inputUsageDecimal(payload.breakInDistance, locale.value);
      payload.breakInUnit = payload.breakInDistance ? payload.breakInUnit || props.distanceUnit : "";
      const changedPrior =
        prior.value.value !== originalPrior.value ||
        prior.value.unit !== originalPrior.unit ||
        prior.value.complete !== originalPrior.complete;
      if (changedPrior && (prior.value.value || original?.startingDistance)) {
        payload.startingDistance = {
          ...prior.value,
          value: inputUsageDecimal(prior.value.value, locale.value),
          unit: prior.value.value ? prior.value.unit : "",
        };
      }
      const result = await api.garage.saveWheelItem(props.tenant, props.itemId, payload);
      if (!current || activeTenant.value !== props.tenant || session.value !== user || readOnly.value) return;
      if (result.error) {
        error.value = result.status === 409 ? t("garage_wheels.conflict") : t("garage_wheels.save_error");
      } else {
        emit("saved", result.data);
      }
    } catch {
      if (current && activeTenant.value === props.tenant && session.value === user && !readOnly.value) {
        error.value = t("garage_wheels.save_error");
      }
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <form class="space-y-3 rounded border p-3" @submit.prevent="save">
    <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
      <legend class="mb-2 font-medium">{{ t("garage_wheels.specifications") }}</legend>
      <label class="grid gap-1 text-sm">
        {{ t("garage_wheels.item_kind") }}
        <select v-model="draft.kind" :disabled="!!item" class="rounded border bg-background p-2">
          <option v-for="option in kindOptions" :key="option" :value="option">
            {{ t(`garage_wheels.kinds.${option}`) }}
          </option>
        </select>
      </label>
      <label v-if="draft.kind === 'tire_set'" class="grid gap-1 text-sm">
        {{ t("garage.fields.wheelLayout") }}
        <select v-model="draft.layout" class="rounded border bg-background p-2" required>
          <option
            v-for="layout in layouts.filter(value => value.positions.length)"
            :key="layout.key"
            :value="layout.key"
          >
            {{ t(`garage.options.${layout.key}`) }}
          </option>
        </select>
      </label>
      <fieldset v-if="draft.kind === 'tire_set'" class="flex flex-wrap gap-3 text-sm sm:col-span-2">
        <legend>{{ t("garage_wheels.coverage") }}</legend>
        <label v-for="position in coverage" :key="position" class="inline-flex min-h-11 items-center gap-2">
          <input v-model="draft.positions" type="checkbox" :value="position" />
          {{ t(`garage_wheels.position.${position}`) }}
        </label>
      </fieldset>
      <label v-for="field in fields" :key="field" class="grid gap-1 text-sm">
        {{ t(`garage_wheels.fields.${field}`) }}
        <input v-model.trim="draft[field]" class="min-w-0 rounded border bg-background p-2" maxlength="80" />
      </label>
      <label v-if="draft.kind === 'tire' || draft.kind === 'tire_set'" class="grid gap-1 text-sm">
        {{ t("garage_wheels.fields.construction") }}
        <select v-model="draft.construction" class="rounded border bg-background p-2">
          <option value="">{{ t("garage.missing") }}</option>
          <option v-for="option in constructions" :key="option" :value="option">
            {{ t(`garage_wheels.constructions.${option}`) }}
          </option>
        </select>
      </label>
      <label v-if="draft.kind === 'tire' || draft.kind === 'tire_set'" class="grid gap-1 text-sm">
        {{ t("garage_wheels.fields.direction") }}
        <select v-model="draft.direction" class="rounded border bg-background p-2">
          <option value="">{{ t("garage.missing") }}</option>
          <option value="directional">{{ t("garage_wheels.directional") }}</option>
          <option value="non_directional">{{ t("garage_wheels.non_directional") }}</option>
        </select>
      </label>
      <label class="grid gap-1 text-sm">
        {{ t("garage_wheels.fields.manufacturedOn") }}
        <input
          v-model="draft.manufacturedOn"
          type="date"
          min="1800-01-01"
          :max="today"
          class="min-w-0 rounded border bg-background p-2"
        />
      </label>
      <div class="grid grid-cols-[1fr_auto] gap-2 text-sm">
        <label class="grid min-w-0 gap-1">
          {{ t("garage_wheels.fields.breakInDistance") }}
          <input
            v-model.trim="draft.breakInDistance"
            inputmode="decimal"
            class="min-w-0 rounded border bg-background p-2"
          />
        </label>
        <label class="grid gap-1">
          {{ t("garage_wheels.unit") }}
          <select v-model="draft.breakInUnit" class="rounded border bg-background p-2">
            <option value="mi">mi</option>
            <option value="km">km</option>
          </select>
        </label>
      </div>
      <div class="grid grid-cols-[1fr_auto] gap-2 text-sm">
        <label class="grid min-w-0 gap-1">
          {{ t("garage_wheels.starting_distance") }}
          <input v-model.trim="prior.value" inputmode="decimal" class="min-w-0 rounded border bg-background p-2" />
        </label>
        <label class="grid gap-1">
          {{ t("garage_wheels.unit") }}
          <select v-model="prior.unit" class="rounded border bg-background p-2">
            <option>mi</option>
            <option>km</option>
          </select>
        </label>
      </div>
      <label v-if="prior.value" class="flex min-h-11 items-center gap-2 text-sm">
        <input v-model="prior.complete" type="checkbox" />{{ t("garage_wheels.prior_complete") }}
      </label>
    </fieldset>
    <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
    <div class="flex flex-wrap gap-2">
      <Button type="submit" :disabled="busy || readOnly">{{ t("global.save") }}</Button>
      <Button type="button" variant="outline" :disabled="busy" @click="emit('cancel')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
