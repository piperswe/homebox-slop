<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import type {
    GarageVehicleCapabilities,
    GarageVehicleDefinitions,
    VehicleDetail,
    VehicleUpdate,
  } from "~/lib/api/types/data-contracts";
  import { vehicleKindName } from "~/lib/garage";
  import { usageRequestKey } from "~/lib/garage-usage";
  import { utf8Length } from "~/lib/utils";

  const props = defineProps<{
    detail: VehicleDetail;
    definitions: GarageVehicleDefinitions;
    embedded?: boolean;
    disabled?: boolean;
  }>();
  const emit = defineEmits<{ saved: [detail: VehicleDetail]; cancel: [] }>();
  const { t, te } = useI18n();
  const api = useUserApi().garage;
  const { tenant, session, readOnly } = useGarageContext();

  const profile = props.detail.profile;
  const kind = profile?.kind || props.definitions.kinds[0]?.key || "";
  const capabilities = profile?.capabilities ?? props.definitions.kinds.find(entry => entry.key === kind)?.defaults;
  const form = reactive<VehicleUpdate>({
    expectedRevision: profile?.revision ?? 0,
    requestKey: "",
    reviewIdentifiers: false,
    capabilities: capabilities ? { ...capabilities } : null,
    kind,
    modelYear: profile?.modelYear ?? null,
    market: profile?.market ?? "",
    generation: profile?.generation ?? "",
    trim: profile?.trim ?? "",
    powertrain: profile?.powertrain ?? "",
    drivetrain: profile?.drivetrain ?? "",
    paintCode: profile?.paintCode ?? "",
    vin: profile?.identifiers?.vin ?? "",
    frameNumber: profile?.identifiers?.frameNumber ?? "",
  });
  const initial = JSON.stringify(form);
  const editingIdentifiers = ref(!props.embedded || !profile);
  const originalIdentifiers = ref({ vin: form.vin, frameNumber: form.frameNumber });
  async function editIdentifiers() {
    if (busy.value || readOnly.value || props.detail.groupId !== tenant.value) return;
    busy.value = true;
    const request = new AbortController();
    controller = request;
    const response = await api.get(props.detail.groupId, props.detail.entityId, true, request.signal).catch(() => null);
    if (controller !== request || request.signal.aborted) return;
    busy.value = false;
    if (
      !response ||
      response.error ||
      response.data.groupId !== tenant.value ||
      response.data.entityId !== props.detail.entityId ||
      !response.data.profile?.identifiers ||
      response.data.profile.revision !== profile?.revision
    ) {
      failure.value = t("garage.conflict");
      return;
    }
    const { vin, frameNumber } = response.data.profile.identifiers;
    originalIdentifiers.value = { vin, frameNumber };
    form.vin = vin;
    form.frameNumber = frameNumber;
    editingIdentifiers.value = true;
  }
  function draft() {
    const changeVin = form.vin !== originalIdentifiers.value.vin;
    const changeFrame = form.frameNumber !== originalIdentifiers.value.frameNumber;
    const vehicle = { ...form, vin: changeVin ? form.vin : "", frameNumber: changeFrame ? form.frameNumber : "" };
    if (profile && JSON.stringify(vehicle) === initial && !changeVin && !changeFrame) return;
    return { vehicle, changeVin, changeFrame };
  }
  function changed() {
    const delta = draft();
    return !!delta && (delta.changeVin || delta.changeFrame || JSON.stringify(delta.vehicle) !== initial);
  }
  defineExpose({ draft, changed });
  const options = props.definitions.options;
  const descriptionFields = ["market", "generation", "trim", "powertrain", "drivetrain", "paintCode"] as const;
  const capabilityFields: {
    key: keyof Pick<
      GarageVehicleCapabilities,
      "identifierFormat" | "wheelLayout" | "propulsion" | "finalDrive" | "suspension" | "battery" | "distanceUnit"
    >;
    values: string[];
  }[] = [
    { key: "identifierFormat", values: options.identifierFormats },
    { key: "wheelLayout", values: options.wheelLayouts.map(layout => layout.key) },
    { key: "propulsion", values: options.propulsions },
    { key: "finalDrive", values: options.finalDrives },
    { key: "suspension", values: options.suspensions },
    { key: "battery", values: options.batteries },
    { key: "distanceUnit", values: options.distanceUnits },
  ];
  const serial = props.detail.itemSerial;
  const showVIN = computed(() => form.capabilities?.identifierFormat === "vin" || !!form.vin);
  const showFrame = computed(() => form.capabilities?.identifierFormat === "frame" || !!form.frameNumber);
  const wheelPositions = computed(
    () => options.wheelLayouts.find(layout => layout.key === form.capabilities?.wheelLayout)?.positions ?? []
  );
  const warnings = ref<string[]>([]);
  const busy = ref(false);
  const failure = ref("");
  let lastRequest = "";
  let requestKey = "";
  let sentKey = "";
  let controller: AbortController | undefined;

  function resetRequest() {
    controller?.abort();
    controller = undefined;
    busy.value = false;
    failure.value = "";
    warnings.value = [];
    lastRequest = "";
    requestKey = "";
    sentKey = "";
  }

  watch([tenant, session, readOnly, () => props.detail.entityId, () => props.detail.canWrite], resetRequest, {
    flush: "sync",
  });
  onScopeDispose(resetRequest);

  const invalidDescriptions = computed(() => descriptionFields.filter(field => utf8Length(form[field].trim()) > 64));
  const invalidVIN = computed(() => utf8Length(form.vin.trim()) > 255);
  const invalidFrame = computed(() => utf8Length(form.frameNumber.trim()) > 255);
  watch(form, () => {
    warnings.value = [];
    failure.value = "";
  });

  function applyDefaults() {
    const definition = props.definitions.kinds.find(entry => entry.key === form.kind);
    if (definition) form.capabilities = { ...definition.defaults };
  }

  function copySerial() {
    if (!serial) return;
    if (form.capabilities?.identifierFormat === "frame") form.frameNumber = serial;
    else if (showVIN.value) form.vin = serial;
    else if (showFrame.value) form.frameNumber = serial;
  }

  async function submit() {
    const { groupId, entityId } = props.detail;
    const owner = session.value;
    if (groupId !== tenant.value || !owner || !props.detail.canWrite || readOnly.value || busy.value) return;
    if (invalidDescriptions.value.length || invalidVIN.value || invalidFrame.value) {
      failure.value = t("garage.save_error");
      return;
    }

    const request = new AbortController();
    controller = request;
    const current = () =>
      controller === request &&
      !request.signal.aborted &&
      session.value === owner &&
      tenant.value === groupId &&
      props.detail.entityId === entityId &&
      props.detail.canWrite &&
      !readOnly.value;
    const reviewed = warnings.value.length > 0;
    const payload = {
      ...form,
      modelYear: Number(form.modelYear) || null,
      reviewIdentifiers: reviewed,
      vin: form.vin.trim(),
      frameNumber: form.frameNumber.trim(),
    };
    for (const field of descriptionFields) payload[field] = form[field].trim();
    const key = JSON.stringify(payload);
    if (key !== lastRequest) {
      lastRequest = key;
      requestKey = usageRequestKey();
      sentKey = "";
    }
    payload.requestKey = requestKey;
    busy.value = true;
    failure.value = "";
    try {
      if (!reviewed && sentKey !== requestKey) {
        const preview = await garageRequest(api.preview(groupId, entityId, payload, request.signal), request.signal);
        if (!preview || !current()) return;
        if (preview.error) {
          failure.value = t(preview.status === 409 ? "garage.conflict" : "garage.save_error");
          return;
        }
        if (preview.data.warnings.length > 0) {
          warnings.value = preview.data.warnings;
          return;
        }
      }
      sentKey = requestKey;
      const result = await garageRequest(api.save(groupId, entityId, payload, request.signal), request.signal);
      if (!result || !current()) return;
      if (result.error) {
        if (result.status >= 400 && result.status < 500 && result.status !== 408) {
          sentKey = "";
          warnings.value = [];
        }
        failure.value = t(result.status === 409 ? "garage.conflict" : "garage.save_error");
        return;
      }
      emit("saved", result.data);
    } catch {
      if (current()) failure.value = t("garage.save_error");
    } finally {
      if (current()) busy.value = false;
    }
  }
