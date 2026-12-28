<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import IssueEvidencePicker from "~/components/Garage/IssueEvidencePicker.vue";
  import WorkDocumentLinks from "~/components/Garage/WorkDocumentLinks.vue";
  import type {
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

  const props = defineProps<{ groupId: string; itemId: string; canWrite: boolean; currency: string }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const { run, busy, error } = useGarageRecordScope(props.groupId);
  const group = props.groupId;
  const item = props.itemId;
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

  function exponent(code: string) {
    return /^[A-Za-z]{3}$/.test(code)
      ? (new Intl.NumberFormat(locale.value, { style: "currency", currency: code }).resolvedOptions()
          .maximumFractionDigits ?? 2)
      : 2;
  }

  function amount(value: number, currency: string) {
    return formattedServiceAmount(value, exponent(currency), currency, locale.value);
  }

  async function load(cursor?: string | null) {
    const page = await run(signal => api.garage.restorationProjects(group, item, cursor ? { cursor } : {}, signal));
    if (page) data.value = { ...page, projects: [...(cursor ? (data.value?.projects ?? []) : []), ...page.projects] };
  }
  onMounted(() => void load());

  function close() {
    project.value = undefined;
    task.value = undefined;
    taskRecord.value = undefined;
    error.value = "";
  }

  async function select(id: string) {
    close();
    selected.value = id;
    current.value = undefined;
    const record = await run(signal => api.garage.restorationProject(group, item, id, {}, signal));
    if (record && selected.value === id) current.value = record;
  }

  function editProject(row?: RestorationProjectView) {
    close();
    budget.value = decimalAmount(row?.budgetMinor, exponent(row?.budgetCurrency || props.currency));
    project.value = {
      expectedRevision: row?.revision ?? 0,
      name: row?.name ?? "",
      status: row?.status ?? "planned",
      privateNotes: row?.privateNotes ?? "",
      requestKey: crypto.randomUUID(),
    };
  }

  async function loadVisits(cursor?: string) {
    const page = await run(signal => api.garage.serviceHistory(group, item, cursor ? { cursor } : {}, signal));
    if (!page) return;
    visits.value = [...(cursor ? visits.value : []), ...page.visits];
    visitCursor.value = page.nextVisit ?? undefined;
  }

  async function loadIssues(cursor?: string) {
    const page = await run(signal => api.garage.issues(group, item, cursor ? { cursor } : {}, signal));
    if (!page) return;
    issues.value = [...(cursor ? issues.value : []), ...page.issues];
    issueCursor.value = page.nextCursor ?? undefined;
  }

  async function searchInventory(location: boolean) {
    const page = await run(() =>
      api.items.getAll(
        {
          q: location ? locationQuery.value : partQuery.value,
          pageSize: 35,
          live: 1,
          isLocation: location,
          includeArchived: true,
        },
        group
      )
    );
    if (!page) return;
    if (location) locations.value = page.items;
    else parts.value = page.items.filter(row => row.id !== item);
  }

  async function editTask(row?: RestorationTaskView) {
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
    estimate.value = decimalAmount(row?.estimateMinor, exponent(taskCurrency.value));
    commitment.value = decimalAmount(row?.commitmentMinor, exponent(taskCurrency.value));
    partQuery.value = "";
    locationQuery.value = "";
    const original = await run(() => api.items.garageInventory(item, group));
    if (original) attachments.value = original.attachments ?? [];
    await Promise.all([loadVisits(), loadIssues(), searchInventory(false), searchInventory(true)]);
  }

  async function save() {
    if (!props.canWrite || busy.value) return;
    try {
      if (project.value) {
        const input = {
          ...project.value,
          budgetMinor: minorUnits(budget.value, exponent(projectCurrency.value), locale.value),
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
        if (result) {
          await load();
          await select(result.id);
        }
      } else if (task.value) {
        const input = {
          ...task.value,
          estimateMinor: minorUnits(estimate.value, exponent(taskCurrency.value), locale.value),
          commitmentMinor: minorUnits(commitment.value, exponent(taskCurrency.value), locale.value),
        };
        const result = await run(signal =>
          api.garage.saveRestorationTask(group, item, selected.value, taskRecord.value?.id, input, signal)
        );
        if (result) await select(selected.value);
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
      <Button v-if="canWrite" :disabled="busy" type="button" @click="editProject()">{{
        $t("garage.issues.new_project")
      }}</Button>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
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
        <Button type="button" variant="outline" :disabled="busy" @click="editProject(current)">{{
          $t("global.edit")
        }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="editTask()">{{
          $t("garage.issues.add_task")
        }}</Button>
      </div>
      <WorkDocumentLinks
        :key="current.id"
        :group-id="group"
        :item-id="item"
        :owner-id="current.id"
        :can-write="canWrite"
        :links="current.documents"
        owner="restoration-projects"
        @changed="select(current.id)"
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
              :disabled="busy"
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
