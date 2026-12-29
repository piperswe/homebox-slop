<script setup lang="ts">
  import { Checkbox } from "~/components/ui/checkbox";
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { Button } from "~/components/ui/button";
  import type { WheelMeasurementInput, WheelMeasurementView } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    itemId: string;
    today: string;
    positions: string[];
    selected: string;
    canWrite: boolean;
  }>();
  const emit = defineEmits<{ changed: []; editing: [active: boolean] }>();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const { t, locale } = useI18n();
  const rows = ref<WheelMeasurementView[]>([]);
  const cursor = ref<string | null>();
  const loading = ref(false);
  const busy = ref(false);
  const error = ref("");
  const draft = ref<WheelMeasurementInput>();
  const recordId = ref<string>();
  const visitOptions = ref<{ id: string; title: string }[]>([]);
  const unitOptions = computed(() =>
    draft.value?.kind === "pressure" ? ["psi", "kPa", "bar"] : ["mm", "in_32", "in"]
  );
  let controller: AbortController | undefined;
  let saveRequest: AbortController | undefined;
  let previousWrite: { fingerprint: string; requestKey: string } | undefined;

  function cancelSave() {
    saveRequest?.abort();
    saveRequest = undefined;
    previousWrite = undefined;
    busy.value = false;
  }

  watch(
    draft,
    value => {
      cancelSave();
      emit("editing", !!value);
    },
    { flush: "sync" }
  );

  function current(group: string, user: string, item: string) {
    return group === tenant.value && user === session.value && item === props.itemId && !readOnly.value;
  }

  async function load(append = false) {
    controller?.abort();
    const next = new AbortController();
    controller = next;
    const [group, user, item] = [tenant.value, session.value, props.itemId];
    if (!group || !user || readOnly.value) return;
    error.value = "";
    loading.value = true;
    const result = await garageRequest(
      api.garage.wheelMeasurements(group, item, append ? cursor.value : null, next.signal),
      next.signal
    );
    if (!result || next.signal.aborted || !current(group, user, item)) return;
    loading.value = false;
    if (result.error) error.value = t("garage_wheels.load_error");
    else {
      rows.value = append ? [...rows.value, ...result.data.measurements] : result.data.measurements;
      cursor.value = result.data.nextCursor;
    }
  }

  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      rows.value = [];
      cursor.value = undefined;
      draft.value = undefined;
      cancelSave();
      error.value = "";
      loading.value = false;
      busy.value = false;
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  onScopeDispose(() => {
    controller?.abort();
    cancelSave();
  });
  onPageRefresh(async () => {
    await load();
    if (error.value) throw new Error(error.value);
  });

  watch(
    [() => draft.value?.at.date, tenant, session, readOnly, () => props.itemId],
    async ([day, group, user, offline, item], _, cleanup) => {
      visitOptions.value = [];
      if (!day || !group || !user || offline) return;
      const request = new AbortController();
      cleanup(() => request.abort());
      let cursor: string | null | undefined;
      do {
        const result = await garageRequest(
          api.garage.serviceHistory(group, item, cursor ? { cursor } : {}, request.signal),
          request.signal
        );
        if (!result || result.error || request.signal.aborted || !current(group, user, item)) return;
        visitOptions.value.push(
          ...result.data.visits.flatMap(visit =>
            String(visit.date).slice(0, 10) === day
              ? visit.lines
                  .filter(line => ["tire.measure", "tire.inspect"].includes(line.operationKey))
                  .map(line => ({ id: line.id, title: visit.title }))
              : []
          )
        );
        cursor = result.data.visits.some(visit => String(visit.date).slice(0, 10) < day)
          ? undefined
          : result.data.nextVisit;
      } while (cursor);
    },
    { flush: "sync" }
  );

  function edit(row?: WheelMeasurementView) {
    error.value = "";
    recordId.value = row?.id;
    const initialPosition = props.positions.includes(props.selected) ? props.selected : (props.positions[0] ?? "");
    draft.value = {
      at: row ? { ...row.at } : { date: props.today, order: 1 },
      kind: row?.kind ?? "pressure",
      value: row?.value ?? "",
      unit: row?.unit ?? "psi",
      basis: row?.basis ?? "cold",
      location: row?.location ?? "",
      position: row?.position ?? initialPosition,
      positionOnly: !!row?.position && !row.tireId,
      tireId: row?.tireId,
      lineId: row?.lineId,
      reason: "",
      requestKey: "",
      expectedRevision: row?.revision ?? 0,
    };
  }

  function changeKind() {
    if (!draft.value) return;
    draft.value.unit = draft.value.kind === "pressure" ? "psi" : "mm";
    draft.value.basis = draft.value.kind === "pressure" ? "cold" : "";
    draft.value.location = "";
  }

  async function save() {
    const [group, user, item] = [tenant.value, session.value, props.itemId];
    if (!group || !user || !draft.value || !props.canWrite || readOnly.value || busy.value) return;
    const record = recordId.value;
    const request = new AbortController();
    saveRequest = request;
    const isCurrent = () => saveRequest === request && !request.signal.aborted && current(group, user, item);
    const payload = {
      ...draft.value,
      at: { ...draft.value.at },
      value: inputUsageDecimal(draft.value.value, locale.value),
    };
    const fingerprint = JSON.stringify([record, payload]);
    if (fingerprint !== previousWrite?.fingerprint) {
      previousWrite = { fingerprint, requestKey: crypto.randomUUID() };
    }
    payload.requestKey = previousWrite.requestKey;
    busy.value = true;
    error.value = "";
    try {
      const result = await garageRequest(
        api.garage.saveWheelMeasurement(group, item, payload, record, request.signal),
        request.signal
      );
      if (!result || !isCurrent()) return;
      if (result.error) {
        error.value = result.status === 409 ? t("garage_wheels.conflict") : t("garage_wheels.save_error");
      } else {
        draft.value = undefined;
        emit("changed");
        await load();
      }
    } catch {
      if (isCurrent()) error.value = t("garage_wheels.save_error");
    } finally {
      if (isCurrent()) busy.value = false;
    }
  }

  function displayDate(day: string | Date) {
    return new Intl.DateTimeFormat(locale.value, { dateStyle: "medium", timeZone: "UTC" }).format(
      new Date(`${String(day).slice(0, 10)}T00:00:00Z`)
    );
  }
