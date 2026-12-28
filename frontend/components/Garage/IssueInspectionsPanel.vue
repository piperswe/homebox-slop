<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import IssueEvidencePicker from "~/components/Garage/IssueEvidencePicker.vue";
  import type {
    IssueChecklistInput,
    IssueChecklistView,
    IssueEdit,
    IssueInspectionInput,
    IssueInspectionsPage,
    IssueInspectionView,
    ItemAttachment,
    ServiceVisit,
  } from "~/lib/api/types/data-contracts";
  import { inputUsageDecimal, usageDate } from "~/lib/garage-usage";

  const props = defineProps<{ groupId: string; itemId: string; canWrite: boolean }>();
  const emit = defineEmits<{ issue: [id: string] }>();
  const { locale } = useI18n();
  const api = useUserApi();
  const { run, error, busy: recordBusy } = useGarageRecordScope(props.groupId);
  const attachmentsScope = useGarageRecordScope(props.groupId);
  const visitsScope = useGarageRecordScope(props.groupId);
  const busy = computed(() => recordBusy.value || attachmentsScope.busy.value || visitsScope.busy.value);
  const errors = computed(() => [
    ...new Set([error.value, attachmentsScope.error.value, visitsScope.error.value].filter(Boolean)),
  ]);
  const group = props.groupId;
  const item = props.itemId;
  const data = shallowRef<IssueInspectionsPage>();
  const checklist = ref<IssueChecklistInput>();
  const checklistId = ref<string>();
  const selected = shallowRef<IssueChecklistView>();
  const inspection = ref<IssueInspectionInput>();
  const proposal = ref<IssueEdit>();
  const attachments = shallowRef<ItemAttachment[]>([]);
  const visits = shallowRef<ServiceVisit[]>([]);
  const moreVisits = ref<string>();

  async function load(report?: string | null, list?: string | null) {
    const page = await run(signal =>
      api.garage.issueInspections(
        group,
        item,
        {
          cursor: report ?? undefined,
          checklistCursor: list ?? undefined,
        },
        signal
      )
    );
    if (!page) return;
    const prev = data.value;
    data.value = {
      ...page,
      inspections: report
        ? [...(prev?.inspections ?? []), ...page.inspections]
        : list
          ? (prev?.inspections ?? [])
          : page.inspections,
      checklists: list
        ? [...(prev?.checklists ?? []), ...page.checklists]
        : report
          ? (prev?.checklists ?? [])
          : page.checklists,
      nextReport: list ? prev?.nextReport : page.nextReport,
      nextChecklist: report ? prev?.nextChecklist : page.nextChecklist,
    };
  }
  onMounted(() => void load());

  function close() {
    checklist.value = undefined;
    selected.value = undefined;
    inspection.value = undefined;
    proposal.value = undefined;
    error.value = "";
    attachmentsScope.error.value = "";
    visitsScope.error.value = "";
  }

  function edit(row?: IssueChecklistView) {
    close();
    checklistId.value = row?.id;
    checklist.value = {
      name: row?.name ?? "",
      requestKey: crypto.randomUUID(),
      expectedRevision: row?.revision ?? 0,
      checks: row?.checks.map(check => ({ ...check })) ?? [{ name: "", unit: "", method: "" }],
    };
  }

  async function loadVisits(cursor?: string) {
    const page = await visitsScope.run(signal =>
      api.garage.serviceHistory(group, item, cursor ? { cursor } : {}, signal)
    );
    if (!page) return;
    visits.value = [...(cursor ? visits.value : []), ...page.visits];
    moreVisits.value = page.nextVisit ?? undefined;
  }

  async function beginInspection(row: IssueChecklistView) {
    close();
    selected.value = row;
    inspection.value = {
      checklistId: row.id,
      checklistRevision: row.revision,
      requestKey: crypto.randomUUID(),
      date: "",
      privateNotes: "",
      answers: row.checks.map(() => ({ outcome: "not_checked", value: "" })),
      evidence: [],
    };
    attachments.value = [];
    const original = await attachmentsScope.run(() => api.items.garageInventory(item, group));
    if (original) attachments.value = original.attachments ?? [];
    await loadVisits();
  }

  function propose(report: IssueInspectionView, index: number) {
    const failed = report.results[index];
    if (!failed || failed.outcome !== "fail" || failed.issueId) return;
    close();
    proposal.value = {
      inspectionId: report.id,
      inspectionCheck: index,
      title: failed.name,
      severity: "moderate",
      symptoms: "",
      expectedRevision: 0,
      requestKey: crypto.randomUUID(),
      firstDate: String(report.date),
    };
  }

  async function save() {
    if (!props.canWrite || busy.value) return;
    if (checklist.value) {
      const input = checklist.value;
      const result = await run(signal => api.garage.saveIssueChecklist(group, item, checklistId.value, input, signal));
      if (!result) return;
    } else if (inspection.value) {
      const input = {
        ...inspection.value,
        answers: inspection.value.answers.map(answer => ({
          ...answer,
          value: inputUsageDecimal(answer.value, locale.value),
        })),
      };
      const result = await run(signal => api.garage.recordIssueInspection(group, item, input, signal));
      if (!result) return;
    } else if (proposal.value) {
      const input = proposal.value;
      const result = await run(signal => api.garage.saveIssue(group, item, undefined, input, signal));
      if (!result) return;
      emit("issue", result.id);
    } else {
      return;
    }
    close();
    await load();
  }
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="font-semibold">{{ $t("garage.issues.checklists") }}</h3>
      <Button v-if="canWrite" type="button" :disabled="busy" @click="edit()">{{
        $t("garage.issues.new_checklist")
      }}</Button>
    </div>
    <p v-for="message in errors" :key="message" role="alert">{{ message }}</p>
    <p v-if="busy" role="status">{{ $t("global.loading") }}</p>
    <p v-if="data && !data.checklists.length" class="text-sm text-muted-foreground">
      {{ $t("garage.issues.no_checklists") }}
    </p>
    <ul v-if="data?.checklists.length" class="space-y-2">
      <li v-for="row in data.checklists" :key="row.id" class="flex flex-wrap items-center gap-2 rounded-md border p-3">
        <span class="mr-auto break-words">{{ row.name }}</span>
        <template v-if="canWrite">
          <Button type="button" variant="outline" :disabled="busy" @click="edit(row)">{{ $t("global.edit") }}</Button>
          <Button type="button" variant="outline" :disabled="busy" @click="beginInspection(row)">{{
            $t("garage.issues.perform_inspection")
          }}</Button>
        </template>
      </li>
    </ul>
    <Button
      v-if="data?.nextChecklist"
      type="button"
      variant="outline"
      :disabled="busy"
      @click="load(undefined, data.nextChecklist)"
      >{{ $t("garage.load_more") }}</Button
    >

    <form
      v-if="canWrite && (checklist || inspection || proposal)"
      class="space-y-3 rounded-md border p-3"
      @submit.prevent="save"
    >
      <template v-if="checklist">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.checklist_name") }} <Input v-model="checklist.name" required maxlength="200"
        /></label>
        <div
          v-for="(check, index) in checklist.checks"
          :key="index"
          class="grid items-end gap-2 rounded border p-2 sm:grid-cols-2"
        >
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.check_name") }} <Input v-model="check.name" required maxlength="160"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.measurement_unit") }} <Input v-model="check.unit" maxlength="30"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.measurement_method") }} <Input v-model="check.method" maxlength="250"
          /></label>
          <Button
            type="button"
            variant="outline"
            :disabled="busy || checklist.checks.length < 2"
            @click="checklist.checks.splice(index, 1)"
            >{{ $t("garage.issues.remove_check") }}</Button
          >
        </div>
        <Button
          type="button"
          variant="outline"
          :disabled="busy || checklist.checks.length >= 50"
          @click="checklist.checks.push({ name: '', unit: '', method: '' })"
          >{{ $t("garage.issues.add_check") }}</Button
        >
      </template>
      <template v-else-if="inspection && selected">
        <h4 class="font-semibold">{{ selected.name }}</h4>
        <div class="grid gap-2 sm:grid-cols-2">
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.inspection_date") }}
            <Input
              :model-value="String(inspection.date)"
              type="date"
              required
              @update:model-value="inspection.date = String($event)"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.recorded_visit") }}
            <select v-model="inspection.visitId" class="h-9 rounded-md border bg-background px-2">
              <option :value="undefined">{{ $t("garage.issues.no_visit") }}</option>
              <option v-for="visit in visits" :key="visit.id" :value="visit.id">
                {{ usageDate(visit.date, locale) }} · {{ visit.title }}
              </option>
            </select>
          </label>
        </div>
        <Button v-if="moreVisits" type="button" variant="outline" :disabled="busy" @click="loadVisits(moreVisits)">{{
          $t("garage.load_more")
        }}</Button>
        <div v-for="(answer, index) in inspection.answers" :key="index" class="space-y-2 rounded border p-2">
          <p class="font-medium">{{ selected.checks[index]?.name }}</p>
          <p v-if="selected.checks[index]?.method" class="text-sm">{{ selected.checks[index]?.method }}</p>
          <div class="grid gap-2 sm:grid-cols-2">
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.issues.outcome_label") }}
              <select
                v-model="answer.outcome"
                class="h-9 rounded-md border bg-background px-2"
                @change="answer.outcome === 'not_checked' && (answer.value = '')"
              >
                <option v-for="choice in ['not_checked', 'pass', 'fail']" :key="choice" :value="choice">
                  {{ $t(`garage.issues.outcome.${choice}`) }}
                </option>
              </select>
            </label>
            <label v-if="selected.checks[index]?.unit && answer.outcome !== 'not_checked'" class="grid gap-1 text-sm">
              {{ $t("garage.issues.measurement_value", { unit: selected.checks[index]?.unit }) }}
              <Input v-model="answer.value" inputmode="decimal" required maxlength="20" />
            </label>
          </div>
        </div>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.private_notes") }}
          <textarea
            v-model="inspection.privateNotes"
            maxlength="4000"
            rows="2"
            class="rounded-md border bg-background p-2"
          />
        </label>
        <IssueEvidencePicker
          v-model="inspection.evidence"
          :record-key="inspection.requestKey"
          :group-id="group"
          :item-id="item"
          :attachments="attachments"
          :disabled="busy"
        />
      </template>
      <template v-else-if="proposal">
        <h4 class="font-semibold">{{ $t("garage.issues.confirm_issue") }}</h4>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.issue_title") }} <Input v-model="proposal.title" required maxlength="200"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.severity_label") }}
          <select v-model="proposal.severity" class="h-9 rounded-md border bg-background px-2">
            <option v-for="level in ['low', 'moderate', 'high', 'critical']" :key="level" :value="level">
              {{ $t(`garage.issues.severity.${level}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.symptoms") }}
          <textarea v-model="proposal.symptoms" maxlength="4000" rows="2" class="rounded-md border bg-background p-2" />
        </label>
      </template>
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="busy">{{
          $t(proposal ? "garage.issues.confirm_issue" : "global.save")
        }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="close">{{ $t("global.cancel") }}</Button>
      </div>
    </form>

    <h3 v-if="data?.inspections.length" class="font-semibold">{{ $t("garage.issues.inspection_results") }}</h3>
    <ul v-if="data?.inspections.length" class="space-y-2">
      <li v-for="report in data.inspections" :key="report.id" class="space-y-2 rounded-md border p-3">
        <h4 class="font-medium">{{ report.name }} · {{ usageDate(report.date, locale) }}</h4>
        <p v-if="report.privateNotes" class="whitespace-pre-wrap break-words text-sm">{{ report.privateNotes }}</p>
        <ul v-if="report.evidence?.length" class="space-y-1">
          <li v-for="link in report.evidence" :key="link.attachmentId">
            <a
              :href="api.garage.serviceEvidenceURL(group, link.itemId ?? item, link.attachmentId)"
              target="_blank"
              rel="noopener noreferrer"
              class="underline"
              >{{ $t("service_log.linked_file") }}</a
            >
          </li>
        </ul>
        <ul class="space-y-2">
          <li v-for="(result, index) in report.results" :key="index" class="flex flex-wrap items-center gap-2 text-sm">
            <span>{{ result.name }} · {{ $t(`garage.issues.outcome.${result.outcome}`) }}</span>
            <span v-if="result.value">{{ result.value }} {{ result.unit }}</span>
            <Button
              v-if="result.issueId"
              type="button"
              size="sm"
              variant="outline"
              @click="emit('issue', result.issueId)"
              >{{ $t("garage.issues.open_issue") }}</Button
            >
            <Button
              v-else-if="canWrite && result.outcome === 'fail'"
              type="button"
              size="sm"
              variant="outline"
              :disabled="busy"
              @click="propose(report, index)"
              >{{ $t("garage.issues.review_issue") }}</Button
            >
          </li>
        </ul>
      </li>
    </ul>
    <Button v-if="data?.nextReport" type="button" variant="outline" :disabled="busy" @click="load(data.nextReport)">{{
      $t("garage.load_more")
    }}</Button>
  </div>
</template>
