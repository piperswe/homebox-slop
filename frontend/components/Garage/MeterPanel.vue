<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { refreshGaragePages } from "~/lib/garage-refresh-pages";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import MeterForm from "~/components/Garage/MeterForm.vue";
  import ReadingForm from "~/components/Garage/ReadingForm.vue";
  import {
    GarageLifecycle,
    type MeterList,
    type MeterSummary,
    type ReadingCorrectionPage,
    type ReadingView,
    type UsagePage,
  } from "~/lib/api/types/data-contracts";
  import { usageDecimal, usageForecastDecimal } from "~/lib/garage-usage";
  import { focusForm } from "~/lib/focus-form";

  const props = defineProps<{
    itemId: string;
    vehicleUnit?: string;
    showOffline?: boolean;
    /** The readings are in a list elsewhere on the page. */
    hideReadings?: boolean;
  }>();
  const emit = defineEmits<{ changed: [itemId: string] }>();
  const { t, locale } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const readMeters = useDetailMeters();
  const list = ref<MeterList>();
  const history = ref<UsagePage>();
  const meter = ref("");
  const editMeter = ref<"create" | "edit">();
  const recordReading = ref(false);
  /** Another reading or meter would take the place of the one that is being written. */
  const editing = computed(() => !!editMeter.value || recordReading.value);
  const reading = ref<ReadingView>();
  const auditId = ref<string>();
  const audit = ref<ReadingCorrectionPage>();
  const listError = ref(false);
  const historyError = ref(false);
  const auditError = ref(false);
  const listLoading = ref(false);
  const historyLoading = ref(false);
  const auditLoading = ref(false);
  const heading = useId();
  let listRequest: AbortController | undefined;
  let historyRequest: AbortController | undefined;
  let auditRequest: AbortController | undefined;
  let selectionVersion = 0;
  let listRetry: { cursor?: string | null; select?: string; preserve: boolean; selectionVersion: number } | undefined;
  let historyRetry: { cursor?: string | null; preserve: boolean } | undefined;
  let auditRetry: { id: string; cursor?: string | null } | undefined;

  function compatible(group: string, item: string, user: string, request: AbortController) {
    return (
      !request.signal.aborted &&
      group === tenant.value &&
      item === props.itemId &&
      user === session.value &&
      !readOnly.value
    );
  }

  function cancelAudit() {
    auditRequest?.abort();
    auditId.value = undefined;
    audit.value = undefined;
    auditError.value = false;
    auditLoading.value = false;
    auditRetry = undefined;
  }

  function resetDetails() {
    historyRequest?.abort();
    history.value = undefined;
    historyError.value = false;
    historyLoading.value = false;
    historyRetry = undefined;
    recordReading.value = false;
    reading.value = undefined;
    cancelAudit();
  }

  async function loadList(cursor?: string | null, select?: string, preserve = false) {
    listRequest?.abort();
    const group = tenant.value;
    const user = session.value;
    if (!group || !user || readOnly.value) return;
    const item = props.itemId;
    const request = new AbortController();
    listRequest = request;
    listLoading.value = true;
    listError.value = false;
    listRetry = { cursor, select, preserve, selectionVersion };
    const selectionAtStart = selectionVersion;
    try {
      const load = async (next?: string | null) => {
        const result = await readMeters(group, item, next, request.signal);
        if (!compatible(group, item, user, request)) return;
        if (result.error || result.fromCache || result.data.groupId !== group || result.data.entityId !== item) {
          listError.value = true;
          return;
        }
        return result.data;
      };
      const page =
        preserve && !cursor
          ? await refreshGaragePages(
              load,
              result => result.nextCursor,
              result => result.meters.length,
              (previous, next) => ({ ...next, meters: [...previous.meters, ...next.meters] }),
              list.value?.meters.length ?? 0
            )
          : await load(cursor);
      if (!page || !compatible(group, item, user, request)) return;
      list.value = cursor && list.value ? { ...page, meters: [...list.value.meters, ...page.meters] } : page;
      if (!cursor && selectionAtStart === selectionVersion) {
        const wanted = select || meter.value || undefined;
        meter.value = wanted ?? page.meters.find(entry => entry.primary)?.id ?? page.meters[0]?.id ?? "";
        const status = await loadHistory(undefined, preserve);
        if (status === 404 && wanted && wanted === meter.value && compatible(group, item, user, request)) {
          meter.value = page.meters.find(entry => entry.primary)?.id ?? page.meters[0]?.id ?? "";
          await loadHistory(undefined, preserve);
        }
      }
    } catch {
      if (compatible(group, item, user, request)) listError.value = true;
    } finally {
      if (listRequest === request) listLoading.value = false;
    }
  }

  async function loadHistory(cursor?: string | null, preserve = false) {
    historyRequest?.abort();
    if (!cursor && !preserve) resetDetails();
    const group = tenant.value;
    const user = session.value;
    const id = meter.value;
    if (!group || !user || !id || readOnly.value) return;
    const item = props.itemId;
    const request = new AbortController();
    historyRequest = request;
    historyLoading.value = true;
    historyError.value = false;
    historyRetry = { cursor, preserve };
    try {
      let failedStatus: number | undefined;
      const load = async (next?: string | null) => {
        const result = await api.garage.meterHistory(group, item, id, next, request.signal);
        if (!compatible(group, item, user, request) || id !== meter.value) return;
        if (
          result.error ||
          result.fromCache ||
          result.data.groupId !== group ||
          result.data.entityId !== item ||
          result.data.meter.id !== id
        ) {
          historyError.value = true;
          failedStatus = result.status;
          return;
        }
        return result.data;
      };
      const depth = history.value?.meter.id === id ? history.value.readings.length : 0;
      const page =
        preserve && !cursor
          ? await refreshGaragePages(
              load,
              result => result.nextCursor,
              result => result.readings.length,
              (previous, next) => ({ ...next, readings: [...previous.readings, ...next.readings] }),
              depth
            )
          : await load(cursor);
      if (!page || !compatible(group, item, user, request) || id !== meter.value) return failedStatus;
      history.value =
        cursor && history.value ? { ...page, readings: [...history.value.readings, ...page.readings] } : page;
    } catch {
      if (compatible(group, item, user, request)) historyError.value = true;
    } finally {
      if (historyRequest === request) historyLoading.value = false;
    }
  }

  async function loadAudit(id: string, cursor?: string | null) {
    if (!cursor) cancelAudit();
    auditRequest?.abort();
    const group = tenant.value;
    const user = session.value;
    const meterId = meter.value;
    if (!group || !user || !meterId || readOnly.value) return;
    const item = props.itemId;
    const request = new AbortController();
    auditRequest = request;
    auditId.value = id;
    auditLoading.value = true;
    auditError.value = false;
    auditRetry = { id, cursor };
    try {
      const result = await api.garage.readingCorrections(group, item, meterId, id, cursor, request.signal);
      if (!compatible(group, item, user, request) || meter.value !== meterId || auditId.value !== id) return;
      if (result.error) {
        auditError.value = true;
        return;
      }
      const page = result.data;
      audit.value =
        cursor && audit.value ? { ...page, corrections: [...audit.value.corrections, ...page.corrections] } : page;
    } catch {
      if (compatible(group, item, user, request)) auditError.value = true;
    } finally {
      if (auditRequest === request) auditLoading.value = false;
    }
  }

  function retryList() {
    if (!listRetry) return;
    const { cursor, select, preserve } = listRetry;
    void loadList(cursor, listRetry.selectionVersion === selectionVersion ? select : undefined, preserve);
  }

  function retryHistory() {
    if (historyRetry) void loadHistory(historyRetry.cursor, historyRetry.preserve);
  }

  function retryAudit() {
    if (auditRetry) void loadAudit(auditRetry.id, auditRetry.cursor);
  }

  function selectMeter() {
    selectionVersion++;
    editMeter.value = undefined;
    void loadHistory();
  }

  function meterSaved(saved: MeterSummary) {
    editMeter.value = undefined;
    if (list.value && !list.value.meters.some(entry => entry.id === saved.id)) list.value.meters.push(saved);
    emit("changed", props.itemId);
    void loadList(undefined, saved.id, true);
  }

  function readingSaved() {
    emit("changed", props.itemId);
    void loadHistory();
  }

  const readingForm = ref<InstanceType<typeof ReadingForm>>();
  async function writeReading(entry?: ReadingView) {
    editMeter.value = undefined;
    reading.value = entry;
    recordReading.value = true;
    // The reading can be far down a list, and the form is above it.
    await nextTick();
    focusForm(readingForm.value?.$el);
  }

  let deferredRefresh = false;

  function refresh() {
    deferredRefresh = false;
    listRequest?.abort();
    resetDetails();
    list.value = undefined;
    meter.value = "";
    editMeter.value = undefined;
    listLoading.value = false;
    listError.value = false;
    listRetry = undefined;
    void loadList();
  }

  watch([tenant, session, readOnly, () => props.itemId], refresh, { immediate: true, flush: "sync" });
  async function refreshSnapshots() {
    if (editing.value) {
      deferredRefresh = true;
      return;
    }
    deferredRefresh = false;
    await loadList(undefined, meter.value || undefined, true);
  }
  watch(editing, () => {
    if (deferredRefresh && !editing.value) void refreshSnapshots();
  });
  onPageRefresh(async () => {
    await refreshSnapshots();
    if (listError.value || historyError.value) throw new Error(t("garage.usage.load_failed"));
  });
  onScopeDispose(() => {
    listRequest?.abort();
    historyRequest?.abort();
    auditRequest?.abort();
  });
  const selection = computed(() => {
    const entries = list.value?.meters ?? [];
    const loaded = history.value?.meter;
    if (loaded && !entries.some(entry => entry.id === loaded.id)) return [...entries, loaded];
    return entries;
  });
  const show = computed(
    () =>
      (readOnly.value && props.showOffline) ||
      listError.value ||
      (list.value && (list.value.canWrite || list.value.meters.length))
  );
  const displayUnit = computed(() => (history.value ? t(`garage.usage.units.${history.value.meter.displayUnit}`) : ""));
  function sourceLabel(source: string) {
    return t(`garage.usage.sources.${source}`, source);
  }
  /** Readings of one day have an order. Alone on its day, a reading needs none. */
  const readingsOn = computed(() => {
    const days = new Map<string, number>();
    for (const { at } of history.value?.readings ?? []) days.set(String(at.date), (days.get(String(at.date)) ?? 0) + 1);
    return days;
  });
  defineExpose({
    correct: writeReading,
    canCorrect: computed(() => !!list.value?.canWrite && !editing.value && !readOnly.value),
    panelVisible: show,
    refreshSnapshots,
    history,
    loading: computed(() => listLoading.value || historyLoading.value),
    failed: computed(() => listError.value || historyError.value),
    older: () => history.value?.nextCursor && loadHistory(history.value.nextCursor),
  });