</script>

<template>
  <section class="space-y-2">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="font-semibold">{{ t("garage_wheels.measurements") }}</h3>
      <Button v-if="canWrite && !draft" variant="outline" @click="edit()">{{
        t("garage_wheels.add_measurement")
      }}</Button>
    </div>
    <p v-if="loading" role="status">{{ t("global.loading") }}</p>
    <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
    <form v-if="draft" class="space-y-3 rounded border p-3" @submit.prevent="save">
      <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
        <legend class="mb-2 font-medium">
          {{ t(recordId ? "garage_wheels.correct_measurement" : "garage_wheels.add_measurement") }}
        </legend>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_wheels.measurement_kind") }}
          <FormSelect
            v-model="draft.kind"
            :disabled="!!recordId"
            :options="[
              { value: 'pressure', label: t('garage_wheels.pressure') },
              { value: 'tread_depth', label: t('garage_wheels.tread_depth') },
            ]"
            @change="changeKind()"
          />
        </label>
        <label v-if="positions.length" class="grid gap-1 text-sm"
          >{{ t("garage_wheels.position_label") }}
          <FormSelect
            v-model="draft.position"
            :options="positions.map(position => ({ value: position, label: t(`garage_wheels.position.${position}`) }))"
            @change="draft.tireId = undefined"
          />
        </label>
        <label v-if="positions.length" class="flex min-h-11 items-center gap-2 text-sm">
          <Checkbox
            :model-value="draft.positionOnly"
            @update:model-value="
              draft.positionOnly = $event === true;
              draft.tireId = undefined;
            "
          />
          {{ t("garage_wheels.position_only") }}
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_wheels.observed_value") }}
          <input v-model.trim="draft.value" required inputmode="decimal" class="form-field" />
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_wheels.unit") }}
          <FormSelect
            v-model="draft.unit"
            :options="unitOptions.map(unit => ({ value: unit, label: unit === 'in_32' ? '1/32 in' : unit }))"
          />
        </label>
        <label v-if="draft.kind === 'pressure'" class="grid gap-1 text-sm"
          >{{ t("garage_wheels.basis") }}
          <FormSelect
            v-model="draft.basis"
            :options="
              ['cold', 'hot', 'unknown'].map(basis => ({ value: basis, label: t(`garage_wheels.bases.${basis}`) }))
            "
          />
        </label>
        <label v-else class="grid gap-1 text-sm"
          >{{ t("garage_wheels.tread_location") }}
          <FormSelect
            v-model="draft.location"
            :options="[
              { value: '', label: t('garage.missing') },
              ...['inner', 'center', 'outer', 'minimum', 'other'].map(location => ({
                value: location,
                label: t(`garage_wheels.tread_locations.${location}`),
              })),
            ]"
          />
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_wheels.date") }}
          <input
            v-model="draft.at.date"
            type="date"
            :max="today"
            required
            class="form-field"
            @change="
              draft.lineId = undefined;
              draft.tireId = undefined;
            "
          />
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_wheels.time") }}<input v-model="draft.at.time" type="time" class="form-field"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.event_order")
          }}<input v-model.number="draft.at.order" type="number" min="1" max="1000000" required class="form-field"
        /></label>
        <label v-if="visitOptions.length || draft.lineId" class="grid gap-1 text-sm"
          >{{ t("garage_wheels.visit") }}
          <FormSelect
            v-model="draft.lineId"
            :options="[
              { value: undefined, label: t('garage_wheels.no_visit') },
              ...visitOptions.map(option => ({ value: option.id, label: option.title })),
            ]"
          />
        </label>
        <label v-if="recordId" class="grid gap-1 text-sm sm:col-span-2"
          >{{ t("garage_wheels.reason")
          }}<input v-model.trim="draft.reason" required maxlength="1000" class="form-field"
        /></label>
      </fieldset>
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button><Button
          variant="outline"
          type="button"
          @click="draft = undefined"
          >{{ t("global.cancel") }}</Button
        >
      </div>
    </form>
    <p v-if="!loading && !error && !rows.length" class="text-sm text-muted-foreground">
      {{ t("garage_wheels.no_measurements") }}
    </p>
    <div v-if="rows.length" class="overflow-x-auto">
      <table class="w-full text-left text-sm">
        <caption class="sr-only">
          {{
            t("garage_wheels.measurements")
          }}
        </caption>
        <thead>
          <tr class="border-b">
            <th scope="col" class="p-2">{{ t("garage_wheels.date") }}</th>
            <th scope="col" class="p-2">{{ t("garage_wheels.position_label") }}</th>
            <th scope="col" class="p-2">{{ t("garage_wheels.observed_value") }}</th>
            <th scope="col" class="p-2">{{ t("garage_wheels.visit") }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.id" class="border-b last:border-none">
            <td class="p-2">
              <time :datetime="String(row.at.date)">{{ displayDate(row.at.date) }}</time><span v-if="row.at.time">
                {{ row.at.time }}</span
              >
            </td>
            <td class="p-2">
              {{ row.position ? t(`garage_wheels.position.${row.position}`) : t("garage_wheels.off_vehicle") }}
              <NuxtLink v-if="row.tireId" class="block underline" :to="`/item/${row.tireId}`">{{
                t("garage_wheels.tire_record")
              }}</NuxtLink>
            </td>
            <td class="p-2">
              {{ t(`garage_wheels.${row.kind}`) }} · {{ row.value }} {{ row.unit === "in_32" ? "1/32 in" : row.unit
              }}<span v-if="row.basis"> · {{ t(`garage_wheels.bases.${row.basis}`) }}</span
              ><span v-if="row.location"> · {{ t(`garage_wheels.tread_locations.${row.location}`) }}</span>
            </td>
            <td class="p-2">
              <NuxtLink
                v-if="row.visitId"
                class="block underline"
                :to="{ path: `/garage/${row.itemId}`, query: { tab: 'service', visit: row.visitId } }"
                >{{ t("garage_wheels.visit") }}</NuxtLink
              >
              <Button v-if="canWrite && row.itemId === itemId" variant="ghost" size="sm" @click="edit(row)">{{
                t("garage_wheels.correct_measurement")
              }}</Button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <Button v-if="cursor" variant="outline" :disabled="loading" @click="load(true)">{{ t("garage.load_more") }}</Button>
  </section>
</template>
