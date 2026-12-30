<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Input } from "~/components/ui/input";
  import DateTime from "~/components/global/DateTime.vue";
  import type {
    BookingTarget,
    GarageServiceOccurrenceKey,
    GarageServicePlanProgress,
    MaintenanceEntryWithDetails,
    ServiceAppointmentUpdate,
    ServiceAppointmentView,
  } from "~/lib/api/types/data-contracts";
  import MdiCalendarEdit from "~icons/mdi/calendar-edit";
  import MdiCalendarRemove from "~icons/mdi/calendar-remove";
  import { Badge } from "~/components/ui/badge";
  import ShortText from "~/components/Maintenance/ShortText.vue";
  import { dateOrEmpty } from "~/lib/overview/dates";
  import { maintenanceRecordLocation } from "~/lib/garage-schedules";
  import { withReason } from "~/lib/request-error";

  const props = defineProps<{
    itemId: string;
    groupId: string;
    today: string;
    statuses: GarageServicePlanProgress[];
    /** When the schedule with these statuses was requested. */
    statusesReadAt: number;
    /** When the schedule was last requested, also if that failed, and whether it is still on its way. */
    statusesAskedAt: number;
    statusesLoading: boolean;
    projectionLimited: boolean;
    roleNames: Record<string, string>;
    canWrite: boolean;
    /** On the vehicle's Service tab, bookings are started from its menu and past ones are put away. */
    vehicle?: boolean;
    /** The maintenance log this tab shows, and when its load began. Bookings are also in it. */
    log?: { readAt: number; today: string; log: MaintenanceEntryWithDetails[] };
  }>();
  const emit = defineEmits<{
    /** The bookings are newer than the log or the schedule, and do not agree with it. */
    outdated: [what: "log" | "schedule"];
  }>();
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const route = useRoute();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const rows = shallowRef<ServiceAppointmentView[]>([]);
  const bookedTargets = shallowRef<BookingTarget[]>([]);
  const bookingSummaryReady = ref(false);
  const nextCursor = ref<string>();
  const draft = ref<Omit<ServiceAppointmentUpdate, "scheduledDate"> & { scheduledDate: string }>();
  const editId = ref<string>();
  const loading = ref(false);
  const busy = ref(false);
  const error = ref("");
  const loadFailed = ref(false);
  const nameField = ref<InstanceType<typeof Input>>();
  const savedAt = shallowReactive(new Map<string, number>());
  const cancellationKeys = new Map<string, string>();
  let request: AbortController | undefined;

  function key(ref: GarageServiceOccurrenceKey) {
    return [ref.revisionId, ref.anchorId, ref.slot, ref.contextId, ref.phase, ref.session].join("/");
  }

  function recordLocation(kind: "appointment" | "visit", id: string) {
    return maintenanceRecordLocation(props.itemId, kind, id, route);
  }

  const candidates = computed(() =>
    props.statuses.filter(
      status =>
        !status.applicabilityReview &&
        !status.suppression &&
        status.state !== "completed" &&
        status.state !== "cancelled" &&
        status.decision?.kind !== "skip"
    )
  );
  // The log is read again at midnight and on return, but the schedule is not.
  const day = computed(() => props.log?.today || props.today);
  const chosen = computed(() => new Set(draft.value?.targets.map(key)));
  /**
   * Work that is done or not booked any more, and when the bookings said so. It cannot be
   * booked until a schedule that was requested after that offers it.
   */
  const ended = ref(new Map<string, number>());
  const held = computed(() => [...ended.value].filter(([, at]) => at > props.statusesReadAt).map(([id]) => id));
  const occupied = computed(
    () =>
      new Set([
        ...held.value,
        ...bookedTargets.value
          .filter(target => target.appointmentId !== editId.value)
          .map(target => key(target.occurrence)),
        ...rows.value.flatMap(row =>
          row.id !== editId.value && row.state === "pending"
            ? row.targets.filter(target => target.outcome === "pending").map(target => key(target.occurrence))
            : []
        ),
      ])
  );
  const invalidTargets = computed(() =>
    (draft.value?.targets ?? []).filter(
      target =>
        occupied.value.has(key(target)) || !candidates.value.some(status => key(status.occurrence) === key(target))
    )
  );

  // The bookings and the log are separate requests, so an older answer of one can arrive
  // after a newer one of the other. The one that was requested first is asked again where
  // they do not agree, see followLog().
  const readAt = ref(-Infinity);
  const logged = computed(() => new Map(props.log?.log.map(entry => [entry.id, entry])));
  function agrees(row: ServiceAppointmentView) {
    if (!props.log || (savedAt.get(row.id) ?? -Infinity) > props.log.readAt) return true;
    // A completed entry does not name its booking any more.
    const entry = logged.value.get(row.entryId);
    // One that is over must not take the place of a task that the log still has open.
    if (row.state !== "pending") return !entry || !!entry.serviceVisitId;
    return (
      entry?.appointmentId === row.id &&
      !entry.serviceVisitId &&
      entry.name === row.name &&
      entry.description === row.notes &&
      dateOrEmpty(entry.scheduledDate) === dateOrEmpty(row.scheduledDate)
    );
  }
  /**
   * Whether a booking is shown here. Asking the log again can fail, so until then one that
   * was requested later than the log is taken as it is, with its actions. But a booking
   * that is completed in the log cannot be pending. An older one leaves its place to the
   * log's entry.
   */
  function visible(row: ServiceAppointmentView) {
    if (agrees(row)) return true;
    if (readAt.value < (props.log?.readAt ?? 0)) return false;
    return row.state !== "pending" || !logged.value.get(row.entryId)?.serviceVisitId;
  }
  // The next one first, because the others can be put away.
  const pendingRows = computed(() =>
    rows.value
      .filter(row => row.state === "pending" && visible(row))
      .sort((a, b) => String(a.scheduledDate).localeCompare(String(b.scheduledDate)))
  );
  const pastRows = computed(() => rows.value.filter(row => row.state !== "pending" && visible(row)));
  /** Bookings that this panel shows, so that the tab does not repeat them. */
  const shown = computed(() => new Set([...pendingRows.value, ...pastRows.value].map(row => row.id)));
  /** The log or a page that is not read yet can have a booking that this panel does not show. */
  const othersPossible = computed(() => {
    if (!props.vehicle) return false;
    if (!props.log) return !!nextCursor.value;
    return props.log.log.some(
      entry => entry.appointmentId && !entry.serviceVisitId && !shown.value.has(entry.appointmentId)
    );
  });
  /** There is nothing to list, which the panel says once it has read everything. */
  const nothingListed = computed(
    () => !(props.vehicle ? pendingRows : rows).value.length && !othersPossible.value && !draft.value
  );
  // On a vehicle's tab the history stays in view, however much is booked.
  const shownBookings = 1;
  const shownTargets = 3;
  const allPending = ref(false);
  const targetsClosed = (row: ServiceAppointmentView) => !!props.vehicle && row.targets.length > shownTargets;
  function targetsText({ state, targets }: ServiceAppointmentView) {
    const pending = targets.filter(target => target.outcome === "pending");
    const missing = pending.filter(target => !target.available).length;
    return [
      // What was taken off a booking stays in its list, but is not booked any more.
      t("garage.schedules.services_number", (state === "pending" ? pending : targets).length),
      missing && t("garage.appointments.targets_unavailable", missing),
    ]
      .filter(Boolean)
      .join(" · ");
  }
  const groups = computed(() =>
    props.vehicle
      ? [
          { past: false, rows: allPending.value ? pendingRows.value : pendingRows.value.slice(0, shownBookings) },
          { past: true, rows: pastRows.value },
        ]
      : [{ past: false, rows: rows.value }]
  );
  /** On a vehicle's tab nothing booked is said in one line, below the tasks. */
  const empty = computed(() => props.vehicle && nothingListed.value && !error.value && !loadFailed.value);
  const editing = computed(() => !!draft.value && props.canWrite && !!current.value && !props.projectionLimited);
  const bookable = computed(() => new Set(candidates.value.map(status => key(status.occurrence))));
  let followed: typeof props.log;
  const cursors = new Set<string>();
  const relogged = new Set<string>();
  /**
   * Brings the bookings and the log to the same state after one of them was read again. Each
   * step runs once for a log, a page or a revision, so that it ends even if they never agree.
   */
  function followLog() {
    const { log } = props;
    if (!log || loading.value || !current.value) return;
    const listed = new Set(rows.value.map(row => row.id));
    const missing = log.log.some(
      entry => entry.appointmentId && !entry.serviceVisitId && !listed.has(entry.appointmentId)
    );
    const visits = new Set(log.log.map(entry => entry.serviceVisitId));
    const unlike = rows.value.filter(row => !agrees(row) || (row.visitId && !visits.has(row.visitId)));
    // The log does not have the work of a booking, so older bookings are read again even if they look the same.
    if (followed !== log && (missing || readAt.value < log.readAt)) {
      followed = log;
      void load();
      return;
    }
    if (missing && nextCursor.value && !loadFailed.value) {
      void load(nextCursor.value);
      return;
    }
    // The log may be the older one. If not, the new one is newer than these, and they are read again.
    const newer = unlike.map(row => `${row.id}/${row.revision}`).filter(revision => !relogged.has(revision));
    if (newer.length) {
      newer.forEach(revision => relogged.add(revision));
      emit("outdated", "log");
    }
  }
  let answeredAt = -Infinity;
  /**
   * Reads the schedule again if it does not agree with bookings that are newer. One that is
   * on its way can still agree, so it is waited for. An answer of the bookings asks at most
   * once, so that this ends even if they never agree.
   */
  function followSchedule() {
    if (!props.vehicle || !current.value || loading.value || props.statusesLoading) return;
    if (answeredAt <= props.statusesAskedAt) return;
    // What the server calls available is what an up-to-date schedule has as a candidate.
    const differs = rows.value
      .flatMap(row => row.targets)
      .some(target => target.outcome === "pending" && target.available !== bookable.value.has(key(target.occurrence)));
    if (differs || held.value.some(id => bookable.value.has(id))) emit("outdated", "schedule");
  }
  watch(() => props.log, followLog);
  watch(() => props.statusesLoading, followSchedule);

  async function load(cursor?: string) {
    request?.abort();
    if (!current.value) return true;
    const { groupId, itemId } = props;
    const controller = new AbortController();
    request = controller;
    loading.value = true;
    const startedAt = performance.now();
    let repeated = false;
    if (!cursor) bookingSummaryReady.value = false;
    try {
      const result = await garageRequest(
        api.garage.serviceAppointments(groupId, itemId, cursor, controller.signal),
        controller.signal
      );
      if (!current.value || request !== controller || controller.signal.aborted || !result) return true;
      // A response that is cut short is read as an empty object.
      const failed = !!result.error || !Array.isArray(result.data?.items);
      if (!failed) {
        const { items } = result.data;
        answeredAt = performance.now();
        const over = items
          .flatMap(row => row.targets)
          .filter(target => target.outcome === "performed")
          .map(target => key(target.occurrence));
        rows.value = cursor ? [...new Map([...rows.value, ...items].map(row => [row.id, row])).values()] : items;
        if (!cursor) {
          readAt.value = startedAt;
          const before = bookedTargets.value.map(target => key(target.occurrence));
          bookedTargets.value = result.data.bookedTargets ?? [];
          // Work that is not booked any more can be done. Its booking may be on a later page.
          const booked = new Set(bookedTargets.value.map(target => key(target.occurrence)));
          over.push(...before.filter(id => !booked.has(id)));
          bookingSummaryReady.value = true;
        }
        if (props.vehicle) over.forEach(id => ended.value.set(id, answeredAt));
        if (!cursor) cursors.clear();
        // Pages are followed without a click, so a cursor that comes back must end them.
        const next = result.data.nextCursor ?? undefined;
        repeated = !!next && cursors.has(next);
        nextCursor.value = repeated ? undefined : next;
        if (next) cursors.add(next);
      }
      // A later page does not make up for a first page that could not be read again.
      loadFailed.value = failed || repeated || !bookingSummaryReady.value;
      return !loadFailed.value;
    } catch {
      if (current.value && request === controller && !controller.signal.aborted) loadFailed.value = true;
      return false;
    } finally {
      if (!controller.signal.aborted) {
        loading.value = false;
        followLog();
        followSchedule();
      }
    }
  }

  function edit(row?: ServiceAppointmentView) {
    editId.value = row?.id;
    draft.value = {
      name: row?.name ?? "",
      notes: row?.notes ?? "",
      scheduledDate: String(row?.scheduledDate ?? day.value),
      expectedRevision: row?.revision ?? 0,
      requestKey: crypto.randomUUID(),
      targets: row?.targets.filter(target => target.outcome === "pending").map(target => target.occurrence) ?? [],
    };
    error.value = "";
  }

  const canBook = computed(() => props.canWrite && !props.projectionLimited && candidates.value.length > 0);
  const rescheduling = computed(() => !!draft.value && !!editId.value);
  async function book() {
    if (!canBook.value || rescheduling.value) return;
    if (!draft.value) edit();
    await nextTick();
    nameField.value?.element?.focus();
  }
  defineExpose({
    book,
    canBook,
    rescheduling,
    shown,
  });

  function discardDraft() {
    draft.value = undefined;
    editId.value = undefined;
    error.value = "";
  }

  function toggle(occurrence: GarageServiceOccurrenceKey) {
    if (!draft.value) return;
    const id = key(occurrence);
    if (occupied.value.has(id) && !chosen.value.has(id)) return;
    draft.value.targets = chosen.value.has(id)
      ? draft.value.targets.filter(target => key(target) !== id)
      : [...draft.value.targets, occurrence];
  }

  async function save() {
    if (
      !current.value ||
      !props.canWrite ||
      props.projectionLimited ||
      !draft.value ||
      !bookingSummaryReady.value ||
      busy.value ||
      invalidTargets.value.length
    )
      return;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.saveServiceAppointment(props.groupId, props.itemId, editId.value, draft.value);
      if (!current.value) return;
      if (result.error) error.value = withReason(t("garage.appointments.save_error"), result.data);
      else {
        savedAt.set(result.data.id, performance.now());
        rows.value = [result.data, ...rows.value.filter(row => row.id !== result.data.id)];
        // What was just saved is in view, also when another booking is the next one.
        if (pendingRows.value[0]?.id !== result.data.id) allPending.value = true;
        // Its row says what it books now. Work that was taken off here is free, and not done elsewhere.
        bookedTargets.value = bookedTargets.value.filter(target => target.appointmentId !== result.data.id);
        discardDraft();
        await runPageRefresh();
      }
    } finally {
      busy.value = false;
    }
  }

  async function cancel(row: ServiceAppointmentView) {
    if (!current.value || !props.canWrite || busy.value) return;
    const result = await confirm.open({
      title: t("garage.appointments.cancel_booking"),
      message: t("garage.appointments.cancel_confirm"),
      tone: "destructive",
      cancelLabel: t("confirm.keep_appointment"),
    });
    if (result.isCanceled || !current.value || !props.canWrite || busy.value) return;
    busy.value = true;
    error.value = "";
    const command = `${row.id}/${row.revision}`;
    const requestKey = cancellationKeys.get(command) ?? crypto.randomUUID();
    cancellationKeys.set(command, requestKey);
    try {
      const response = await api.garage.cancelServiceAppointment(props.groupId, props.itemId, row.id, {
        expectedRevision: row.revision,
        requestKey,
      });
      if (!current.value) return;
      if (response.error) error.value = withReason(t("garage.appointments.save_error"), response.data);
      else {
        cancellationKeys.delete(command);
        savedAt.set(row.id, performance.now());
        rows.value = rows.value.map(appointment => (appointment.id === row.id ? response.data : appointment));
        bookedTargets.value = bookedTargets.value.filter(target => target.appointmentId !== row.id);
        if (editId.value === row.id) discardDraft();
        await runPageRefresh();
      }
    } finally {
      busy.value = false;
    }
  }

  watch(
    () => draft.value && [draft.value.name, draft.value.notes, draft.value.scheduledDate, draft.value.targets],
    () => {
      if (draft.value && !busy.value) draft.value.requestKey = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
  watch(
    current,
    value => {
      if (!value) {
        request?.abort();
        rows.value = [];
        ended.value.clear();
        bookedTargets.value = [];
        bookingSummaryReady.value = false;
        draft.value = undefined;
        nextCursor.value = undefined;
        loading.value = false;
        loadFailed.value = false;
        error.value = "";
      } else void load();
    },
    { immediate: true }
  );
  onPageRefresh(async () => {
    if (!(await load())) throw new Error(t("garage.appointments.load_error"));
  });
  onScopeDispose(() => request?.abort());
</script>

<template>
  <section class="space-y-3" :class="{ 'border-t pt-4': !empty }" data-testid="service-appointments">
    <div v-if="!empty" class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="font-semibold">{{ t("garage.appointments.title") }}</h3>
      <Button v-if="canBook && !draft && !vehicle" type="button" size="sm" variant="outline" @click="edit()">
        {{ t("garage.appointments.book") }}
      </Button>
    </div>
    <div v-if="error || loadFailed" class="flex flex-wrap items-center gap-2">
      <p role="alert" class="text-sm text-destructive">{{ error || t("garage.appointments.load_error") }}</p>
      <Button v-if="loadFailed" type="button" size="sm" variant="outline" :disabled="loading" @click="load()">
        {{ t("garage.retry") }}
      </Button>
    </div>
    <!-- On a reload it takes no room, or the page would move under a pointer that is pressing a button. -->
    <p
      v-if="loading"
      role="status"
      :class="!nothingListed && (editing || groups.some(group => group.rows.length)) ? 'sr-only' : 'text-sm'"
    >
      {{ t("global.loading") }}
    </p>
    <form v-if="draft && editing" class="space-y-3 rounded-md border p-3" @submit.prevent="save">
      <fieldset :disabled="busy" class="space-y-3">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="grid gap-1 text-sm">
            {{ t("service_log.title") }}<Input ref="nameField" v-model="draft.name" required maxlength="255" />
          </label>
          <label class="grid gap-1 text-sm">
            {{ t("garage.appointments.scheduled_day") }}<Input v-model="draft.scheduledDate" type="date" required />
          </label>
        </div>
        <label class="grid gap-1 text-sm">
          {{ t("service_log.notes") }}
          <textarea v-model="draft.notes" class="form-field min-h-16" maxlength="2500" />
        </label>
        <fieldset class="space-y-2">
          <legend class="text-sm font-medium">
            {{ t("garage.appointments.targets") }}
          </legend>
          <div v-if="invalidTargets.length" class="flex flex-wrap items-center gap-2">
            <p class="text-sm text-muted-foreground">
              {{ t("garage.appointments.stale_targets") }}
            </p>
            <Button type="button" size="sm" variant="outline" @click="invalidTargets.forEach(toggle)">
              {{ t("garage.appointments.remove_unavailable") }}
            </Button>
          </div>
          <label v-for="status in candidates" :key="key(status.occurrence)" class="flex items-start gap-2 text-sm">
            <Checkbox
              class="mt-0.5"
              :disabled="occupied.has(key(status.occurrence)) && !chosen.has(key(status.occurrence))"
              :model-value="chosen.has(key(status.occurrence))"
              @update:model-value="toggle(status.occurrence)"
            />
            <span>
              {{
                [
                  status.ruleName,
                  roleNames[status.target.roleId],
                  status.planName,
                  fmtDateRange(
                    (status.calendar?.due ?? status.window)?.earliest,
                    (status.calendar?.due ?? status.window)?.latest
                  ),
                ]
                  .filter(Boolean)
                  .join(" · ")
              }}
              <span v-if="status.occurrence.session">{{
                t("garage.schedules.session_number", {
                  number: status.occurrence.session,
                })
              }}</span>
              <span v-if="occupied.has(key(status.occurrence))" class="text-muted-foreground">
                · {{ t("garage.appointments.already_booked") }}</span
              >
            </span>
          </label>
        </fieldset>
        <div class="flex flex-wrap gap-2">
          <Button
            type="submit"
            size="sm"
            :disabled="!bookingSummaryReady || !draft.targets.length || !!invalidTargets.length"
          >
            {{ t("garage.appointments.save") }}
          </Button>
          <Button type="button" size="sm" variant="ghost" @click="discardDraft">{{ t("service_log.cancel") }}</Button>
        </div>
      </fieldset>
    </form>
    <p v-if="!loading && !loadFailed && nothingListed" class="text-sm text-muted-foreground">
      {{ t(vehicle ? "garage.appointments.none_pending" : "garage.appointments.empty") }}
    </p>
    <template v-for="group in groups" :key="String(group.past)">
      <component :is="group.past ? 'details' : 'div'" v-if="group.rows.length">
        <summary v-if="group.past" class="cursor-pointer text-sm font-medium">
          {{ t("garage.appointments.past", { count: group.rows.length }) }}
        </summary>
        <ul class="divide-y">
          <li v-for="row in group.rows" :key="row.id" :class="vehicle ? 'space-y-1 py-2' : 'space-y-2 py-3'">
            <!-- Beside the services there is little room, so two of the buttons are icons there. -->
            <div
              class="flex flex-wrap items-center justify-between gap-2"
              :class="{ 'xl:flex-nowrap xl:items-start': vehicle }"
            >
              <div class="min-w-0">
                <p class="break-words font-medium">
                  {{ row.name }}
                  <Badge
                    v-if="vehicle && row.state === 'pending' && dateOrEmpty(row.scheduledDate) < day"
                    variant="destructive"
                    >{{ t("maintenance.urgency.overdue") }}</Badge
                  >
                </p>
                <p class="text-sm text-muted-foreground">
                  <DateTime :date="row.scheduledDate" format="human" datetime-type="date" />
                  · {{ t(`garage.appointments.outcomes.${row.state}`) }}
                </p>
              </div>
              <div v-if="row.state === 'pending' && canWrite" class="flex shrink-0 flex-wrap gap-2 max-sm:shrink">
                <Button v-if="!projectionLimited" variant="outline" as-child size="sm">
                  <NuxtLink :to="recordLocation('appointment', row.id)">
                    {{ t("maintenance.list.complete") }}
                  </NuxtLink>
                </Button>
                <Button
                  v-if="!projectionLimited"
                  type="button"
                  variant="outline"
                  size="sm"
                  :disabled="busy"
                  :aria-label="t('garage.appointments.reschedule')"
                  @click="edit(row)"
                >
                  <MdiCalendarEdit v-if="vehicle" aria-hidden="true" />
                  <span :class="{ 'xl:hidden': vehicle }">{{ t("garage.appointments.reschedule") }}</span>
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  :disabled="busy"
                  :aria-label="t('garage.appointments.cancel_booking')"
                  @click="cancel(row)"
                >
                  <MdiCalendarRemove v-if="vehicle" aria-hidden="true" />
                  <span :class="{ 'xl:hidden': vehicle }">{{ t("garage.appointments.cancel_booking") }}</span>
                </Button>
              </div>
              <Button v-else-if="row.visitId" as-child size="sm" variant="outline">
                <NuxtLink :to="recordLocation('visit', row.visitId)">
                  {{ t("service_log.details") }}
                </NuxtLink>
              </Button>
            </div>
            <ShortText v-if="vehicle && row.notes" :source="row.notes" :label="t('service_log.notes')" />
            <component :is="targetsClosed(row) ? 'details' : 'div'" class="text-sm">
              <summary v-if="targetsClosed(row)" class="cursor-pointer coarse:py-3">{{ targetsText(row) }}</summary>
              <ul class="list-inside list-disc">
                <li v-for="target in row.targets" :key="target.id">
                  {{ [target.name, roleNames[target.target.roleId]].filter(Boolean).join(" · ") }}
                  <span v-if="target.outcome !== 'pending' || !target.available" class="text-muted-foreground">
                    ·
                    {{
                      t(`garage.appointments.outcomes.${target.outcome === "pending" ? "unavailable" : target.outcome}`)
                    }}
                  </span>
                </li>
              </ul>
            </component>
          </li>
        </ul>
        <Button
          v-if="vehicle && !group.past && pendingRows.length > shownBookings"
          type="button"
          variant="outline"
          size="sm"
          :aria-expanded="allPending"
          @click="allPending = !allPending"
          >{{
            allPending
              ? t("garage.appointments.fewer")
              : t("garage.appointments.more", pendingRows.length - shownBookings)
          }}</Button
        >
      </component>
    </template>
    <Button v-if="nextCursor" type="button" variant="outline" size="sm" :disabled="loading" @click="load(nextCursor)">
      {{ t("service_log.more") }}
    </Button>
  </section>
</template>