</script>

<template>
  <section v-if="show" class="space-y-4 rounded-lg border bg-card p-4" :aria-labelledby="heading">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 :id="heading" class="text-lg font-semibold">{{ $t("garage.usage.title") }}</h2>
      <Button v-if="list?.canWrite && !editing" variant="outline" @click="editMeter = 'create'">
        {{ $t("garage.usage.add_meter") }}
      </Button>
    </div>
    <p v-if="readOnly" role="status">{{ $t("garage.usage.offline") }}</p>
    <div v-if="!readOnly && listError" role="alert" class="flex flex-wrap items-center gap-2">
      <span>{{ $t("garage.usage.load_failed") }}</span>
      <Button variant="outline" :disabled="listLoading" @click="retryList">{{ $t("garage.retry") }}</Button>
    </div>
    <template v-if="!readOnly && list">
      <p v-if="!list.canWrite && list.meters.length" class="text-sm text-muted-foreground">
        {{ $t("garage.usage.read_only") }}
      </p>
      <p
        v-if="!list.meters.length && !editMeter && list.lifecycle === GarageLifecycle.Active"
        class="text-sm text-muted-foreground"
      >
        {{ $t("garage.usage.empty") }}
      </p>
      <div v-if="selection.length" class="flex flex-wrap items-end gap-2">
        <label class="min-w-0 space-y-1">
          <span class="block text-sm font-medium">{{ $t("garage.usage.meter") }}</span>
          <FormSelect
            v-model="meter"
            :disabled="editing"
            :options="[
              ...(!selection.some(entry => entry.id === meter) ? [{ value: meter, label: $t('global.loading') }] : []),
              ...selection.map(entry => ({ value: entry.id, label: entry.name })),
            ]"
            @change="selectMeter()"
          />
        </label>
        <Button v-if="list.nextCursor" :disabled="listLoading" variant="outline" @click="loadList(list.nextCursor)">
          {{ $t("garage.usage.more_meters") }}
        </Button>
      </div>
      <MeterForm
        v-if="editMeter === 'create' || (editMeter === 'edit' && history)"
        :key="editMeter === 'edit' ? history?.meter.id : 'create'"
        :data="list"
        :meter="editMeter === 'edit' ? history?.meter : undefined"
        :has-readings="editMeter === 'edit' && !!history?.latest"
        :vehicle-unit="vehicleUnit"
        @cancel="editMeter = undefined"
        @saved="meterSaved"
      />
      <p v-if="historyLoading && !history" role="status">{{ $t("global.loading") }}</p>
      <div v-if="historyError" role="alert" class="flex flex-wrap items-center gap-2">
        <span>{{ $t("garage.usage.load_failed") }}</span>
        <Button variant="outline" :disabled="historyLoading" @click="retryHistory">{{ $t("garage.retry") }}</Button>
      </div>
      <template v-if="history">
        <div v-if="list.canWrite && !editing" class="flex flex-wrap gap-2">
          <Button variant="outline" @click="writeReading()">
            {{
              $t(
                history.lifecycle === GarageLifecycle.Active ? "garage.usage.record" : "garage.usage.record_historical"
              )
            }}
          </Button>
          <Button variant="outline" @click="editMeter = 'edit'">{{ $t("garage.usage.edit_meter") }}</Button>
        </div>
        <ReadingForm
          v-if="recordReading && list.canWrite"
          ref="readingForm"
          :key="reading?.id ?? history.meter.id"
          :data="list"
          :history="history"
          :reading="reading"
          @cancel="recordReading = false"
          @saved="readingSaved"
        />
        <dl v-if="history.latest" class="grid gap-3 sm:grid-cols-2">
          <div>
            <dt class="font-medium">{{ $t("garage.usage.latest") }}</dt>
            <dd>
              {{ usageDecimal(history.latest.rawValue, locale) }} {{ $t(`garage.usage.units.${history.latest.unit}`) }}
            </dd>
            <dd class="text-sm text-muted-foreground">
              {{ fmtDate(history.latest.at.date) }} · {{ sourceLabel(history.latest.source) }}
            </dd>
          </div>
          <div>
            <dt class="font-medium">
              {{
                $t(
                  history.latest.lifetime ? "garage.usage.lifetime" : `garage.usage.tracked.${history.meter.dimension}`
                )
              }}
            </dt>
            <dd>{{ usageDecimal(history.latest.known, locale) }} {{ displayUnit }}</dd>
            <dd v-if="!history.latest.lifetime" class="text-sm text-muted-foreground">
              {{ $t("garage.usage.coverage_unknown") }}
            </dd>
            <dd
              v-if="history.lifecycle === GarageLifecycle.Active && history.forecast"
              class="text-sm text-muted-foreground"
            >
              {{
                $t("garage.usage.estimate_today", {
                  value: usageForecastDecimal(history.forecast.estimatedKnown, history.meter.displayUnit, locale),
                  unit: displayUnit,
                  date: fmtDate(history.forecast.asOf),
                })
              }}
              {{
                $t(`garage.usage.basis.${history.forecast.basis}`, {
                  value: usageForecastDecimal(history.forecast.annualUse, history.meter.displayUnit, locale),
                  unit: displayUnit,
                  date: fmtDate(history.forecast.baselineDate),
                })
              }}
            </dd>
          </div>
        </dl>
        <p v-else class="text-sm text-muted-foreground">{{ $t("garage.usage.no_readings") }}</p>
        <p
          v-if="history.lifecycle === GarageLifecycle.Active && history.stale"
          role="status"
          class="rounded-md border p-2"
        >
          {{ $t("garage.usage.stale") }}
        </p>
        <div v-if="history.readings.length && !hideReadings" class="space-y-2">
          <h3 class="font-semibold">{{ $t("garage.usage.history") }}</h3>
          <ol class="divide-y rounded-lg border">
            <li v-for="entry in history.readings" :key="entry.id" class="space-y-2 p-3">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="min-w-0">
                  <p class="break-words font-medium">
                    {{ usageDecimal(entry.display, locale) }} {{ displayUnit }}
                    <span v-if="entry.unit !== history.meter.displayUnit" class="font-normal">
                      ({{ usageDecimal(entry.rawValue, locale) }} {{ $t(`garage.usage.units.${entry.unit}`) }})
                    </span>
                  </p>
                  <p class="text-sm text-muted-foreground">
                    {{ fmtDayTime(entry.at.date, entry.at.time) }}
                    <span v-if="readingsOn.get(String(entry.at.date))! > 1">
                      · {{ $t("garage.usage.sequence", { order: entry.at.order }) }}</span
                    >
                    · {{ sourceLabel(entry.source) }}
                    <span v-if="entry.transition">
                      · {{ $t(`garage.usage.transitions.${entry.transition.kind}`) }}</span
                    >
                  </p>
                  <p v-if="entry.tripStart" class="text-sm text-muted-foreground">
                    {{
                      $t("garage.usage.trip_began", {
                        date: fmtDayTime(entry.tripStart.date, entry.tripStart.time),
                        time: "", // Part of the date. The translations still have a place for it.
                        order: entry.tripStart.order,
                      })
                    }}
                  </p>
                </div>
                <div class="flex flex-wrap gap-2">
                  <Button v-if="list.canWrite && !editing" variant="outline" size="sm" @click="writeReading(entry)">
                    {{ $t("garage.usage.correct") }}
                  </Button>
                  <Button
                    v-if="entry.revision > 1"
                    variant="outline"
                    size="sm"
                    :aria-expanded="auditId === entry.id"
                    @click="auditId === entry.id ? cancelAudit() : loadAudit(entry.id)"
                  >
                    {{ $t("garage.usage.audit") }}
                  </Button>
                </div>
              </div>
              <div v-if="auditId === entry.id" class="space-y-2 rounded-md border p-2">
                <p v-if="auditLoading" role="status">{{ $t("global.loading") }}</p>
                <div v-if="auditError" role="alert" class="flex flex-wrap gap-2">
                  <span>{{ $t("garage.usage.load_failed") }}</span>
                  <Button variant="outline" size="sm" :disabled="auditLoading" @click="retryAudit">{{
                    $t("garage.retry")
                  }}</Button>
                </div>
                <ul v-if="audit" class="space-y-2">
                  <li v-for="correction in audit.corrections" :key="correction.id" class="break-words text-sm">
                    <p class="font-medium">{{ correction.reason }}</p>
                    <p>
                      {{
                        $t("garage.usage.audit_change", {
                          before: `${fmtDate(correction.before.at.date)} · ${usageDecimal(correction.before.rawValue, locale)} ${$t(`garage.usage.units.${correction.before.unit}`)}`,
                          after: `${fmtDate(correction.after.at.date)} · ${usageDecimal(correction.after.rawValue, locale)} ${$t(`garage.usage.units.${correction.after.unit}`)}`,
                        })
                      }}
                    </p>
                    <p class="text-muted-foreground">
                      {{ correction.actor }} ·
                      {{ fmtDate(correction.at, "human", "datetime", list.timeZone) }}
                      <span v-if="correction.historical"> · {{ $t("garage.usage.historical") }}</span>
                    </p>
                  </li>
                </ul>
                <Button
                  v-if="audit?.nextCursor"
                  :disabled="auditLoading"
                  variant="outline"
                  size="sm"
                  @click="loadAudit(entry.id, audit.nextCursor)"
                >
                  {{ $t("garage.usage.more_corrections") }}
                </Button>
              </div>
            </li>
          </ol>
          <Button
            v-if="history.nextCursor"
            :disabled="historyLoading"
            variant="outline"
            @click="loadHistory(history.nextCursor)"
          >
            {{ $t("garage.usage.older") }}
          </Button>
        </div>
      </template>
    </template>
  </section>
</template>