</script>

<template>
  <component
    :is="embedded ? 'section' : 'form'"
    class="space-y-4 rounded-lg border bg-card p-4 sm:p-5"
    @submit.prevent="!embedded && submit()"
  >
    <h2 class="text-lg font-semibold">{{ $t(profile ? "garage.edit" : "garage.enable_vehicle") }}</h2>
    <fieldset :disabled="busy || readOnly || disabled" class="space-y-4">
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block space-y-1 text-sm font-medium">
          <span>{{ $t("garage.kind") }}</span>
          <select
            v-model="form.kind"
            required
            class="h-10 w-full rounded-md border border-input bg-background px-3"
            @change="applyDefaults"
          >
            <option v-for="entry in definitions.kinds" :key="entry.key" :value="entry.key">
              {{ vehicleKindName(definitions.kinds, entry.key, t, te) }}
            </option>
          </select>
        </label>
        <label class="block space-y-1 text-sm font-medium">
          <span>{{ $t("garage.fields.modelYear") }}</span>
          <Input
            :model-value="form.modelYear ?? undefined"
            type="number"
            inputmode="numeric"
            min="1800"
            max="2200"
            step="1"
            @update:model-value="form.modelYear = Number($event) || null"
          />
        </label>
        <label v-for="field in descriptionFields" :key="field" class="block space-y-1 text-sm font-medium">
          <span>{{ $t(`garage.fields.${field}`) }}</span>
          <Input v-model="form[field]" :aria-invalid="invalidDescriptions.includes(field)" />
          <span v-if="invalidDescriptions.includes(field)" class="block text-xs text-destructive">
            {{ $t("components.form.too_long_bytes", { max: 64 }) }}
          </span>
        </label>
      </div>
      <details v-if="form.capabilities" class="rounded-md border p-3">
        <summary class="cursor-pointer font-medium">{{ $t("garage.configuration") }}</summary>
        <div class="mt-3 grid gap-3 sm:grid-cols-2">
          <label v-for="field in capabilityFields" :key="field.key" class="block space-y-1 text-sm font-medium">
            <span>{{ $t(`garage.fields.${field.key}`) }}</span>
            <select
              v-model="form.capabilities[field.key]"
              class="h-10 w-full rounded-md border border-input bg-background px-3"
            >
              <option v-for="value in field.values" :key="value" :value="value">
                {{ $t(`garage.options.${value}`, value) }}
              </option>
            </select>
          </label>
          <p v-if="wheelPositions.length" class="text-sm text-muted-foreground sm:col-span-2">
            {{
              $t("garage.wheel_positions", {
                positions: wheelPositions.map(position => $t(`garage.options.${position}`, position)).join(", "),
              })
            }}
          </p>
          <label class="flex min-h-10 items-center gap-2 text-sm font-medium">
            <input v-model="form.capabilities.registration" type="checkbox" />
            {{ $t("garage.fields.registration") }}
          </label>
          <label class="flex min-h-10 items-center gap-2 text-sm font-medium">
            <input v-model="form.capabilities.ridingHours" type="checkbox" />
            {{ $t("garage.fields.ridingHours") }}
          </label>
        </div>
      </details>
      <Button v-if="!editingIdentifiers" type="button" variant="outline" @click="editIdentifiers">{{
        t("detail_tabs.edit_identifiers")
      }}</Button>
      <div v-else-if="showVIN || showFrame" class="space-y-2">
        <label v-if="showVIN" class="block space-y-1 text-sm font-medium">
          <span>{{ $t("garage.fields.vin") }}</span>
          <Input v-model="form.vin" :aria-invalid="invalidVIN" autocomplete="off" spellcheck="false" />
          <span v-if="invalidVIN" class="block text-xs text-destructive">
            {{ $t("components.form.too_long_bytes", { max: 255 }) }}
          </span>
        </label>
        <label v-if="showFrame" class="block space-y-1 text-sm font-medium">
          <span>{{ $t("garage.fields.frameNumber") }}</span>
          <Input v-model="form.frameNumber" :aria-invalid="invalidFrame" autocomplete="off" spellcheck="false" />
          <span v-if="invalidFrame" class="block text-xs text-destructive">
            {{ $t("components.form.too_long_bytes", { max: 255 }) }}
          </span>
        </label>
        <Button v-if="serial" type="button" variant="outline" @click="copySerial">{{
          $t("garage.copy_serial", { serial })
        }}</Button>
      </div>
      <ul v-if="warnings.length" role="alert" class="list-disc space-y-1 rounded-md border bg-muted p-3 pl-7 text-sm">
        <li v-for="warning in warnings" :key="warning">{{ $t(`garage.warnings.${warning}`) }}</li>
      </ul>
      <p v-if="failure" role="alert">{{ failure }}</p>
      <div v-if="!embedded" class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="!form.kind">{{
          $t(warnings.length ? "garage.confirm_save" : "garage.save")
        }}</Button>
        <Button type="button" variant="outline" @click="emit('cancel')">{{ $t("global.cancel") }}</Button>
      </div>
    </fieldset>
  </component>
</template>
