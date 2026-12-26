<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import DateTime from "~/components/global/DateTime.vue";
  import type {
    GarageCoverageUpdate,
    GarageCoverageView,
    GarageOwnershipSnapshot,
    MeterList,
    ReadingView,
  } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{ tenant: string; itemId: string; ownership: GarageOwnershipSnapshot }>();
  const emit = defineEmits<{ changed: [] }>();
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const draft = ref<GarageCoverageUpdate>();
  const recordId = ref<string>();
  const sourceId = ref<string>();
  const meters = shallowRef<MeterList>();
  const readings = shallowRef<ReadingView[]>([]);
  const readingCursor = ref<string>();
  const kinds = ["factory", "powertrain", "tire", "extended", "aftermarket", "other"];
  const textFields = [
    { key: "provider", max: 255 },
    { key: "reference", max: 160 },
    { key: "claim_contact", field: "claimContact", max: 500 },
  ] as const;
  const linkedRenewal = computed(() => draft.value?.kind === "legacy");
  const selectedMeter = computed(() => meters.value?.meters.find(row => row.id === draft.value?.meterId));
  const units = computed(() => {
    const available = meters.value?.units ?? [];
    if (draft.value?.usageSource === "mounted") return available.filter(row => row.dimension === "distance");
    return selectedMeter.value ? available.filter(row => row.dimension === selectedMeter.value?.dimension) : available;
  });
  const renewed = computed(() => new Set(props.ownership.warranties.map(row => row.previousId)));
  const { pending, error, save } = useGarageOwnershipWrite(
    () => props.ownership.canWrite,
    () => {
      draft.value = undefined;
      emit("changed");
    }
  );
  let meterRead: AbortController | undefined;
  let baselineRead: AbortController | undefined;
  onBeforeUnmount(() => {
    meterRead?.abort();
    baselineRead?.abort();
  });

  async function loadMeters() {
    meterRead?.abort();
    const ctl = new AbortController();
    meterRead = ctl;
    try {
      const res = await garageRequest(api.garage.meters(props.tenant, props.itemId, undefined, ctl.signal), ctl.signal);
      if (res && !res.error && res.data.groupId === props.tenant) meters.value = res.data;
    } catch {
      if (!ctl.signal.aborted) error.value = t("garage.ownership.load_failed");
    }
  }

  async function loadReadings(append = false) {
    baselineRead?.abort();
    const meterId = draft.value?.meterId;
    if (!append) {
      readings.value = [];
      readingCursor.value = undefined;
    }
    if (!meterId || draft.value?.usageMode !== "relative") return;
    const ctl = new AbortController();
    baselineRead = ctl;
    try {
      const res = await garageRequest(
        api.garage.meterHistory(props.tenant, props.itemId, meterId, readingCursor.value, ctl.signal),
        ctl.signal
      );
      if (res && !res.error && res.data.groupId === props.tenant && draft.value?.meterId === meterId) {
        readings.value = append ? [...readings.value, ...res.data.readings] : res.data.readings;
        readingCursor.value = res.data.nextCursor ?? undefined;
      }
    } catch {
      if (!ctl.signal.aborted) error.value = t("garage.ownership.load_failed");
    }
  }

  function begin(row?: GarageCoverageView, renew = false) {
    error.value = "";
    recordId.value = renew ? undefined : row?.id;
    sourceId.value = undefined;
    draft.value = {
      name: row?.name ?? "",
      kind: row?.kind ?? "factory",
      startsOn: renew ? "" : (row?.startsOn ?? ""),
      expiresOn: renew ? "" : (row?.expiresOn ?? ""),
      durationMonths: row?.durationMonths ?? 0,
      durationDays: row?.durationDays ?? 0,
      lifetime: renew ? false : (row?.lifetime ?? false),
      usageSource: row?.usageSource ?? "",
      usageMode: row?.usageMode ?? "",
      usageLimit: row?.usageLimit ?? "",
      usageUnit: row?.usageUnit ?? "",
      usageInclusive: row?.usageInclusive ?? false,
      meterId: row?.meterId ?? null,
      baselineReadingId: renew ? null : (row?.baselineReadingId ?? null),
      provider: row?.provider ?? "",
      reference: row?.reference ?? "",
      claimContact: row?.claimContact ?? "",
      exclusions: row?.exclusions ?? "",
      notes: renew ? "" : (row?.notes ?? ""),
      remind: row?.remind ?? false,
      expectedRevision: row?.revision ?? 0,
      previousId: renew ? row?.id : undefined,
      legacyToken: row?.legacyToken ?? "",
      requestKey: crypto.randomUUID(),
    };
    if (!meters.value) void loadMeters();
    void loadReadings();
  }

  function beginWheelAdoption() {
    const source = props.ownership.wheelWarrantySource;
    if (!source) return;
    begin();
    if (!draft.value) return;
    sourceId.value = source.id;
    Object.assign(draft.value, {
      kind: "tire",
      name: t("garage.ownership.earlier_wheel_warranty"),
      durationMonths: source.months,
      usageLimit: source.distance,
      usageUnit: source.unit,
      usageSource: source.distance ? "mounted" : "",
      usageMode: source.distance ? "relative" : "",
      notes: source.notes,
      expectedRevision: source.revision,
    });
  }

  function changeSource() {
    if (!draft.value) return;
    draft.value.meterId = draft.value.baselineReadingId = null;
    draft.value.usageMode = draft.value.usageSource ? "relative" : "";
    draft.value.usageUnit = draft.value.usageSource === "mounted" ? "mi" : "";
    readings.value = [];
  }

  function changeMeter() {
    if (!draft.value) return;
    draft.value.usageUnit = selectedMeter.value?.displayUnit ?? "";
    draft.value.baselineReadingId = null;
    void loadReadings();
  }

  function submit() {
    if (!draft.value) return;
    const body = { ...draft.value };
    if (body.lifetime) {
      body.expiresOn = body.usageSource = "";
      body.durationMonths = body.durationDays = 0;
    }
    if (!body.usageSource) {
      body.usageMode = body.usageUnit = body.usageLimit = "";
      body.meterId = body.baselineReadingId = null;
    } else if (body.usageMode === "absolute") {
      body.baselineReadingId = null;
    }
    const source = sourceId.value;
    void save(signal =>
      source
        ? api.garage.adoptWheelWarranty(props.tenant, props.itemId, { ...body, sourceId: source }, signal)
        : api.garage.saveOwnership(props.tenant, props.itemId, "warranties", recordId.value, body, signal)
    );
  }

  async function enroll() {
    const { reviewKey, quiet } = props.ownership.legacy;
    const answer = await confirm.open({
      message: t(quiet ? "garage.ownership.legacy_quiet" : "garage.ownership.legacy_explainer"),
    });
    if (answer.isCanceled || reviewKey !== props.ownership.legacy.reviewKey) return;
    void save(signal =>
      api.garage.enrollLegacyWarranty(
        props.tenant,
        props.itemId,
        { reviewKey, requestKey: crypto.randomUUID() },
        signal
      )
    );
  }
