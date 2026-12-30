<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import DateTime from "~/components/global/DateTime.vue";
  import type {
    GarageCoverageUpdate,
    GarageCoverageView,
    GarageOwnershipSnapshot,
    MeterList,
    MeterSummary,
    ReadingView,
  } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{ tenant: string; itemId: string; ownership: GarageOwnershipSnapshot }>();
  const emit = defineEmits<{ changed: [] }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const readMeters = useDetailMeters();
  const confirm = useConfirm();
  const { tenant: activeTenant, session, readOnly } = useGarageContext();
  const draft = ref<GarageCoverageUpdate>();
  const recordId = ref<string>();
  const sourceId = ref<string>();
  const meters = shallowRef<MeterList>();
  const metersLoading = ref(false);
  const metersFailed = ref(false);
  const readings = shallowRef<ReadingView[]>([]);
  const readingCursor = ref<string>();
  const readingsLoading = ref(false);
  const readingsFailed = ref(false);
  const readingMeter = shallowRef<MeterSummary>();
  let retryReadingPage = false;
  const enrolling = ref(false);
  const kinds = ["factory", "powertrain", "tire", "extended", "aftermarket", "other"];
  const textFields = [
    { key: "provider", max: 255 },
    { key: "reference", max: 160 },
    { key: "claim_contact", field: "claimContact", max: 500 },
  ] as const;
  const linkedRenewal = computed(() => draft.value?.kind === "legacy");
  const listedMeter = computed(() => meters.value?.meters.find(row => row.id === draft.value?.meterId));
  const selectedMeter = computed(
    () => listedMeter.value ?? (readingMeter.value?.id === draft.value?.meterId ? readingMeter.value : undefined)
  );
  const units = computed(() => {
    const available = meters.value?.units ?? [];
    if (draft.value?.usageSource === "mounted") return available.filter(row => row.dimension === "distance");
    return draft.value?.usageSource === "meter"
      ? available.filter(row => row.dimension === selectedMeter.value?.dimension)
      : available;
  });
  // The item's own warranty is edited with the item. Once it is linked, the list
  // below shows it, with its earlier periods.
  const linkedWarranty = computed(() => props.ownership.warranties.some(row => row.legacyLinked));
  const route = useRoute();
  const editWarranty = computed(() => ({
    path: `/item/${props.itemId}/edit`,
    hash: "#warranty",
    state: { itemReturn: route.fullPath },
  }));
  const renewed = computed(() => new Set(props.ownership.warranties.map(row => row.previousId)));
  const { pending, error, save } = useGarageOwnershipWrite(
    () => props.ownership.canWrite,
    () => {
      closeEditor();
      emit("changed");
    }
  );
  let meterRead: AbortController | undefined;
  let baselineRead: AbortController | undefined;
  let scopeRevision = 0;
  function clearScope() {
    scopeRevision++;
    enrolling.value = false;
    closeEditor();
  }
  onBeforeUnmount(clearScope);
  watch(
    [activeTenant, session, readOnly, () => props.tenant, () => props.itemId, () => props.ownership.canWrite],
    clearScope,
    { flush: "sync" }
  );

  const editorLocked = computed(() => !!draft.value || pending.value || enrolling.value);

  function closeEditor() {
    meterRead?.abort();
    baselineRead?.abort();
    draft.value = undefined;
    error.value = "";
    meters.value = undefined;
    metersLoading.value = false;
    metersFailed.value = false;
    readings.value = [];
    readingCursor.value = undefined;
    readingsLoading.value = false;
    readingsFailed.value = false;
    readingMeter.value = undefined;
  }

  async function loadMeters() {
    if (!draft.value || metersLoading.value) return;
    const { tenant, itemId } = props;
    const prior = meters.value;
    const cursor = prior?.nextCursor;
    if (prior && !cursor) return;
    const ctl = new AbortController();
    meterRead = ctl;
    metersLoading.value = true;
    metersFailed.value = false;
    try {
      const res = await garageRequest(readMeters(tenant, itemId, cursor, ctl.signal), ctl.signal);
      if (!res || tenant !== props.tenant || itemId !== props.itemId) return;
      if (res.error || res.data.groupId !== tenant || res.data.entityId !== itemId) {
        metersFailed.value = true;
        return;
      }
      const page = res.data;
      const existing = new Set(prior?.meters.map(meter => meter.id));
      meters.value = {
        ...page,
        meters: [...(prior?.meters ?? []), ...page.meters.filter(meter => !existing.has(meter.id))],
        nextCursor: page.nextCursor === cursor ? null : page.nextCursor,
      };
    } catch {
      if (!ctl.signal.aborted) metersFailed.value = true;
    } finally {
      if (!ctl.signal.aborted) metersLoading.value = false;
    }
  }

  async function loadReadings(append = false) {
    baselineRead?.abort();
    const { tenant, itemId } = props;
    const form = draft.value;
    const meterId = form?.meterId;
    if (!append) {
      readings.value = [];
      readingCursor.value = undefined;
      readingMeter.value = undefined;
    }
    readingsLoading.value = false;
    readingsFailed.value = false;
    retryReadingPage = append;
    if (!form || !meterId || !form.usageMode || form.usageSource !== "meter") return;
    if (form.usageMode === "absolute" && selectedMeter.value) return;
    const scope = scopeRevision;
    const mode = form.usageMode;
    const ctl = new AbortController();
    baselineRead = ctl;
    const current = () =>
      ctl === baselineRead &&
      !ctl.signal.aborted &&
      scope === scopeRevision &&
      draft.value === form &&
      form.meterId === meterId &&
      form.usageMode === mode;
    readingsLoading.value = true;
    try {
      const cursor = readingCursor.value;
      const res = await garageRequest(api.garage.meterHistory(tenant, itemId, meterId, cursor, ctl.signal), ctl.signal);
      if (!res || !current()) return;
      if (res.error || res.data.groupId !== tenant || res.data.entityId !== itemId || res.data.meter.id !== meterId) {
        readingsFailed.value = true;
      } else {
        readingMeter.value = res.data.meter;
        if (mode === "relative") {
          readings.value = append ? [...readings.value, ...res.data.readings] : res.data.readings;
          readingCursor.value = res.data.nextCursor && res.data.nextCursor !== cursor ? res.data.nextCursor : undefined;
        }
      }
    } catch {
      if (current()) readingsFailed.value = true;
    } finally {
      if (current()) readingsLoading.value = false;
    }
  }

  function begin(row?: GarageCoverageView, renew = false) {
    if (editorLocked.value || !props.ownership.canWrite) return;
    closeEditor();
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
    if (!linkedRenewal.value) void loadMeters();
    void loadReadings();
  }

  function beginWheelAdoption() {
    const source = props.ownership.wheelWarrantySource;
    if (!source || editorLocked.value || !props.ownership.canWrite) return;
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
    void loadReadings();
  }

  function changeMeter() {
    if (!draft.value) return;
    draft.value.usageUnit = selectedMeter.value?.displayUnit ?? "";
    draft.value.baselineReadingId = null;
    void loadReadings();
  }

  function submit() {
    if (!draft.value) return;
    const body = { ...draft.value, usageLimit: inputUsageDecimal(draft.value.usageLimit, locale.value) };
    body.durationMonths = Number(body.durationMonths);
    body.durationDays = Number(body.durationDays);
    if (body.lifetime) {
      body.expiresOn = body.usageSource = "";
      body.durationMonths = body.durationDays = 0;
      body.remind = false;
    }
    if (!body.usageSource) {
      body.usageMode = body.usageUnit = body.usageLimit = "";
      body.meterId = body.baselineReadingId = null;
    } else if (body.usageMode === "absolute") {
      body.baselineReadingId = null;
    }
    if (!body.usageLimit) body.usageInclusive = false;
    const source = sourceId.value;
    void save(signal =>
      source
        ? api.garage.adoptWheelWarranty(props.tenant, props.itemId, { ...body, sourceId: source }, signal)
        : api.garage.saveOwnership(props.tenant, props.itemId, "warranties", recordId.value, body, signal)
    );
  }

  async function enroll() {
    const eligible = () =>
      props.ownership.canWrite && props.ownership.legacy.available && props.ownership.lifecycle === "active";
    if (editorLocked.value || !eligible()) return;
    const scope = scopeRevision;
    const { reviewKey, quiet } = props.ownership.legacy;
    enrolling.value = true;
    try {
      const answer = await confirm.open({
        title: t("garage.ownership.link_legacy"),
        message: t(quiet ? "garage.ownership.legacy_quiet" : "garage.ownership.legacy_explainer"),
        tone: "default",
      });
      if (
        answer.isCanceled ||
        scope !== scopeRevision ||
        !eligible() ||
        draft.value ||
        pending.value ||
        reviewKey !== props.ownership.legacy.reviewKey
      )
        return;
      void save(signal =>
        api.garage.enrollLegacyWarranty(
          props.tenant,
          props.itemId,
          {
            reviewKey,
            requestKey: crypto.randomUUID(),
          },
          signal
        )
      );
    } finally {
      if (scope === scopeRevision) enrolling.value = false;
    }
  }
