<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { FINISHED_SERVICE_HISTORY_CURSOR } from "~/lib/garage-service";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { Button } from "~/components/ui/button";
  import FitmentReadings from "~/components/Garage/FitmentReadings.vue";
  import InstallationScheduleImpactList from "~/components/Garage/InstallationScheduleImpactList.vue";
  import WheelSpecForm from "~/components/Garage/WheelSpecForm.vue";
  import {
    GarageInstallationActionKind as Change,
    type EntitySummary,
    type GarageWheelLayout,
    type InstallationReadingInput,
    type MeterSummary,
    type WheelFitmentChange,
    type WheelFitmentInput,
    type WheelFitmentView,
    type WheelItemView,
    type WheelPositionView,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    tenant: string;
    hostId: string;
    layout: string;
    today: string;
    distanceUnit: "mi" | "km";
    layouts: GarageWheelLayout[];
    positions: WheelPositionView[];
    selected: string;
    initial?: WheelFitmentChange[];
    rotate?: boolean;
    physicalHost?: WheelItemView | null;
    externalSource?: boolean;
    movingKind?: string;
    originalSlot?: { hostId: string; position: string };
  }>();
  const emit = defineEmits<{ saved: []; cancel: [] }>();
  const { t, locale } = useI18n();
  const { operationLabel } = useServiceOperationLabels();
  const api = useUserApi();
  const { tenant: activeTenant, session, readOnly } = useGarageContext();
  const picked = ref<EntitySummary>();
  const profile = ref<WheelItemView | null>();
  const register = ref(false);
  const query = ref("");
  const candidates = ref<EntitySummary[]>([]);
  const position = ref(props.selected || props.positions[0]?.position || "");
  const at = ref({ date: props.today, time: "", order: 1 });
  const reason = ref("");
  const confirmed = ref(false);
  const error = ref("");
  const loading = ref(false);
  const busy = ref(false);
  const preview = ref<WheelFitmentView>();
  const readings = ref<InstallationReadingInput[]>([]);
  const destinationReadings = ref<InstallationReadingInput[]>([]);
  const distanceMeter = ref<MeterSummary>();
  const odometer = ref("");
  const odometerUnit = ref("mi");
  const sameDay = ref(false);
  const visitOptions = ref<{ id: string; title: string }[]>([]);
  const lineId = ref<string>();
  const observe = ref(false);
  const requestKey = ref(crypto.randomUUID());
  const transfer = computed(() => props.initial?.find(change => change.kind === Change.TransferPart && !change.hostId));
  const conditional = computed(() => !props.initial || !!transfer.value);
  const destination = computed(() => (transfer.value ? picked.value?.id : props.hostId));
  const destinationRows = shallowRef<WheelPositionView[]>([]);
  const destinationProfile = shallowRef<WheelItemView | null>();
  const destinationLoading = ref(false);
  const destinationReady = ref(false);
  const destinationPositions = computed(() => {
    if (!destination.value || destinationProfile.value === undefined) return [];
    if (destinationProfile.value && destinationProfile.value.kind !== "tire_set") {
      const slot = targetSlot(
        props.movingKind,
        destination.value,
        destinationProfile.value,
        "mounted",
        destinationRows.value
      );
      return slot && !isOriginalSlot(slot) ? ["mounted"] : [];
    }
    return destinationRows.value
      .map(row => row.position)
      .filter(position => {
        const slot = targetSlot(
          props.movingKind,
          destination.value!,
          destinationProfile.value,
          position,
          destinationRows.value
        );
        return slot && !isOriginalSlot(slot);
      });
  });

  let mounted = true;
  let selectionRequest = 0;
  onBeforeUnmount(() => {
    mounted = false;
  });

  function stillCurrent(user: string) {
    return mounted && activeTenant.value === props.tenant && session.value === user && !readOnly.value;
  }

  watch(query, async (text, _, cleanup) => {
    candidates.value = [];
    const user = session.value;
    if (!text.trim() || !user || !stillCurrent(user)) return;
    let active = true;
    cleanup(() => {
      active = false;
    });
    try {
      const result = await api.items.getAll({ q: text, pageSize: 25, isLocation: false, live: 1 }, props.tenant);
      if (active && stillCurrent(user) && !result.error) {
        const excluded = transfer.value?.partId ?? props.hostId;
        candidates.value = result.data.items.filter(row => row.quantity === 1 && !row.archived && row.id !== excluded);
      }
    } catch {
      if (active && stillCurrent(user)) error.value = t("garage_wheels.load_error");
    }
  });

  async function select(item: EntitySummary) {
    const user = session.value;
    if (!user || !stillCurrent(user) || busy.value) return;
    const request = ++selectionRequest;
    const current = () => selectionRequest === request && stillCurrent(user);
    picked.value = item;
    register.value = false;
    profile.value = undefined;
    error.value = "";
    loading.value = true;
    try {
      if (transfer.value) {
        destinationRows.value = [];
        destinationProfile.value = undefined;
        destinationReady.value = false;
        destinationReadings.value = [];
        position.value = "";
        const target = await api.garage.wheelItem(props.tenant, item.id);
        if (!current()) return;
        if (target.error || target.fromCache) {
          error.value = t("garage_wheels.load_error");
          return;
        }
        destinationProfile.value = target.data;
      } else {
        const result = await api.garage.wheelItem(props.tenant, item.id);
        if (!current()) return;
        if (result.error) error.value = t("garage_wheels.load_error");
        else profile.value = result.data;
      }
    } catch {
      if (current()) error.value = t("garage_wheels.load_error");
    } finally {
      if (current()) loading.value = false;
    }
  }

  watch(
    [destination, destinationProfile, () => at.value.date, () => at.value.order, activeTenant, session, readOnly],
    async ([id, spec, day, order, , user], _, cleanup) => {
      destinationLoading.value = false;
      destinationReady.value = false;
      destinationRows.value = [];
      if (!transfer.value || !id || spec === undefined || !user || !stillCurrent(user)) return;
      if (!day || !Number.isInteger(order) || order < 1 || order > 1_000_000) return;
      const request = new AbortController();
      cleanup(() => request.abort());
      const current = () =>
        !request.signal.aborted &&
        stillCurrent(user) &&
        id === destination.value &&
        day === at.value.date &&
        order === at.value.order;
      destinationLoading.value = true;
      error.value = "";
      try {
        const result = await api.garage.wheelPositionsAt(props.tenant, id, day, order, request.signal);
        if (!current()) return;
        if (result.error || result.fromCache || result.data.groupId !== props.tenant) {
          error.value = t("garage_wheels.load_error");
          return;
        }
        destinationRows.value = result.data.positions;
        if (!destinationPositions.value.includes(position.value)) position.value = destinationPositions.value[0] ?? "";
        destinationReady.value = true;
      } catch {
        if (current()) error.value = t("garage_wheels.load_error");
      } finally {
        if (current()) destinationLoading.value = false;
      }
    },
    { flush: "sync" }
  );

  watch(
    [activeTenant, session, readOnly],
    async ([group, user, offline], _, cleanup) => {
      distanceMeter.value = undefined;
      if (!group || !user || offline || props.physicalHost) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      try {
        const result = await api.garage.allMeters(group, props.hostId, controller.signal);
        if (!result || controller.signal.aborted || !stillCurrent(user)) return;
        const meters = result.filter(value => value.dimension === "distance" && value.mode === "counter");
        distanceMeter.value = meters.find(value => value.primary) ?? (meters.length === 1 ? meters[0] : undefined);
        if (distanceMeter.value) odometerUnit.value = distanceMeter.value.displayUnit;
      } catch {
        if (!controller.signal.aborted && stillCurrent(user)) error.value = t("garage_wheels.load_error");
      }
    },
    { immediate: true, flush: "sync" }
  );

  watch(
    [() => at.value.date, activeTenant, session, readOnly],
    async ([day, group, user, offline], _, cleanup) => {
      visitOptions.value = [];
      lineId.value = undefined;
      if (!group || !user || offline || !day || props.physicalHost) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      const options: typeof visitOptions.value = [];
      let cursor: string | null | undefined;
      try {
        do {
          const result = await api.garage.serviceHistory(
            group,
            props.hostId,
            {
              limit: 100,
              cursor: cursor ?? undefined,
              historicalCursor: FINISHED_SERVICE_HISTORY_CURSOR,
            },
            controller.signal
          );
          if (controller.signal.aborted || !stillCurrent(user)) return;
          if (result.error || result.data.groupId !== group) {
            error.value = t("garage_wheels.load_error");
            return;
          }
          for (const visit of result.data.visits) {
            const date = String(visit.date).slice(0, 10);
            if (date !== day) continue;
            for (const line of visit.lines) {
              if (
                ["tire_set.changeover", "tire.rotate", "tire.replace", "inner_tube.replace"].includes(line.operationKey)
              ) {
                options.push({ id: line.id, title: `${visit.title} · ${operationLabel(line.definition, line)}` });
              }
            }
          }
          cursor = result.data.visits.some(visit => String(visit.date).slice(0, 10) < day)
            ? undefined
            : result.data.nextVisit;
        } while (cursor);
        visitOptions.value = options;
      } catch {
        if (!controller.signal.aborted && stillCurrent(user)) error.value = t("garage_wheels.load_error");
      }
    },
    { immediate: true, flush: "sync" }
  );

  function isOriginalSlot(slot: { hostId: string; position: string }) {
    return slot.hostId === props.originalSlot?.hostId && slot.position === props.originalSlot.position;
  }

  function targetSlot(
    kind: string | undefined,
    hostId: string,
    host: WheelItemView | null | undefined,
    position: string,
    rows: WheelPositionView[]
  ) {
    if (kind === "tire_set") return host ? undefined : { hostId, position: "" };
    if (
      (host?.kind === "wheel" && (kind === "tire" || kind === "inner_tube")) ||
      (host?.kind === "tire" && kind === "inner_tube")
    ) {
      return { hostId, position: "mounted" };
    }
    if (host && host.kind !== "tire_set") return;
    const corner = rows.find(row => row.position === position);
    if (!corner) return;
    const wheel = corner.mounted.find(item => item.kind === "wheel");
    const tire = corner.mounted.find(item => item.kind === "tire");
    if (kind === "inner_tube") {
      const assembly = tire ?? wheel;
      return assembly && { hostId: assembly.partId, position: "mounted" };
    }
    if (kind === "tire" && wheel) return { hostId: wheel.partId, position: "mounted" };
    if (kind === "tire" || kind === "wheel") return { hostId: corner.setId ?? hostId, position };
  }

  function payload(): WheelFitmentInput | undefined {
    let changes: WheelFitmentChange[];
    if (props.initial) {
      if (transfer.value) {
        if (!destination.value || destinationProfile.value === undefined || !destinationReady.value) return;
        const slot = targetSlot(
          props.movingKind,
          destination.value,
          destinationProfile.value,
          position.value,
          destinationRows.value
        );
        if (!slot || slot.hostId === transfer.value.partId || isOriginalSlot(slot)) return;
        changes = props.initial.map(change => (change === transfer.value ? { ...change, ...slot } : { ...change }));
      } else {
        changes = props.initial.map(change => ({ ...change }));
      }
    } else {
      if (!profile.value) return;
      const slot = targetSlot(profile.value.kind, props.hostId, props.physicalHost, position.value, props.positions);
      if (!slot || slot.hostId === profile.value.itemId) return;
      changes = [
        {
          kind: Change.FitPart,
          partId: profile.value.itemId,
          ...slot,
          observed: observe.value,
          expectedRevision: 0,
          at: { ...at.value },
        },
      ];
    }
    for (const change of changes) {
      change.at = { ...at.value };
      if (change.kind !== Change.RemovePart && !transfer.value) change.fitLineId = lineId.value;
      if (change.kind !== Change.FitPart && !(props.externalSource && change.kind === Change.TransferPart))
        change.removalLineId = lineId.value;
      if (props.physicalHost) continue;
      if (change.kind !== Change.RemovePart && !transfer.value) {
        change.fitOdometerHost = odometer.value ? props.hostId : undefined;
        change.fitReadings = odometer.value ? [] : [...readings.value];
      }
      if (change.kind !== Change.FitPart && !(props.externalSource && change.kind === Change.TransferPart)) {
        change.removalOdometerHost = odometer.value ? props.hostId : undefined;
        change.removalReadings = change.removalOdometerHost ? [] : [...readings.value];
      }
      if (change.kind === Change.TransferPart && transfer.value) change.fitReadings = [...destinationReadings.value];
    }
    const counter = distanceMeter.value;
    const odometers =
      odometer.value && counter
        ? [
            {
              hostId: props.hostId,
              meterId: counter.id,
              confirmSameDay: sameDay.value,
              observation: {
                at: { ...at.value },
                rawValue: inputUsageDecimal(odometer.value, locale.value),
                unit: odometerUnit.value,
              },
            },
          ]
        : [];
    return {
      changes,
      odometers,
      requestKey: requestKey.value,
      reason: reason.value,
      confirmWarnings: confirmed.value,
      rotate: !!props.rotate,
    };
  }

  watch(
    [
      picked,
      profile,
      position,
      at,
      reason,
      readings,
      destinationReadings,
      odometer,
      odometerUnit,
      sameDay,
      lineId,
      observe,
    ],
    () => {
      preview.value = undefined;
      confirmed.value = false;
      requestKey.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );

  async function submit(isPreview: boolean) {
    const user = session.value;
    if (!user || !stillCurrent(user) || busy.value || loading.value || destinationLoading.value) return;
    const key = requestKey.value;
    const current = () => stillCurrent(user) && requestKey.value === key;
    error.value = "";
    busy.value = true;
    try {
      const input = payload();
      if (!input) {
        error.value = t("garage_wheels.choose_component");
        return;
      }
      const result = await api.garage.changeWheelFitment(props.tenant, input, isPreview);
      if (!current()) return;
      if (result.error)
        error.value = result.status === 409 ? t("garage_wheels.conflict") : t("garage_wheels.save_error");
      else if (isPreview) preview.value = result.data;
      else emit("saved");
    } catch {
      if (current()) error.value = t("garage_wheels.save_error");
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <div class="space-y-3 rounded border p-3">
    <div v-if="conditional" class="space-y-2">
      <label class="grid gap-1 text-sm"
        >{{ t(transfer ? "garage_wheels.find_destination" : "garage_wheels.find_component") }}
        <input v-model="query" type="search" :disabled="busy" class="rounded border bg-background p-2" />
      </label>
      <div v-if="candidates.length" class="flex flex-wrap gap-2">
        <Button
          v-for="item in candidates"
          :key="item.id"
          type="button"
          :variant="picked?.id === item.id ? 'default' : 'outline'"
          :disabled="busy"
          @click="select(item)"
          >{{ item.name }}</Button
        >
      </div>
      <p v-if="loading || destinationLoading" role="status">{{ t("global.loading") }}</p>
      <p v-if="picked && transfer" class="text-sm">{{ picked.name }}</p>
      <Button v-if="picked && profile === null && !register" variant="outline" @click="register = true">{{
        t("garage_wheels.register")
      }}</Button>
      <WheelSpecForm
        v-if="picked && register"
        :key="picked.id"
        :tenant="tenant"
        :item-id="picked.id"
        :layouts="layouts"
        :default-layout="layout"
        :today="today"
        :distance-unit="distanceUnit"
        @saved="
          profile = $event;
          register = false;
        "
        @cancel="register = false"
      />
    </div>
    <form v-if="!register" class="space-y-3" @submit.prevent="submit(!preview)">
      <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
        <legend class="mb-2 font-medium">{{ t(rotate ? "garage_wheels.rotate" : "garage_wheels.fitment") }}</legend>
        <label
          v-if="
            (transfer && destinationPositions.length > 0) ||
            (!initial && profile?.kind !== 'tire_set' && positions.length > 0)
          "
          class="grid gap-1 text-sm"
        >
          {{ t("garage_wheels.position_label") }}
          <select v-model="position" class="rounded border bg-background p-2">
            <option
              v-for="option in transfer ? destinationPositions : positions.map(value => value.position)"
              :key="option"
              :value="option"
            >
              {{ t(`garage_wheels.position.${option}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_wheels.date")
          }}<input v-model="at.date" type="date" required :max="today" class="min-w-0 rounded border bg-background p-2"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_wheels.time") }}<input v-model="at.time" type="time" class="rounded border bg-background p-2"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.event_order")
          }}<input
            v-model.number="at.order"
            type="number"
            min="1"
            max="1000000"
            required
            class="rounded border bg-background p-2"
        /></label>
        <label v-if="!initial" class="flex min-h-11 items-center gap-2 text-sm"
          ><input v-model="observe" type="checkbox" />{{ t("garage_wheels.observed") }}</label
        >
        <template v-if="distanceMeter">
          <label class="grid gap-1 text-sm"
            >{{ t("garage_wheels.odometer")
            }}<input v-model.trim="odometer" inputmode="decimal" class="rounded border bg-background p-2"
          /></label>
          <label v-if="odometer" class="grid gap-1 text-sm"
            >{{ t("garage_wheels.unit")
            }}<select v-model="odometerUnit" class="rounded border bg-background p-2">
              <option>mi</option>
              <option>km</option>
            </select></label
          >
          <label v-if="odometer" class="flex min-h-11 items-center gap-2 text-sm"
            ><input v-model="sameDay" type="checkbox" />{{ t("garage_wheels.same_day") }}</label
          >
        </template>
        <FitmentReadings
          v-if="!physicalHost && !odometer"
          v-model="readings"
          :tenant="tenant"
          :host-id="hostId"
          :day="at.date"
          :time="at.time"
          :label="t('garage_wheels.link_readings')"
        />
        <FitmentReadings
          v-if="transfer && destination && destinationProfile !== undefined"
          v-model="destinationReadings"
          :tenant="tenant"
          :host-id="destination"
          :day="at.date"
          :time="at.time"
          :label="t('garage_wheels.destination_readings')"
        />
        <label v-if="visitOptions.length" class="grid gap-1 text-sm"
          >{{ t("garage_wheels.visit") }}
          <select v-model="lineId" class="rounded border bg-background p-2">
            <option :value="undefined">{{ t("garage_wheels.no_visit") }}</option>
            <option v-for="option in visitOptions" :key="option.id" :value="option.id">{{ option.title }}</option>
          </select>
        </label>
        <label class="grid gap-1 text-sm sm:col-span-2"
          >{{ t("garage_wheels.reason")
          }}<input v-model.trim="reason" maxlength="800" class="rounded border bg-background p-2"
        /></label>
      </fieldset>
      <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
      <div v-if="preview" class="space-y-2 rounded border p-2 text-sm" aria-live="polite">
        <h4 class="font-medium">{{ t("garage_wheels.review_fitment") }}</h4>
        <ul class="list-disc ps-5">
          <li v-for="(change, index) in preview.changes" :key="index">
            {{ change.partName }} · {{ change.hostName }}<span v-if="change.roleName"> · {{ change.roleName }}</span> ·
            {{ t(change.end ? "garage_wheels.dismount" : "garage_wheels.mount") }}
          </li>
        </ul>
        <InstallationScheduleImpactList :impact="preview.scheduleImpact" />
        <ul v-if="preview.warnings.length" class="space-y-1">
          <li v-for="warning in preview.warnings" :key="warning">{{ t(`garage_wheels.warnings.${warning}`) }}</li>
        </ul>
        <label v-if="preview.warnings.length" class="flex min-h-11 items-center gap-2"
          ><input v-model="confirmed" type="checkbox" />{{ t("garage_wheels.confirm_warnings") }}</label
        >
      </div>
      <div class="flex flex-wrap gap-2">
        <Button
          type="submit"
          :disabled="
            busy ||
            loading ||
            destinationLoading ||
            (!!transfer && !destinationReady) ||
            (!!preview?.warnings.length && !confirmed)
          "
          >{{ t(preview ? "global.save" : "garage_wheels.preview") }}</Button
        >
        <Button type="button" variant="outline" :disabled="busy" @click="emit('cancel')">{{
          t("global.cancel")
        }}</Button>
      </div>
    </form>
  </div>
</template>
