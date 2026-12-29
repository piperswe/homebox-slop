<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import IssueEvidencePicker from "~/components/Garage/IssueEvidencePicker.vue";
  import WorkDocumentLinks from "~/components/Garage/WorkDocumentLinks.vue";
  import type {
    CurrenciesCurrency,
    EntitySummary,
    IssueSummary,
    ItemAttachment,
    RestorationProjectInput,
    RestorationProjectView,
    RestorationProjectsPage,
    RestorationTaskInput,
    RestorationTaskView,
    ServiceVisit,
  } from "~/lib/api/types/data-contracts";
  import { decimalAmount, formattedServiceAmount, minorUnits } from "~/lib/garage-service";
  import { usageDate } from "~/lib/garage-usage";
  import { utf8Length } from "~/lib/utils";

  const props = defineProps<{ groupId: string; itemId: string; canWrite: boolean; currency: string }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const group = props.groupId;
  const item = props.itemId;
  const { tenant, session, readOnly } = useGarageContext();
  const { run, busy: saving, error } = useGarageRecordScope(group);
  const listing = useGarageRecordScope(group);
  const reading = useGarageRecordScope(group);
  const choices = useGarageRecordScope(group);
  const busy = computed(() => saving.value || listing.busy.value || reading.busy.value);
  const registry = shallowRef<CurrenciesCurrency[]>([]);
  const currencyError = ref(false);
  const attachmentError = ref(false);
  const searchErrors = reactive({ part: false, location: false });
  const validationError = ref("");
  const maxTasks = 100;
  let detailRequest = 0;
  let currencyRequest = 0;
  let attachmentRequest: AbortController | undefined;
  const searches: Partial<Record<"part" | "location", AbortController>> = {};
  const statuses = ["planned", "active", "blocked", "completed"];
  const phases = ["teardown", "storage", "sourcing", "work", "reassembly", "verification"];
  const data = shallowRef<RestorationProjectsPage>();
  const current = shallowRef<RestorationProjectView>();
  const selected = ref("");
  const project = ref<RestorationProjectInput>();
  const budget = ref("");
  const task = ref<RestorationTaskInput>();
  const taskRecord = shallowRef<RestorationTaskView>();
  const estimate = ref("");
  const commitment = ref("");
  const partQuery = ref("");
  const locationQuery = ref("");
  const parts = shallowRef<EntitySummary[]>([]);
  const locations = shallowRef<EntitySummary[]>([]);
  const visits = shallowRef<ServiceVisit[]>([]);
  const issues = shallowRef<IssueSummary[]>([]);
  const attachments = shallowRef<ItemAttachment[]>([]);
  const visitCursor = ref<string>();
  const issueCursor = ref<string>();
  const projectCurrency = computed(() =>
    project.value?.expectedRevision ? current.value?.budgetCurrency || props.currency : props.currency
  );
  const taskCurrency = computed(() => taskRecord.value?.planningCurrency || props.currency);

  const projectExponent = computed(() => exponent(projectCurrency.value));
  const taskExponent = computed(() => exponent(taskCurrency.value));
  const taskLimitReached = computed(() => (current.value?.tasks.length ?? 0) >= maxTasks);
  const currencyAvailable = computed(() => exponent(props.currency) !== undefined);

  function exponent(code: string) {
    return registry.value.find(row => row.code.toLowerCase() === code.toLowerCase())?.decimals;
  }

  function amount(value: number, currency: string) {
    const precision = exponent(currency);
    return precision === undefined
      ? t("garage.issues.currency_unavailable", { currency })
      : formattedServiceAmount(value, precision, currency, locale.value);
  }

  function scopeIsCurrent(user: typeof session.value) {
    return (
      !!user &&
      tenant.value === group &&
      session.value === user &&
      props.groupId === group &&
      props.itemId === item &&
      !readOnly.value
    );
  }

  async function loadCurrencies() {
    const user = session.value;
    if (!scopeIsCurrent(user)) return;
    const request = ++currencyRequest;
    const active = () => request === currencyRequest && scopeIsCurrent(user);
    currencyError.value = false;
    try {
      const result = await api.group.currencies();
      if (!active()) return;
      if (result.error) currencyError.value = true;
      else registry.value = result.data;
    } catch {
      if (active()) currencyError.value = true;
    }
  }

  async function load(cursor?: string | null) {
    const page = await listing.run(signal =>
      api.garage.restorationProjects(group, item, cursor ? { cursor } : {}, signal)
    );
    if (page) data.value = { ...page, projects: [...(cursor ? (data.value?.projects ?? []) : []), ...page.projects] };
  }

  function cancelTaskReads() {
    attachmentRequest?.abort();
    searches.part?.abort();
    searches.location?.abort();
  }

  onMounted(() => void Promise.all([load(), loadCurrencies()]));
  onScopeDispose(() => {
    cancelTaskReads();
    currencyRequest++;
  });
  watch([tenant, session, readOnly], () => {
    close();
    currencyRequest++;
    selected.value = "";
    current.value = undefined;
    data.value = undefined;
    registry.value = [];
    if (scopeIsCurrent(session.value)) void Promise.all([load(), loadCurrencies()]);
  });

  function close() {
    cancelTaskReads();
    project.value = undefined;
    task.value = undefined;
    taskRecord.value = undefined;
    error.value = "";
    validationError.value = "";
  }

  async function readProject(id: string) {
    const ticket = ++detailRequest;
    const record = await reading.run(signal => api.garage.restorationProject(group, item, id, {}, signal));
    if (record && ticket === detailRequest && selected.value === id) current.value = record;
  }

  async function select(id: string) {
    close();
    selected.value = id;
    current.value = undefined;
    await readProject(id);
  }

  function editProject(row?: RestorationProjectView) {
    const precision = exponent(row?.budgetCurrency || props.currency);
    if (precision === undefined) return;
    close();
    budget.value = decimalAmount(row?.budgetMinor, precision);
    project.value = {
      expectedRevision: row?.revision ?? 0,
      name: row?.name ?? "",
      status: row?.status ?? "planned",
      privateNotes: row?.privateNotes ?? "",
      requestKey: crypto.randomUUID(),
    };
  }

  async function loadVisits(cursor?: string) {
    const requestKey = task.value?.requestKey;
    const page = await choices.run(signal => api.garage.serviceHistory(group, item, cursor ? { cursor } : {}, signal));
    if (!page || requestKey !== task.value?.requestKey) return;
    visits.value = [...(cursor ? visits.value : []), ...page.visits];
    visitCursor.value = page.nextVisit ?? undefined;
  }

  async function loadIssues(cursor?: string) {
    const requestKey = task.value?.requestKey;
    const page = await choices.run(signal => api.garage.issues(group, item, cursor ? { cursor } : {}, signal));
    if (!page || requestKey !== task.value?.requestKey) return;
    issues.value = [...(cursor ? issues.value : []), ...page.issues];
    issueCursor.value = page.nextCursor ?? undefined;
  }

  async function searchInventory(location: boolean) {
    const user = session.value;
    const requestKey = task.value?.requestKey;
    if (!requestKey || !scopeIsCurrent(user) || saving.value) return;
    const key = location ? "location" : "part";
    const query = location ? locationQuery : partQuery;
    const text = query.value;
    searches[key]?.abort();
    const request = new AbortController();
    searches[key] = request;
    const active = () =>
      !request.signal.aborted && scopeIsCurrent(user) && requestKey === task.value?.requestKey && query.value === text;
    searchErrors[key] = false;
    try {
      const result = await api.items.getAll(
        { q: text, pageSize: 35, live: 1, isLocation: location, includeArchived: true },
        group,
        request.signal
      );
      if (!active()) return;
      if (result.error || result.fromCache) searchErrors[key] = true;
      else if (location) locations.value = result.data.items;
      else parts.value = result.data.items.filter(row => row.id !== item);
    } catch {
      if (active()) searchErrors[key] = true;
    }
  }

  async function loadAttachments(requestKey: string) {
    const user = session.value;
    const request = new AbortController();
    attachmentRequest = request;
    const active = () => !request.signal.aborted && scopeIsCurrent(user) && requestKey === task.value?.requestKey;
    try {
      const result = await api.items.garageInventory(item, group, request.signal);
      if (!active()) return;
      if (result.error || result.fromCache || result.data.id !== item) attachmentError.value = true;
      else attachments.value = result.data.attachments ?? [];
    } catch {
      if (active()) attachmentError.value = true;
    }
  }

  async function editTask(row?: RestorationTaskView) {
    const precision = exponent(row?.planningCurrency || props.currency);
    if ((!row && taskLimitReached.value) || precision === undefined) return;
    close();
    taskRecord.value = row;
    task.value = {
      requestKey: crypto.randomUUID(),
      expectedRevision: row?.revision ?? 0,
      name: row?.name ?? "",
      position: row?.position ?? Math.min(10000, (current.value?.tasks.at(-1)?.position ?? 0) + 10),
      status: row?.status ?? "planned",
      phase: row?.phase ?? "work",
      progress: row?.progress ?? 0,
      issueId: row?.issueId,
      visitId: row?.visitId,
      partId: row?.partId,
      locationId: row?.locationId,
      storageLabel: row?.storageLabel ?? "",
      partWanted: row?.partWanted ?? "",
      sourcing: row?.sourcing ?? "",
      reversal: row?.reversal ?? "",
      privateNotes: row?.privateNotes ?? "",
      evidence: [...(row?.evidence ?? [])],
    };
    estimate.value = decimalAmount(row?.estimateMinor, precision);
    commitment.value = decimalAmount(row?.commitmentMinor, precision);
    partQuery.value = "";
    locationQuery.value = "";
    parts.value = [];
    locations.value = [];
    visits.value = [];
    issues.value = [];
    visitCursor.value = undefined;
    issueCursor.value = undefined;
    attachments.value = [];
    attachmentError.value = false;
    await Promise.all([
      loadAttachments(task.value.requestKey),
      loadVisits(),
      loadIssues(),
      searchInventory(false),
      searchInventory(true),
    ]);
  }

  function validateText(fields: [string, string | null | undefined, number][]) {
    const invalid = fields.find(([, value, limit]) => utf8Length(value?.trim() ?? "") > limit);
    validationError.value = invalid
      ? t("garage.issues.text_byte_limit", { field: t(invalid[0]), count: invalid[2] })
      : "";
    return !invalid;
  }

  async function save() {
    if (!props.canWrite || saving.value || !scopeIsCurrent(session.value)) return;
    try {
      if (project.value) {
        const precision = projectExponent.value;
        if (
          precision === undefined ||
          !validateText([
            ["garage.issues.project_name", project.value.name, 200],
            ["garage.issues.private_notes", project.value.privateNotes, 4000],
          ])
        )
          return;
        const input = {
          ...project.value,
          budgetMinor: minorUnits(budget.value, precision, locale.value),
        };
        const result = await run(signal =>
          api.garage.saveRestorationProject(
            group,
            item,
            input.expectedRevision ? selected.value : undefined,
            input,
            signal
          )
        );
        if (result && input.requestKey === project.value?.requestKey) {
          await Promise.all([load(), select(result.id)]);
        }
      } else if (task.value) {
        const precision = taskExponent.value;
        if (
          (!taskRecord.value && taskLimitReached.value) ||
          precision === undefined ||
          !validateText([
            ["garage.issues.task_name", task.value.name, 200],
            ["garage.issues.task_field.storageLabel", task.value.storageLabel, 200],
            ["garage.issues.task_field.partWanted", task.value.partWanted, 200],
            ["garage.issues.task_field.sourcing", task.value.sourcing, 600],
            ["garage.issues.task_field.reversal", task.value.reversal, 4000],
            ["garage.issues.private_notes", task.value.privateNotes, 4000],
          ])
        )
          return;
        const input = {
          ...task.value,
          estimateMinor: minorUnits(estimate.value, precision, locale.value),
          commitmentMinor: minorUnits(commitment.value, precision, locale.value),
        };
        const result = await run(signal =>
          api.garage.saveRestorationTask(group, item, selected.value, taskRecord.value?.id, input, signal)
        );
        if (result && input.requestKey === task.value?.requestKey) {
          close();
          await readProject(selected.value);
        }
      }
    } catch {
      error.value = t("garage.issues.invalid_amount");
    }
  }
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p v-if="data && !data.projects.length" class="text-sm text-muted-foreground">
        {{ $t("garage.issues.no_projects") }}
      </p>
      <Button v-if="canWrite" :disabled="busy || !currencyAvailable" type="button" @click="editProject()">{{
        $t("garage.issues.new_project")
      }}</Button>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-if="listing.error.value" role="alert">{{ listing.error.value }}</p>
    <p v-if="reading.error.value" role="alert">{{ reading.error.value }}</p>
    <div v-if="currencyError" class="flex items-center gap-2">
      <p role="alert">{{ t("garage.issues.currency_unavailable", { currency }) }}</p>
      <Button type="button" variant="outline" @click="loadCurrencies">{{ t("global.retry") }}</Button>
    </div>
    <p v-if="busy" role="status">{{ $t("global.loading") }}</p>
    <ul v-if="data?.projects.length" class="space-y-2">
      <li
        v-for="entry in data.projects"
        :key="entry.id"
        class="flex flex-wrap items-center gap-2 rounded-md border p-2"
      >
        <Button
          type="button"
          variant="ghost"
          :disabled="busy"
          :aria-pressed="entry.id === selected"
          @click="select(entry.id)"
        >
          <span class="whitespace-normal text-left">{{ entry.name }}</span>
        </Button>
        <span class="text-sm">{{ $t(`garage.issues.project_status.${entry.status}`) }}</span>
      </li>
    </ul>
    <Button v-if="listing.error.value" type="button" variant="outline" :disabled="busy" @click="load()">{{
      t("global.retry")
    }}</Button>
    <Button v-if="data?.nextCursor" type="button" variant="outline" :disabled="busy" @click="load(data.nextCursor)">{{
      $t("garage.load_more")
    }}</Button>

    <article v-if="current" class="space-y-3 rounded-md border p-3">
      <h3 class="break-words font-semibold">{{ current.name }}</h3>
      <p v-if="current.budgetMinor != null" class="text-sm">
        {{
          $t("garage.issues.project_budget_value", {
            amount: amount(current.budgetMinor, current.budgetCurrency ?? currency),
          })
        }}
      </p>
      <p v-if="current.privateNotes" class="whitespace-pre-wrap break-words text-sm">{{ current.privateNotes }}</p>
      <div v-if="canWrite" class="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          :disabled="busy || exponent(current.budgetCurrency || currency) === undefined"
          @click="editProject(current)"
          >{{ $t("global.edit") }}</Button
        >
        <Button
          type="button"
          variant="outline"
          :disabled="busy || !currencyAvailable || taskLimitReached"
          @click="editTask()"
          >{{ $t("garage.issues.add_task") }}</Button
        >
      </div>
      <p v-if="canWrite && taskLimitReached" class="text-sm text-muted-foreground">
        {{ t("garage.issues.task_limit", { count: maxTasks }) }}
      </p>
      <WorkDocumentLinks
        :key="current.id"
        :group-id="group"
        :item-id="item"
        :owner-id="current.id"
        :can-write="canWrite && !saving"
        :links="current.documents"
        owner="restoration-projects"
        @changed="readProject(current.id)"
      />
      <p v-if="!current.tasks.length" class="text-sm text-muted-foreground">{{ $t("garage.issues.no_tasks") }}</p>
      <ol class="space-y-3">
        <li v-for="entry in current.tasks" :key="entry.id" class="space-y-2 rounded-md border p-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h4 class="font-semibold">{{ entry.name }}</h4>
            <Button
              v-if="canWrite"
              type="button"
              variant="outline"
              size="sm"
              :disabled="busy || exponent(entry.planningCurrency || currency) === undefined"
              @click="editTask(entry)"
              >{{ $t("garage.issues.edit_task") }}</Button
            >
          </div>
          <p class="text-sm">
            {{ $t(`garage.issues.phase.${entry.phase}`) }} · {{ $t(`garage.issues.project_status.${entry.status}`) }} ·
            {{ new Intl.NumberFormat(locale, { style: "percent" }).format(entry.progress / 100) }}
          </p>
          <dl class="grid gap-1 text-sm sm:grid-cols-2">
            <template
              v-for="field in ['storageLabel', 'partWanted', 'sourcing', 'reversal', 'privateNotes'] as const"
              :key="field"
            >
              <dt v-if="entry[field]" class="font-medium">{{ $t(`garage.issues.task_field.${field}`) }}</dt>
              <dd v-if="entry[field]" class="whitespace-pre-wrap break-words">{{ entry[field] }}</dd>
            </template>
            <dt v-if="entry.estimateMinor != null">{{ $t("garage.issues.estimate") }}</dt>
            <dd v-if="entry.estimateMinor != null">
              {{ amount(entry.estimateMinor, entry.planningCurrency ?? currency) }}
            </dd>
            <dt v-if="entry.commitmentMinor != null">{{ $t("garage.issues.commitment") }}</dt>
            <dd v-if="entry.commitmentMinor != null">
              {{ amount(entry.commitmentMinor, entry.planningCurrency ?? currency) }}
            </dd>
            <dt v-if="entry.partId">{{ $t("garage.issues.inventory_part") }}</dt>
            <dd v-if="entry.partId">
              <NuxtLink :to="`/item/${entry.partId}`" class="underline">{{ $t("garage.open_item") }}</NuxtLink>
            </dd>
            <dt v-if="entry.locationId">{{ $t("global.location") }}</dt>
            <dd v-if="entry.locationId">
              <NuxtLink :to="`/location/${entry.locationId}`" class="underline">{{
                $t("garage.issues.open_location")
              }}</NuxtLink>
            </dd>
          </dl>
          <ul v-if="entry.evidence?.length" class="space-y-1 text-sm">
            <li v-for="link in entry.evidence" :key="`${link.attachmentId}-${link.kind}`">
              <a
                :href="api.garage.serviceEvidenceURL(group, link.itemId ?? item, link.attachmentId)"
                target="_blank"
                rel="noopener noreferrer"
                class="underline"
                >{{ $t(`garage.issues.evidence_kind.${link.kind}`) }}</a
              >
            </li>
          </ul>
        </li>
      </ol>
    </article>

    <form v-if="canWrite && (project || task)" class="space-y-3 rounded-md border p-3" @submit.prevent="save">
      <p v-if="validationError" role="alert">{{ validationError }}</p>
      <p v-if="task && choices.error.value" role="alert">{{ choices.error.value }}</p>
      <div v-if="project" class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.project_name") }} <Input v-model="project.name" required maxlength="200"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.status") }}
          <select v-model="project.status" class="h-9 rounded-md border bg-background px-2">
            <option v-for="status in statuses" :key="status" :value="status">
              {{ $t(`garage.issues.project_status.${status}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.issues.project_budget", { currency: projectCurrency }) }}
          <Input v-model="budget" inputmode="decimal"
        /></label>
        <label class="grid gap-1 text-sm sm:col-span-2"
          >{{ $t("garage.issues.private_notes") }}
          <textarea
            v-model="project.privateNotes"
            maxlength="4000"
            rows="2"
            class="rounded-md border bg-background p-2"
          />
        </label>
      </div>
      <template v-else-if="task">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.task_name") }} <Input v-model="task.name" required maxlength="200"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.task_order") }}
            <Input v-model.number="task.position" type="number" min="0" max="10000" required
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.phase_label") }}
            <select v-model="task.phase" class="h-9 rounded-md border bg-background px-2">
              <option v-for="phase in phases" :key="phase" :value="phase">
                {{ $t(`garage.issues.phase.${phase}`) }}
              </option>
            </select>
          </label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.status") }}
            <select
              v-model="task.status"
              class="h-9 rounded-md border bg-background px-2"
              @change="task.progress = task.status === 'completed' ? 100 : Math.min(task.progress, 99)"
            >
              <option v-for="status in statuses" :key="status" :value="status">
                {{ $t(`garage.issues.project_status.${status}`) }}
              </option>
            </select>
          </label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.progress") }}
            <Input
              v-model.number="task.progress"
              type="number"
              min="0"
              :max="task.status === 'completed' ? 100 : 99"
              :disabled="task.status === 'completed'"
              required
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.task_field.storageLabel") }} <Input v-model="task.storageLabel" maxlength="200"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.task_field.partWanted") }} <Input v-model="task.partWanted" maxlength="200"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.task_field.sourcing") }} <Input v-model="task.sourcing" maxlength="600"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.task_field.reversal") }}
            <textarea v-model="task.reversal" maxlength="4000" rows="2" class="rounded-md border bg-background p-2" />
          </label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.private_notes") }}
            <textarea
              v-model="task.privateNotes"
              maxlength="4000"
              rows="2"
              class="rounded-md border bg-background p-2"
            />
          </label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.estimate") }} ({{ taskCurrency }}) <Input v-model="estimate" inputmode="decimal"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ $t("garage.issues.commitment") }} ({{ taskCurrency }}) <Input v-model="commitment" inputmode="decimal"
          /></label>
          <div class="space-y-1">
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.issues.issue_label") }}
              <select v-model="task.issueId" class="h-9 rounded-md border bg-background px-2">
                <option :value="undefined">{{ $t("garage.issues.no_link") }}</option>
                <option v-if="task.issueId && !issues.some(issue => issue.id === task?.issueId)" :value="task.issueId">
                  {{ $t("garage.issues.linked_record") }}
                </option>
                <option v-for="issue in issues" :key="issue.id" :value="issue.id">{{ issue.title }}</option>
              </select>
            </label>
            <Button
              v-if="issueCursor"
              type="button"
              variant="outline"
              size="sm"
              :disabled="busy"
              @click="loadIssues(issueCursor)"
              >{{ $t("garage.load_more") }}</Button
            >
          </div>
          <div class="space-y-1">
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.issues.recorded_visit") }}
              <select v-model="task.visitId" class="h-9 rounded-md border bg-background px-2">
                <option :value="undefined">{{ $t("garage.issues.no_link") }}</option>
                <option v-if="task.visitId && !visits.some(visit => visit.id === task?.visitId)" :value="task.visitId">
                  {{ $t("garage.issues.linked_record") }}
                </option>
                <option v-for="visit in visits" :key="visit.id" :value="visit.id">
                  {{ usageDate(visit.date, locale) }} · {{ visit.title }}
                </option>
              </select>
            </label>
            <Button
              v-if="visitCursor"
              type="button"
              variant="outline"
              size="sm"
              :disabled="busy"
              @click="loadVisits(visitCursor)"
              >{{ $t("garage.load_more") }}</Button
            >
          </div>
          <div class="space-y-1">
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.issues.find_part") }}
              <Input v-model="partQuery" @keydown.enter.prevent="searchInventory(false)"
            /></label>
            <Button type="button" size="sm" variant="outline" :disabled="busy" @click="searchInventory(false)">{{
              $t("global.search")
            }}</Button>
            <p v-if="searchErrors.part" role="alert">{{ t("garage.issues.request_error") }}</p>
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.issues.inventory_part") }}
              <select v-model="task.partId" class="h-9 rounded-md border bg-background px-2">
                <option :value="undefined">{{ $t("garage.issues.no_link") }}</option>
                <option v-if="task.partId && !parts.some(part => part.id === task?.partId)" :value="task.partId">
                  {{ $t("garage.issues.linked_record") }}
                </option>
                <option v-for="part in parts" :key="part.id" :value="part.id">{{ part.name }}</option>
              </select>
            </label>
          </div>
          <div class="space-y-1">
            <label class="grid gap-1 text-sm"
              >{{ $t("garage.issues.find_location") }}
              <Input v-model="locationQuery" @keydown.enter.prevent="searchInventory(true)"
            /></label>
            <Button type="button" size="sm" variant="outline" :disabled="busy" @click="searchInventory(true)">{{
              $t("global.search")
            }}</Button>
            <p v-if="searchErrors.location" role="alert">{{ t("garage.issues.request_error") }}</p>
            <label class="grid gap-1 text-sm"
              >{{ $t("global.location") }}
              <select v-model="task.locationId" class="h-9 rounded-md border bg-background px-2">
                <option :value="undefined">{{ $t("garage.issues.no_link") }}</option>
                <option
                  v-if="task.locationId && !locations.some(location => location.id === task?.locationId)"
                  :value="task.locationId"
                >
                  {{ $t("garage.issues.linked_record") }}
                </option>
                <option v-for="location in locations" :key="location.id" :value="location.id">
                  {{ location.name }}
                </option>
              </select>
            </label>
          </div>
        </div>
        <p v-if="attachmentError" role="alert">{{ t("garage.issues.attachments_unavailable") }}</p>
        <IssueEvidencePicker
          v-model="task.evidence"
          :record-key="task.requestKey"
          :group-id="group"
          :item-id="item"
          :attachments="attachments"
          :disabled="busy"
          task
        />
      </template>
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="busy">{{ $t("global.save") }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="close">{{ $t("global.cancel") }}</Button>
      </div>
    </form>
  </div>
</template>