</script>

<template>
  <div class="space-y-4">
    <section v-if="!linkedWarranty" class="space-y-2 rounded-md border p-3" data-testid="item-warranty">
      <h3 class="font-medium">{{ $t("garage.ownership.coverage_kinds.legacy") }}</h3>
      <p v-if="ownership.legacy.lifetime" class="text-sm">{{ $t("garage.ownership.lifetime") }}</p>
      <p v-else-if="ownership.legacy.expiresOn" class="text-sm">
        {{ $t("garage.ownership.expires_on") }}
        <DateTime :date="ownership.legacy.expiresOn" format="human" datetime-type="date" />
      </p>
      <p v-if="ownership.legacy.notes" class="whitespace-pre-wrap break-words text-sm">{{ ownership.legacy.notes }}</p>
      <p
        v-if="!ownership.legacy.lifetime && !ownership.legacy.expiresOn && !ownership.legacy.notes"
        class="text-sm text-muted-foreground"
      >
        {{ $t("items.not_filled_in") }}
      </p>
      <div class="flex flex-wrap gap-2">
        <Button as-child variant="outline" size="sm">
          <NuxtLink v-write-guard :to="editWarranty">{{ $t("garage.ownership.legacy_edit") }}</NuxtLink>
        </Button>
        <Button
          v-if="ownership.canWrite && ownership.legacy.available && ownership.lifecycle === 'active'"
          type="button"
          variant="outline"
          size="sm"
          :disabled="editorLocked"
          @click="enroll"
        >
          {{ $t("garage.ownership.link_legacy") }}
        </Button>
      </div>
    </section>
    <p class="text-sm text-muted-foreground">{{ $t("garage.ownership.additional_hint") }}</p>
    <div v-if="ownership.canWrite" class="flex flex-wrap gap-2">
      <Button variant="outline" type="button" :disabled="editorLocked" @click="begin()">{{
        $t("garage.ownership.add_warranty")
      }}</Button>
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
      <Button
        v-if="ownership.canWrite"
        type="button"
        variant="outline"
        :disabled="editorLocked"
        @click="beginWheelAdoption"
      >
        {{ $t("garage.ownership.review_wheel_warranty") }}
      </Button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <form v-if="draft" class="space-y-3 rounded-md border p-3" @submit.prevent="submit">
      <p v-if="sourceId" class="text-sm text-muted-foreground">{{ $t("garage.ownership.wheel_adoption_help") }}</p>
      <div v-if="metersFailed" class="flex flex-wrap items-center gap-2">
        <p role="alert" class="text-sm text-destructive">{{ $t("garage.ownership.meters_load_failed") }}</p>
        <Button type="button" size="sm" variant="outline" :disabled="pending" @click="loadMeters">
          {{ $t("components.overview.retry") }}
        </Button>
      </div>
      <fieldset :disabled="pending || !ownership.canWrite" class="grid gap-3 md:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.warranty_name") }}<Input v-model="draft.name" maxlength="255" required
        /></label>
        <label v-if="!linkedRenewal" class="grid gap-1 text-sm">
          {{ $t("garage.ownership.warranty_kind") }}
          <FormSelect
            v-model="draft.kind"
            :disabled="Boolean(sourceId)"
            :options="kinds.map(kind => ({ value: kind, label: $t(`garage.ownership.coverage_kinds.${kind}`) }))"
          />
        </label>
        <label v-if="!linkedRenewal" class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.starts_on") }}<Input v-model="draft.startsOn" type="date"
        /></label>
        <label class="flex items-center gap-2 text-sm"
          ><Checkbox v-model="draft.lifetime" />{{ $t("garage.ownership.lifetime") }}</label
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
              <FormSelect
                v-model="draft.usageSource"
                :options="[
                  { value: '', label: $t('garage.ownership.no_usage_limit') },
                  { value: 'meter', label: $t('garage.ownership.usage_meter') },
                  ...(ownership.mountedDistanceAllowed
                    ? [{ value: 'mounted', label: $t('garage.ownership.usage_mounted') }]
                    : []),
                ]"
                @change="changeSource()"
              />
            </label>
            <template v-if="draft.usageSource">
              <div v-if="draft.usageSource === 'meter'" class="space-y-2">
                <label class="grid gap-1 text-sm">
                  {{ $t("garage.ownership.meter") }}
                  <FormSelect
                    v-model="draft.meterId"
                    :options="[
                      { value: null, label: $t('garage.missing') },
                      ...(draft.meterId && !listedMeter
                        ? [{ value: draft.meterId, label: $t('garage.ownership.current_meter') }]
                        : []),
                      ...(meters?.meters ?? []).map(meter => ({ value: meter.id, label: meter.name })),
                    ]"
                    @change="changeMeter()"
                  />
                </label>
                <Button
                  v-if="meters?.nextCursor && !metersFailed"
                  type="button"
                  size="sm"
                  variant="outline"
                  :disabled="metersLoading"
                  @click="loadMeters"
                >
                  {{ $t("garage.ownership.more_meters") }}
                </Button>
              </div>
              <label v-if="draft.usageSource === 'meter'" class="grid gap-1 text-sm">
                {{ $t("garage.ownership.usage_mode") }}
                <FormSelect
                  v-model="draft.usageMode"
                  :options="[
                    { value: 'relative', label: $t('garage.ownership.usage_relative') },
                    { value: 'absolute', label: $t('garage.ownership.usage_absolute') },
                  ]"
                  @change="loadReadings()"
                />
              </label>
              <label class="grid gap-1 text-sm"
                >{{ $t("garage.ownership.usage_limit")
                }}<Input v-model="draft.usageLimit" inputmode="decimal" maxlength="20" required
              /></label>
              <label class="grid gap-1 text-sm">
                {{ $t("garage.ownership.usage_unit") }}
                <FormSelect
                  v-model="draft.usageUnit"
                  required
                  :options="[
                    ...(draft.usageUnit && !units.some(unit => unit.key === draft?.usageUnit)
                      ? [{ value: draft.usageUnit, label: draft.usageUnit }]
                      : []),
                    ...units.map(unit => ({ value: unit.key, label: unit.key })),
                  ]"
                />
              </label>
              <label
                v-if="draft.usageSource === 'meter' && draft.usageMode === 'relative' && draft.meterId"
                class="grid gap-1 text-sm"
              >
                {{ $t("garage.ownership.baseline") }}
                <FormSelect
                  v-model="draft.baselineReadingId"
                  :options="[
                    { value: null, label: $t('garage.ownership.unknown_baseline') },
                    ...(draft.baselineReadingId && !readings.some(reading => reading.id === draft?.baselineReadingId)
                      ? [{ value: draft.baselineReadingId, label: $t('garage.ownership.current_baseline') }]
                      : []),
                    ...readings.map(reading => ({
                      value: reading.id,
                      label: `${fmtDate(reading.at.date)} · ${reading.rawValue} ${reading.unit}`,
                    })),
                  ]"
                />
                <Button
                  v-if="readingCursor"
                  type="button"
                  size="sm"
                  variant="outline"
                  :disabled="readingsLoading"
                  @click="loadReadings(true)"
                  >{{ $t("garage.ownership.more") }}</Button
                >
              </label>
              <p v-if="readingsLoading" class="text-sm" role="status">{{ $t("global.loading") }}</p>
              <p v-if="readingsFailed" role="alert" class="text-sm text-destructive">
                {{ $t("garage.ownership.load_failed") }}
                <Button type="button" size="sm" variant="ghost" @click="loadReadings(retryReadingPage)">
                  {{ $t("components.overview.retry") }}
                </Button>
              </p>
              <label class="flex items-center gap-2 text-sm"
                ><Checkbox v-model="draft.usageInclusive" />{{ $t("garage.ownership.usage_inclusive") }}</label
              >
            </template>
          </template>
          <label class="flex items-center gap-2 text-sm"
            ><Checkbox v-model="draft.remind" />{{ $t("garage.ownership.send_reminder") }}</label
          >
        </template>
        <label v-for="field in textFields" :key="field.key" class="grid gap-1 text-sm">
          {{ $t(`garage.ownership.${field.key}`) }}
          <Input v-model="draft['field' in field ? field.field : field.key]" :maxlength="field.max" />
        </label>
        <label class="grid gap-1 text-sm md:col-span-2">
          {{ $t("garage.ownership.exclusions") }}
          <textarea v-model="draft.exclusions" maxlength="2500" class="form-field" />
        </label>
        <label class="grid gap-1 text-sm md:col-span-2">
          {{ $t("garage.ownership.notes") }}
          <textarea v-model="draft.notes" :maxlength="linkedRenewal ? 1000 : 2500" class="form-field" />
        </label>
      </fieldset>
      <div class="flex gap-2">
        <Button type="submit" :disabled="pending || !ownership.canWrite">{{ $t("global.save") }}</Button>
        <Button type="button" variant="outline" :disabled="pending" @click="closeEditor">{{
          $t("global.cancel")
        }}</Button>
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
        {{ $t("garage.ownership.measured_through", { date: fmtDate(row.status.measuredThrough) }) }}
      </p>
      <ul v-if="row.status.reasons.length" class="list-inside list-disc text-sm text-muted-foreground">
        <li v-for="reason in row.status.reasons" :key="reason">{{ $t(`garage.ownership.reasons.${reason}`) }}</li>
      </ul>
      <p v-if="row.reminderQuiet" class="text-sm text-muted-foreground">{{ $t("garage.ownership.reminder_quiet") }}</p>
      <p v-else-if="row.reminderDelivered" class="text-sm text-muted-foreground">
        {{ $t("garage.ownership.reminder_delivered") }}
      </p>
      <template v-for="key in ['provider', 'reference', 'claimContact', 'exclusions', 'notes'] as const" :key="key">
        <p v-if="row[key]" class="whitespace-pre-wrap break-words text-sm">{{ row[key] }}</p>
      </template>
      <div v-if="ownership.canWrite" class="flex flex-wrap gap-2">
        <Button v-if="row.legacyLinked" as-child variant="outline" size="sm">
          <NuxtLink v-write-guard :to="editWarranty">{{ $t("garage.ownership.legacy_edit") }}</NuxtLink>
        </Button>
        <Button
          v-else-if="row.kind !== 'legacy'"
          type="button"
          variant="outline"
          size="sm"
          :disabled="editorLocked"
          @click="begin(row)"
          >{{ $t("global.edit") }}</Button
        >
        <Button
          v-if="!renewed.has(row.id)"
          type="button"
          variant="outline"
          size="sm"
          :disabled="editorLocked"
          @click="begin(row, true)"
          >{{ $t("garage.ownership.renew") }}</Button
        >
      </div>
    </article>
  </div>
</template>