</script>

<template>
  <div class="space-y-4">
    <div v-if="ownership.canWrite" class="flex flex-wrap gap-2">
      <Button type="button" @click="begin()">{{ $t("garage.ownership.add_warranty") }}</Button>
      <Button
        v-if="ownership.legacy.available && ownership.lifecycle === 'active'"
        type="button"
        variant="outline"
        :disabled="pending"
        @click="enroll"
      >
        {{ $t("garage.ownership.link_legacy") }}
      </Button>
    </div>
    <div v-if="ownership.wheelWarrantySource" class="space-y-2 rounded-md border p-3">
      <h4 class="font-medium">{{ $t("garage.ownership.earlier_wheel_warranty") }}</h4>
      <p v-if="ownership.wheelWarrantySource.distance" class="text-sm">
        {{ ownership.wheelWarrantySource.distance }} {{ ownership.wheelWarrantySource.unit }}
      </p>
      <p v-if="ownership.wheelWarrantySource.months" class="text-sm">
        {{ $t("garage.ownership.recorded_wheel_months", { months: ownership.wheelWarrantySource.months }) }}
      </p>
      <p v-if="ownership.wheelWarrantySource.notes" class="whitespace-pre-wrap break-words text-sm">
        {{ ownership.wheelWarrantySource.notes }}
      </p>
      <Button v-if="ownership.canWrite" type="button" variant="outline" :disabled="pending" @click="beginWheelAdoption">
        {{ $t("garage.ownership.review_wheel_warranty") }}
      </Button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <form v-if="draft" class="space-y-3 rounded-md border p-3" @submit.prevent="submit">
      <p v-if="sourceId" class="text-sm text-muted-foreground">{{ $t("garage.ownership.wheel_adoption_help") }}</p>
      <fieldset :disabled="pending || !ownership.canWrite" class="grid gap-3 md:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.warranty_name") }}<Input v-model="draft.name" maxlength="255" required
        /></label>
        <label v-if="!linkedRenewal" class="grid gap-1 text-sm">
          {{ $t("garage.ownership.warranty_kind") }}
          <select v-model="draft.kind" :disabled="Boolean(sourceId)" class="rounded-md border bg-background p-2">
            <option v-for="kind in kinds" :key="kind" :value="kind">
              {{ $t(`garage.ownership.coverage_kinds.${kind}`) }}
            </option>
          </select>
        </label>
        <label v-if="!linkedRenewal" class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.starts_on") }}<Input v-model="draft.startsOn" type="date"
        /></label>
        <label class="flex items-center gap-2 text-sm"
          ><input v-model="draft.lifetime" type="checkbox" />{{ $t("garage.ownership.lifetime") }}</label
        >
        <template v-if="!draft.lifetime">
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.ownership.expires_on") }}<Input v-model="draft.expiresOn" type="date" :min="draft.startsOn"
          /></label>
          <template v-if="!linkedRenewal">
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.ownership.duration_months")
              }}<Input v-model.number="draft.durationMonths" type="number" min="0" max="1200"
            /></label>
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.ownership.duration_days")
              }}<Input v-model.number="draft.durationDays" type="number" min="0" max="36600"
            /></label>
            <label class="grid gap-1 text-sm">
              {{ $t("garage.ownership.usage_source") }}
              <select v-model="draft.usageSource" class="rounded-md border bg-background p-2" @change="changeSource">
                <option value="">{{ $t("garage.ownership.no_usage_limit") }}</option>
                <option value="meter">{{ $t("garage.ownership.usage_meter") }}</option>
                <option v-if="ownership.mountedDistanceAllowed" value="mounted">
                  {{ $t("garage.ownership.usage_mounted") }}
                </option>
              </select>
            </label>
            <template v-if="draft.usageSource">
              <label v-if="draft.usageSource === 'meter'" class="grid gap-1 text-sm">
                {{ $t("garage.ownership.meter") }}
                <select v-model="draft.meterId" class="rounded-md border bg-background p-2" @change="changeMeter">
                  <option :value="null">{{ $t("garage.missing") }}</option>
                  <option v-for="meter in meters?.meters ?? []" :key="meter.id" :value="meter.id">
                    {{ meter.name }}
                  </option>
                </select>
              </label>
              <label v-if="draft.usageSource === 'meter'" class="grid gap-1 text-sm">
                {{ $t("garage.ownership.usage_mode") }}
                <select v-model="draft.usageMode" class="rounded-md border bg-background p-2" @change="loadReadings()">
                  <option value="relative">{{ $t("garage.ownership.usage_relative") }}</option>
                  <option value="absolute">{{ $t("garage.ownership.usage_absolute") }}</option>
                </select>
              </label>
              <label class="grid gap-1 text-sm"
                >{{ $t("garage.ownership.usage_limit")
                }}<Input v-model="draft.usageLimit" inputmode="decimal" maxlength="20" required
              /></label>
              <label class="grid gap-1 text-sm">
                {{ $t("garage.ownership.usage_unit") }}
                <select v-model="draft.usageUnit" required class="rounded-md border bg-background p-2">
                  <option v-for="unit in units" :key="unit.key" :value="unit.key">{{ unit.key }}</option>
                </select>
              </label>
              <label
                v-if="draft.usageSource === 'meter' && draft.usageMode === 'relative' && draft.meterId"
                class="grid gap-1 text-sm"
              >
                {{ $t("garage.ownership.baseline") }}
                <select v-model="draft.baselineReadingId" class="rounded-md border bg-background p-2">
                  <option :value="null">{{ $t("garage.ownership.unknown_baseline") }}</option>
                  <option v-for="reading in readings" :key="reading.id" :value="reading.id">
                    {{ reading.at.date }} · {{ reading.rawValue }} {{ reading.unit }}
                  </option>
                </select>
                <Button v-if="readingCursor" type="button" size="sm" variant="outline" @click="loadReadings(true)">{{
                  $t("garage.ownership.more")
                }}</Button>
              </label>
              <label class="flex items-center gap-2 text-sm"
                ><input v-model="draft.usageInclusive" type="checkbox" />{{
                  $t("garage.ownership.usage_inclusive")
                }}</label
              >
            </template>
          </template>
          <label class="flex items-center gap-2 text-sm"
            ><input v-model="draft.remind" type="checkbox" />{{ $t("garage.ownership.send_reminder") }}</label
          >
        </template>
        <label v-for="field in textFields" :key="field.key" class="grid gap-1 text-sm">
          {{ $t(`garage.ownership.${field.key}`) }}
          <Input v-model="draft['field' in field ? field.field : field.key]" :maxlength="field.max" />
        </label>
        <label class="grid gap-1 text-sm md:col-span-2">
          {{ $t("garage.ownership.exclusions") }}
          <textarea v-model="draft.exclusions" maxlength="2500" class="rounded-md border bg-background p-2" />
        </label>
        <label class="grid gap-1 text-sm md:col-span-2">
          {{ $t("garage.ownership.notes") }}
          <textarea
            v-model="draft.notes"
            :maxlength="linkedRenewal ? 1000 : 2500"
            class="rounded-md border bg-background p-2"
          />
        </label>
      </fieldset>
      <div class="flex gap-2">
        <Button type="submit" :disabled="pending || !ownership.canWrite">{{ $t("global.save") }}</Button>
        <Button type="button" variant="outline" @click="draft = undefined">{{ $t("global.cancel") }}</Button>
      </div>
    </form>
    <p v-if="!ownership.warranties.length" class="text-sm text-muted-foreground">
      {{ $t("garage.ownership.no_warranties") }}
    </p>
    <article v-for="row in ownership.warranties" :key="row.id" class="space-y-2 rounded-md border p-3">
      <h3 class="break-words font-medium">{{ row.name }}</h3>
      <p class="text-sm">
        {{ $t(`garage.ownership.coverage_kinds.${row.kind}`) }} ·
        {{ $t(`garage.ownership.states.${row.superseded ? "superseded" : row.status.state}`) }}
      </p>
      <p v-if="row.status.expiresOn" class="text-sm">
        {{ $t("garage.ownership.expires_on") }}
        <DateTime :date="row.status.expiresOn" format="human" datetime-type="date" />
      </p>
      <p v-if="row.usageLimit" class="text-sm">
        {{ $t(`garage.ownership.usage_${row.usageSource === "mounted" ? "mounted" : row.usageMode}`) }}
        · {{ row.usageLimit }} {{ row.usageUnit }}
      </p>
      <p v-if="row.status.knownUsage" class="text-sm">
        {{ $t("garage.ownership.known_usage", { value: row.status.knownUsage, unit: row.usageUnit }) }}
      </p>
      <p v-if="row.status.measuredThrough" class="text-sm">
        {{ $t("garage.ownership.measured_through", { date: row.status.measuredThrough }) }}
      </p>
      <ul v-if="row.status.reasons.length" class="list-inside list-disc text-sm text-muted-foreground">
        <li v-for="reason in row.status.reasons" :key="reason">{{ $t(`garage.ownership.reasons.${reason}`) }}</li>
      </ul>
      <p v-if="row.reminderQuiet" class="text-sm text-muted-foreground">{{ $t("garage.ownership.reminder_quiet") }}</p>
      <p v-else-if="row.reminderDelivered" class="text-sm text-muted-foreground">
        {{ $t("garage.ownership.reminder_delivered") }}
      </p>
      <p
        v-for="value in [row.provider, row.reference, row.claimContact, row.exclusions, row.notes].filter(Boolean)"
        :key="value"
        class="whitespace-pre-wrap break-words text-sm"
      >
        {{ value }}
      </p>
      <div v-if="ownership.canWrite" class="flex flex-wrap gap-2">
        <Button v-if="row.legacyLinked" as-child variant="outline" size="sm">
          <NuxtLink :to="`/item/${itemId}/edit`">{{ $t("garage.ownership.legacy_edit") }}</NuxtLink>
        </Button>
        <Button v-else-if="row.kind !== 'legacy'" type="button" variant="outline" size="sm" @click="begin(row)">{{
          $t("global.edit")
        }}</Button>
        <Button v-if="!renewed.has(row.id)" type="button" variant="outline" size="sm" @click="begin(row, true)">{{
          $t("garage.ownership.renew")
        }}</Button>
      </div>
    </article>
  </div>
</template>
