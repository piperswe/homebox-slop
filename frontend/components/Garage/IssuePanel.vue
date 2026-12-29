<script setup lang="ts">
  import { refreshGaragePages } from "~/lib/garage-refresh-pages";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import IssueEvidencePicker from "~/components/Garage/IssueEvidencePicker.vue";
  import WorkDocumentLinks from "~/components/Garage/WorkDocumentLinks.vue";
  import {
    GarageIssueState,
    type CustomerIssueEvidence,
    type IssueDetail,
    type IssueEdit,
    type IssueFollowupInput,
    type IssueFollowupView,
    type IssueObservationInput,
    type IssuePage,
    type IssueTimelineCursor,
    type ItemAttachment,
    type MeterSummary,
    type ReadingView,
    type ServiceVisit,
  } from "~/lib/api/types/data-contracts";
  import { usageDate } from "~/lib/garage-usage";

  const props = defineProps<{ groupId: string; itemId: string; canWrite: boolean }>();
  const emit = defineEmits<{ count: [count: number] }>();
  const { locale } = useI18n();
  const api = useUserApi();
  const readMeters = useDetailMeters();
  const { run, busy: recordBusy, error } = useGarageRecordScope(props.groupId);
  const listScope = useGarageRecordScope(props.groupId);
  const attachmentsScope = useGarageRecordScope(props.groupId);
  const metersScope = useGarageRecordScope(props.groupId);
  const busy = computed(
    () => recordBusy.value || listScope.busy.value || attachmentsScope.busy.value || metersScope.busy.value
  );
  const errors = computed(() => [
    ...new Set(
      [error.value, listScope.error.value, attachmentsScope.error.value, metersScope.error.value].filter(Boolean)
    ),
  ]);
  const group = props.groupId;
  const item = props.itemId;
  const data = shallowRef<IssuePage>();
  const detail = shallowRef<IssueDetail>();
  const timelineLoadFailed = ref(false);
  const customer = shallowRef<CustomerIssueEvidence>();
  const selection = ref("");
  const draft = ref<IssueEdit>();
  const observation = ref<IssueObservationInput>();
  const followup = ref<IssueFollowupInput>();
  const followupId = ref<string>();
  const action = ref<"edit" | "observe" | "visit" | "state" | "followup">();
  const meter = ref("");
  const meters = shallowRef<MeterSummary[]>([]);
  const readings = shallowRef<ReadingView[]>([]);
  const readingCursor = ref<string>();
  const attachments = ref<ItemAttachment[]>([]);
  const visits = ref<ServiceVisit[]>([]);
  const visitsCursor = ref<string>();
  const notes = ref("");
  const codes = ref("");
  const visitId = ref("");
  const state = ref<GarageIssueState>();
  const requestKey = ref("");
  const openOnly = ref(true);
  let issueRead = 0;
  let listRead = 0;
  let deferredRefresh = false;
  let customerRead = 0;
  const activeStates = [
    GarageIssueState.IssueInvestigating,
    GarageIssueState.IssueMonitoring,
    GarageIssueState.IssueResolved,
  ];
  const allowedStates = computed(() =>
    detail.value?.state === GarageIssueState.IssueResolved
      ? [GarageIssueState.IssueReopened]
      : activeStates.filter(value => value !== detail.value?.state)
  );

  function closeEditor() {
    action.value = undefined;
    draft.value = undefined;
    observation.value = undefined;
    followup.value = undefined;
    error.value = "";
    attachmentsScope.error.value = "";
    metersScope.error.value = "";
  }

  async function load(cursor?: string | null, preserve = false) {
    const revision = ++listRead;
    const open = openOnly.value;
    const readPage = async (next?: string | null) => {
      if (listRead !== revision || openOnly.value !== open) return;
      return listScope.run(signal => api.garage.issues(group, item, { cursor: next ?? undefined, open }, signal));
    };
    const page =
      preserve && !cursor
        ? await refreshGaragePages(
            readPage,
            result => result.nextCursor,
            result => result.issues.length,
            (previous, next) => ({ ...next, issues: [...previous.issues, ...next.issues] }),
            data.value?.issues.length ?? 0
          )
        : await readPage(cursor);
    if (!page || listRead !== revision || openOnly.value !== open) return;
    const previous = cursor ? (data.value?.issues ?? []) : [];
    data.value = { ...page, issues: [...previous, ...page.issues] };
    emit("count", page.openCount);
  }

  async function readIssue(id: string, timeline?: IssueTimelineCursor | null, nextFollowup?: string | null) {
    const request = ++issueRead;
    const result = await run(signal =>
      api.garage.issueDetail(
        group,
        item,
        id,
        {
          cursor: timeline?.id,
          beforeDate: timeline?.date ? String(timeline.date) : undefined,
          followupCursor: nextFollowup ?? undefined,
        },
        signal
      )
    );
    if (selection.value !== id || issueRead !== request) return;
    if (!result) {
      if (timeline && error.value) timelineLoadFailed.value = true;
      return;
    }
    if (!nextFollowup) timelineLoadFailed.value = false;
    if (!timeline && !nextFollowup) {
      customerRead++;
      customer.value = undefined;
    }
    detail.value = {
      ...result,
      timeline: timeline
        ? [...(detail.value?.timeline ?? []), ...result.timeline]
        : nextFollowup
          ? (detail.value?.timeline ?? [])
          : result.timeline,
      nextTimeline: nextFollowup ? detail.value?.nextTimeline : result.nextTimeline,
      followups: nextFollowup
        ? [...(detail.value?.followups ?? []), ...result.followups]
        : timeline
          ? (detail.value?.followups ?? [])
          : result.followups,
      nextFollowupId: timeline ? detail.value?.nextFollowupId : result.nextFollowupId,
    };
  }

  async function refreshIssue() {
    const id = selection.value;
    if (!id) return;
    const revision = ++issueRead;
    const current = () => selection.value === id && issueRead === revision;
    const loadRecord = async (timeline?: IssueTimelineCursor, followup?: string) => {
      if (!current()) return;
      return run(signal =>
        api.garage.issueDetail(
          group,
          item,
          id,
          {
            cursor: timeline?.id,
            beforeDate: timeline?.date ? String(timeline.date) : undefined,
            followupCursor: followup,
          },
          signal
        )
      );
    };
    const first = await loadRecord();
    if (!first || !current()) return;
    const timeline = await refreshGaragePages<IssueDetail, IssueTimelineCursor>(
      cursor => (cursor ? loadRecord(cursor) : Promise.resolve(first)),
      result => result.nextTimeline,
      result => result.timeline.length,
      (previous, next) => ({
        ...previous,
        timeline: [...previous.timeline, ...next.timeline],
        nextTimeline: next.nextTimeline,
      }),
      detail.value?.timeline.length ?? 0,
      cursor => cursor.id
    );
    if (!timeline || !current()) return;
    const followups = await refreshGaragePages<IssueDetail, string>(
      cursor => (cursor ? loadRecord(undefined, cursor) : Promise.resolve(first)),
      result => result.nextFollowupId,
      result => result.followups.length,
      (previous, next) => ({
        ...previous,
        followups: [...previous.followups, ...next.followups],
        nextFollowupId: next.nextFollowupId,
      }),
      detail.value?.followups.length ?? 0
    );
    if (!followups || !current()) return;
    timelineLoadFailed.value = false;
    detail.value = { ...timeline, followups: followups.followups, nextFollowupId: followups.nextFollowupId };
  }

  async function refreshSnapshots() {
    if (action.value) {
      deferredRefresh = true;
      return;
    }
    deferredRefresh = false;
    await Promise.all([load(undefined, true), refreshIssue()]);
  }
  watch(action, () => {
    if (deferredRefresh && !action.value) void refreshSnapshots();
  });
  onPageRefresh(async () => {
    await refreshSnapshots();
    if (errors.value.length) throw new Error(errors.value[0]);
  });

  defineExpose({
    openIssue: async (id: string) => {
      if (selection.value !== id || !detail.value) await Promise.all([select(id), load()]);
    },
    refreshObservation: async (issueId: string) => {
      if (selection.value === issueId) await readIssue(issueId);
    },
    refreshSnapshots,
  });

  async function select(id: string) {
    selection.value = id;
    customerRead++;
    timelineLoadFailed.value = false;
    detail.value = undefined;
    customer.value = undefined;
    closeEditor();
    await readIssue(id);
  }

  onMounted(() => void load());

  function edit(current?: IssueDetail) {
    closeEditor();
    draft.value = {
      expectedRevision: current?.revision ?? 0,
      requestKey: crypto.randomUUID(),
      title: current?.title ?? "",
      firstDate: current?.firstDate ?? "",
      symptoms: current?.symptoms ?? "",
      severity: current?.severity ?? "moderate",
    };
    action.value = "edit";
  }

  async function observe() {
    closeEditor();
    observation.value = {
      requestKey: crypto.randomUUID(),
      date: "",
      source: "",
      symptoms: "",
      finding: "",
      privateNotes: "",
      codes: [],
      evidence: [],
    };
    codes.value = "";
    meter.value = "";
    readings.value = [];
    readingCursor.value = undefined;
    action.value = "observe";
    attachments.value = [];
    meters.value = [];
    const key = observation.value.requestKey;
    const [result, meterList] = await Promise.all([
      attachmentsScope.run(() => api.items.garageInventory(item, group)),
      metersScope.run(signal => readMeters(group, item, undefined, signal)),
    ]);
    if (observation.value?.requestKey !== key) return;
    attachments.value = result?.attachments ?? [];
    meters.value = meterList?.meters ?? [];
  }

  async function loadReadings(cursor?: string) {
    const id = meter.value;
    if (!cursor) {
      readings.value = [];
      readingCursor.value = undefined;
      if (observation.value) observation.value.readingId = undefined;
    }
    if (!id) return;
    const history = await metersScope.run(signal => api.garage.meterHistory(group, item, id, cursor, signal));
    if (!history || meter.value !== id) return;
    readings.value = [...(cursor ? readings.value : []), ...history.readings];
    readingCursor.value = history.nextCursor ?? undefined;
  }

  function beginState() {
    closeEditor();
    state.value = undefined;
    notes.value = "";
    requestKey.value = crypto.randomUUID();
    action.value = "state";
  }

  async function beginVisit() {
    closeEditor();
    notes.value = "";
    visitId.value = "";
    requestKey.value = crypto.randomUUID();
    action.value = "visit";
    await loadVisits();
  }

  async function loadVisits(cursor?: string) {
    const result = await run(signal => api.garage.serviceHistory(group, item, cursor ? { cursor } : {}, signal));
    if (!result) return;
    visits.value = [...(cursor ? visits.value : []), ...result.visits];
    visitsCursor.value = result.nextVisit ?? undefined;
  }

  function beginFollowup(current?: IssueFollowupView) {
    closeEditor();
    followupId.value = current?.id;
    followup.value = {
      title: current?.title ?? "",
      dueDate: current?.dueDate ?? "",
      closed: false,
      expectedRevision: current?.revision ?? 0,
      requestKey: crypto.randomUUID(),
    };
    action.value = "followup";
  }

  async function refreshAfter(id: string) {
    closeEditor();
    await load();
    await select(id);
  }

  async function submit() {
    if (!props.canWrite || busy.value) return;
    const id = selection.value;
    const editInput = draft.value;
    const observeInput = observation.value;
    const followupInput = followup.value;
    const newState = state.value;
    const revision = detail.value?.revision;
    if (action.value === "edit" && editInput) {
      const result = await run(signal =>
        api.garage.saveIssue(group, item, editInput.expectedRevision ? id : undefined, editInput, signal)
      );
      if (result) await refreshAfter(result.id);
    } else if (action.value === "observe" && observeInput) {
      const payload = {
        ...observeInput,
        codes: codes.value
          .split(",")
          .map(value => value.trim())
          .filter(Boolean),
      };
      const result = await run(signal => api.garage.recordIssueObservation(group, item, id, payload, signal));
      if (result) await refreshAfter(id);
    } else if (action.value === "state" && newState && revision) {
      const result = await run(signal =>
        api.garage.transitionIssue(
          group,
          item,
          id,
          { expectedRevision: revision, notes: notes.value, requestKey: requestKey.value, state: newState },
          signal
        )
      );
      if (result) await refreshAfter(id);
    } else if (action.value === "visit") {
      const result = await run(signal =>
        api.garage.linkIssueVisit(
          group,
          item,
          id,
          { visitId: visitId.value, notes: notes.value, requestKey: requestKey.value },
          signal
        )
      );
      if (result) await refreshAfter(id);
    } else if (action.value === "followup" && followupInput) {
      const result = await run(signal =>
        api.garage.saveIssueFollowup(group, item, id, followupId.value, followupInput, signal)
      );
      if (result) await refreshAfter(id);
    }
  }

  async function previewCustomer(next?: IssueTimelineCursor | null) {
    const id = selection.value;
    const read = ++customerRead;
    const result = await run(signal =>
      api.garage.customerIssue(group, item, id, next ? { cursor: next.id, beforeDate: String(next.date) } : {}, signal)
    );
    if (result && selection.value === id && read === customerRead)
      customer.value = { ...result, events: [...(next ? (customer.value?.events ?? []) : []), ...result.events] };
  }
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center gap-2">
      <p v-if="data" class="mr-auto font-medium">{{ $t("garage.issues.open_count", data.openCount) }}</p>
      <label class="flex min-h-9 items-center gap-2 text-sm">
        <input v-model="openOnly" type="checkbox" :disabled="busy" @change="load()" />
        {{ $t("garage.issues.open_only") }}
      </label>
      <Button v-if="canWrite" type="button" :disabled="busy" @click="edit()">{{ $t("garage.issues.add") }}</Button>
    </div>
    <p v-for="message in errors" :key="message" role="alert">{{ message }}</p>
    <p v-if="busy" role="status">{{ $t("global.loading") }}</p>
    <p v-if="data && !data.issues.length" class="text-sm text-muted-foreground">{{ $t("garage.issues.empty") }}</p>
    <ul v-if="data?.issues.length" class="space-y-2">
      <li v-for="issue in data.issues" :key="issue.id" class="flex flex-wrap items-center gap-2 rounded-md border p-2">
        <Button
          type="button"
          variant="ghost"
          :aria-pressed="selection === issue.id"
          :disabled="busy"
          @click="select(issue.id)"
        >
          <span class="whitespace-normal text-left">{{ issue.title }}</span>
        </Button>
        <span class="text-sm"
          >{{ $t(`garage.issues.state.${issue.state}`) }} · {{ $t(`garage.issues.severity.${issue.severity}`) }}</span
        >
        <span v-if="issue.nextFollowup" class="text-sm">{{
          $t("garage.issues.due_on", { date: usageDate(issue.nextFollowup, locale) })
        }}</span>
      </li>
    </ul>
    <Button v-if="data?.nextCursor" type="button" variant="outline" :disabled="busy" @click="load(data.nextCursor)">{{
      $t("garage.load_more")
    }}</Button>

    <article v-if="detail" class="space-y-3 rounded-md border p-3">
      <h3 class="break-words font-semibold">{{ detail.title }}</h3>
      <p v-if="detail.firstDate" class="text-sm">
        {{ $t("garage.issues.first_seen", { date: usageDate(detail.firstDate, locale) }) }}
      </p>
      <p v-if="detail.symptoms" class="whitespace-pre-wrap break-words text-sm">{{ detail.symptoms }}</p>
      <div class="flex flex-wrap gap-2">
        <template v-if="canWrite">
          <Button type="button" variant="outline" :disabled="busy" @click="edit(detail)">{{
            $t("global.edit")
          }}</Button>
          <Button type="button" variant="outline" :disabled="busy" @click="observe">{{
            $t("garage.issues.observe")
          }}</Button>
          <Button type="button" variant="outline" :disabled="busy" @click="beginVisit">{{
            $t("garage.issues.link_visit")
          }}</Button>
          <Button type="button" variant="outline" :disabled="busy" @click="beginState">{{
            $t("garage.issues.change_state")
          }}</Button>
          <Button
            v-if="detail.state !== 'resolved'"
            type="button"
            variant="outline"
            :disabled="busy"
            @click="beginFollowup()"
            >{{ $t("garage.issues.add_followup") }}</Button
          >
        </template>
        <Button type="button" variant="outline" :disabled="busy" @click="previewCustomer()">{{
          $t("garage.issues.customer_preview")
        }}</Button>
      </div>
      <div v-if="customer" class="rounded-md bg-muted p-3">
        <h4 class="font-semibold">{{ $t("garage.issues.customer_preview") }}</h4>
        <ul class="mt-2 space-y-1 text-sm">
          <li v-for="(event, i) in customer.events" :key="i">
            {{ usageDate(event.date, locale) }} ·
            {{ event.state ? $t(`garage.issues.state.${event.state}`) : $t(`garage.issues.event.${event.kind}`) }}
          </li>
        </ul>
        <Button
          v-if="customer.next"
          type="button"
          variant="outline"
          size="sm"
          :disabled="busy"
          @click="previewCustomer(customer.next)"
          >{{ $t("garage.load_more") }}</Button
        >
      </div>
      <div v-if="detail.followups.length" class="space-y-2">
        <h4 class="font-semibold">{{ $t("garage.issues.followups") }}</h4>
        <ul class="space-y-1">
          <li v-for="entry in detail.followups" :key="entry.id" class="flex flex-wrap items-center gap-2 text-sm">
            <span>{{ entry.title }}</span>
            <span>{{
              entry.closedDate
                ? $t("garage.issues.closed_on", { date: usageDate(entry.closedDate, locale) })
                : $t("garage.issues.due_on", { date: usageDate(entry.dueDate, locale) })
            }}</span>
            <Button
              v-if="canWrite && !entry.closedDate"
              type="button"
              size="sm"
              variant="outline"
              :disabled="busy"
              @click="beginFollowup(entry)"
              >{{ $t("global.edit") }}</Button
            >
          </li>
        </ul>
        <Button
          v-if="detail.nextFollowupId"
          type="button"
          variant="outline"
          :disabled="busy"
          @click="readIssue(detail.id, undefined, detail.nextFollowupId)"
          >{{ $t("garage.load_more") }}</Button
        >
      </div>
      <WorkDocumentLinks
        :key="detail.id"
        :group-id="group"
        :item-id="item"
        :owner-id="detail.id"
        :can-write="canWrite"
        :links="detail.documents"
        owner="issues"
        @changed="readIssue(detail.id)"
      />
      <h4 class="font-semibold">{{ $t("garage.issues.timeline") }}</h4>
      <ol class="space-y-2">
        <li v-for="event in detail.timeline" :key="event.id" class="space-y-1 border-l-2 pl-3 text-sm">
          <p class="font-medium">
            {{ usageDate(event.date, locale) }} ·
            {{ event.state ? $t(`garage.issues.state.${event.state}`) : $t(`garage.issues.event.${event.kind}`) }}
          </p>
          <p v-if="event.title">
            {{ event.title }}<span v-if="!event.visitId"> · {{ $t("garage.issues.visit_removed") }}</span>
          </p>
          <p v-if="event.source">{{ event.source }}</p>
          <p v-if="event.symptoms" class="whitespace-pre-wrap break-words">{{ event.symptoms }}</p>
          <p v-if="event.finding" class="whitespace-pre-wrap break-words">{{ event.finding }}</p>
          <p v-if="event.codes?.length">{{ event.codes.join(", ") }}</p>
          <p v-if="event.readingValue">{{ event.readingValue }} {{ event.readingUnit }}</p>
          <p v-if="event.privateNotes" class="whitespace-pre-wrap break-words text-muted-foreground">
            {{ event.privateNotes }}
          </p>
          <ul v-if="event.evidence?.length" class="space-y-1">
            <li v-for="file in event.evidence" :key="file.attachmentId">
              <a
                :href="api.garage.serviceEvidenceURL(group, file.itemId ?? item, file.attachmentId)"
                target="_blank"
                rel="noopener noreferrer"
                class="underline"
                >{{ $t("service_log.linked_file") }}</a
              >
            </li>
          </ul>
        </li>
      </ol>
      <Button
        v-if="timelineLoadFailed"
        type="button"
        variant="outline"
        :disabled="busy"
        @click="readIssue(detail.id)"
        >{{ $t("garage.issues.refresh_timeline") }}</Button
      >
      <Button
        v-else-if="detail.nextTimeline"
        type="button"
        variant="outline"
        :disabled="busy"
        @click="readIssue(detail.id, detail.nextTimeline)"
        >{{ $t("garage.load_more") }}</Button
      >
    </article>

    <form v-if="action && canWrite" class="space-y-3 rounded-md border p-3" @submit.prevent="submit">
      <div v-if="draft" class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.issue_title") }} <Input v-model="draft.title" required maxlength="200"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.severity_label") }}
          <select v-model="draft.severity" class="h-9 rounded-md border bg-background px-2">
            <option v-for="level in ['low', 'moderate', 'high', 'critical']" :key="level" :value="level">
              {{ $t(`garage.issues.severity.${level}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.first_date") }} <Input v-model="draft.firstDate" type="date"
        /></label>
        <label class="grid gap-1 text-sm sm:col-span-2"
          >{{ $t("garage.issues.symptoms") }}
          <textarea v-model="draft.symptoms" maxlength="4000" rows="3" class="rounded-md border bg-background p-2" />
        </label>
      </div>
      <template v-else-if="observation">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.observed_on") }}
            <Input
              :model-value="String(observation.date)"
              type="date"
              required
              @update:model-value="observation.date = String($event)"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.source") }} <Input v-model="observation.source" maxlength="100" required
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.symptoms") }}
            <textarea
              v-model="observation.symptoms"
              maxlength="4000"
              rows="2"
              class="rounded-md border bg-background p-2"
            />
          </label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.finding") }}
            <textarea
              v-model="observation.finding"
              maxlength="4000"
              rows="2"
              class="rounded-md border bg-background p-2"
            />
          </label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.codes") }} <Input v-model="codes" maxlength="1500"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.private_notes") }}
            <textarea
              v-model="observation.privateNotes"
              maxlength="4000"
              rows="2"
              class="rounded-md border bg-background p-2"
            />
          </label>
        </div>
        <div v-if="meters.length" class="grid gap-2 sm:grid-cols-2">
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.select_meter") }}
            <select v-model="meter" class="h-9 rounded-md border bg-background px-2" @change="loadReadings()">
              <option value="">{{ $t("garage.issues.no_reading") }}</option>
              <option v-for="record in meters" :key="record.id" :value="record.id">{{ record.name }}</option>
            </select>
          </label>
          <label v-if="meter" class="grid gap-1 text-sm"
            >{{ $t("garage.issues.reading") }}
            <select v-model="observation.readingId" class="h-9 rounded-md border bg-background px-2">
              <option :value="undefined">{{ $t("garage.issues.no_reading") }}</option>
              <option v-for="reading in readings" :key="reading.id" :value="reading.id">
                {{ usageDate(reading.at.date, locale) }} · {{ reading.rawValue }} {{ reading.unit }}
              </option>
            </select>
          </label>
          <Button
            v-if="readingCursor"
            type="button"
            variant="outline"
            size="sm"
            :disabled="busy"
            @click="loadReadings(readingCursor)"
            >{{ $t("garage.load_more") }}</Button
          >
        </div>
        <IssueEvidencePicker
          v-model="observation.evidence"
          :record-key="observation.requestKey"
          :group-id="group"
          :item-id="item"
          :attachments="attachments"
          :disabled="busy"
        />
      </template>
      <template v-else-if="action === 'visit'">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.recorded_visit") }}
          <select v-model="visitId" required class="h-9 rounded-md border bg-background px-2">
            <option value="" disabled>{{ $t("garage.issues.select_visit") }}</option>
            <option v-for="visit in visits" :key="visit.id" :value="visit.id">
              {{ usageDate(visit.date, locale) }} · {{ visit.title }}
            </option>
          </select>
        </label>
        <Button
          v-if="visitsCursor"
          type="button"
          variant="outline"
          :disabled="busy"
          @click="loadVisits(visitsCursor)"
          >{{ $t("garage.load_more") }}</Button
        >
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.private_notes") }}
          <textarea v-model="notes" maxlength="4000" rows="2" class="rounded-md border bg-background p-2" />
        </label>
      </template>
      <template v-else-if="action === 'state'">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.new_state") }}
          <select v-model="state" required class="h-9 rounded-md border bg-background px-2">
            <option :value="undefined" disabled>{{ $t("garage.issues.select_state") }}</option>
            <option v-for="choice in allowedStates" :key="choice" :value="choice">
              {{ $t(`garage.issues.state.${choice}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.private_notes") }}
          <textarea
            v-model="notes"
            :required="state === 'resolved' || state === 'reopened'"
            maxlength="4000"
            rows="2"
            class="rounded-md border bg-background p-2"
          />
        </label>
      </template>
      <div v-else-if="followup" class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.followup_title") }} <Input v-model="followup.title" maxlength="200" required
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.due_date") }} <Input v-model="followup.dueDate" type="date" required
        /></label>
        <label v-if="followupId" class="flex min-h-9 items-center gap-2 text-sm"
          ><input v-model="followup.closed" type="checkbox" /> {{ $t("garage.issues.close_followup") }}</label
        >
      </div>
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="busy">{{ $t("global.save") }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="closeEditor">{{ $t("global.cancel") }}</Button>
      </div>
    </form>
  </div>
</template>
