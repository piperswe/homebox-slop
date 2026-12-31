<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Badge } from "~/components/ui/badge";
  import { DialogID, useDialog } from "~/components/ui/dialog-provider/utils";
  import type { InboxEntry, EnrichRun, EnrichUndoReport, ItemStatus } from "~/lib/api/types/data-contracts";
  import { read, problem, cost, progressed, stageFiles } from "./shared";
  import QuestionCard from "./QuestionCard.vue";
  import TranscriptViewer from "./TranscriptViewer.vue";
  const props = defineProps<{ itemId: string }>();
  const emit = defineEmits<{ changed: [] }>();
  const { t } = useI18n();
  const { openDialog } = useDialog();
  const route = useRoute();
  const confirm = useConfirm();
  const api = useUserApi(null);
  const { tenant, session, readOnly } = useGarageContext();
  const duplicates = shallowRef<InboxEntry[]>([]);
  const refreshCount = useRefreshInboxCount();
  watch(
    [tenant, session, () => props.itemId],
    async ([group, user, item], _, cleanup) => {
      duplicates.value = [];
      if (!group || !user) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      const response = await api.inbox.list(group, controller.signal, false, true).catch(() => undefined);
      if (!controller.signal.aborted && response && !response.error) {
        duplicates.value = response.data.filter(
          row => row.id.startsWith("duplicate:") && row.actions.some(a => a.href === "/item/" + item)
        );
      }
    },
    { immediate: true }
  );
  async function dismissDuplicate(row: InboxEntry) {
    const group = tenant.value;
    if (!group || readOnly.value || busy.value) return;
    busy.value = true;
    try {
      const result = await api.inbox.dismiss(group, row.id);
      if (!duplicates.value.includes(row)) return;
      if (result.error && result.status !== 409) {
        error.value = "inbox.action_failed";
        return;
      }
      duplicates.value = duplicates.value.filter(entry => entry !== row);
      refreshCount();
    } catch {
      if (duplicates.value.includes(row)) error.value = "inbox.action_failed";
    } finally {
      busy.value = false;
    }
  }
  const selected = computed(() => (typeof route.query.run === "string" ? route.query.run : ""));
  const status = shallowRef<ItemStatus>();
  const run = computed(() => status.value?.run);
  const stages = computed(() =>
    run.value?.Stages?.map(row => {
      const changes = (
        row.Decision as { applied?: { field: string; value: unknown; source?: { receiptId?: string } }[] } | null
      )?.applied;
      return {
        ...row,
        files: stageFiles(row),
        recalls:
          row.Stage === "garage"
            ? (
                row.Decision as {
                  recalls?: { rows?: { campaign: string; component: string; summary: string; url: string }[] };
                } | null
              )?.recalls?.rows
            : undefined,
        receiptId: row.Stage === "purchase" ? changes?.find(c => c.source?.receiptId)?.source?.receiptId : undefined,
        coverage: row.Stage === "warranty" ? changes?.find(c => c.field === "warrantyDetails")?.value : undefined,
      };
    })
  );
  const preview = computed(() =>
    run.value?.Stages?.some(row => (row.Decision as { simulated?: boolean } | null)?.simulated)
  );
  const attempts = computed(() => status.value?.attempts ?? []);
  const questions = computed(() =>
    (status.value?.questions ?? []).filter(q => !selected.value || q.RunID === selected.value)
  );
  const attemptId = computed(() => attempts.value.find(a => a.ID === route.query.attempt)?.ID);
  const runs = shallowRef<EnrichRun[]>([]);
  const more = ref(false),
    busy = ref(false),
    error = ref("");
  const report = shallowRef<EnrichUndoReport>();
  const root = ref<HTMLElement>();
  let request: AbortController | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  function stop() {
    request?.abort();
    clearTimeout(timer);
  }
  onBeforeUnmount(stop);
  async function load(focus = false) {
    stop();
    const id = tenant.value;
    if (!id) return;
    request = new AbortController();
    const { signal } = request;
    error.value = "";
    try {
      const data = read(await api.enrich.itemStatus(id, props.itemId, {}, signal));
      if (selected.value) {
        const chosen = read(await api.enrich.run(id, selected.value, {}, signal));
        if (chosen.EntityID !== props.itemId) throw Error("invalid");
        data.run = chosen;
        data.attempts = [];
        for (let page = 1; ; page++) {
          const result = read(await api.enrich.attempts(id, chosen.ID, { page, pageSize: 50 }, signal));
          data.attempts.push(...(result.items ?? []));
          if (!result.items?.length || data.attempts.length >= result.total) break;
        }
      }
      if (signal.aborted) return;
      const moved = progressed(status.value?.run, data.run);
      status.value = data;
      if (moved) emit("changed");
      if (focus) {
        await nextTick();
        root.value?.focus();
      }
      if (!signal.aborted && data.run && ["running", "queued"].includes(data.run.State))
        timer = setTimeout(() => load(), 5000);
    } catch (e) {
      if (!signal.aborted) error.value = problem(e);
    }
  }
  watch(
    [tenant, session, selected, () => props.itemId],
    () => {
      status.value = undefined;
      report.value = undefined;
      runs.value = [];
      more.value = false;
      void load(!!selected.value);
    },
    { immediate: true }
  );
  onPageRefresh(() => load());
  async function earlier() {
    const id = tenant.value,
      signal = request?.signal;
    if (!id || busy.value) return;
    busy.value = true;
    try {
      const result = read(
        await api.enrich.itemRuns(
          id,
          props.itemId,
          { page: 1 + Math.floor(runs.value.length / 10), pageSize: 10 },
          signal
        )
      );
      if (signal?.aborted) return;
      runs.value = [...runs.value, ...result.items];
      more.value = runs.value.length < result.total;
    } catch (e) {
      if (!signal?.aborted) error.value = problem(e);
    } finally {
      busy.value = false;
    }
  }
  function attemptFor(stage: string) {
    return attempts.value.filter(a => a.Stage === stage);
  }
  function reason(code: string) {
    if (code === "waiting:purchase") return t("receipts.waiting_purchase");
    if (code === "not_selected") return t("enrich.not_selected");
    if (code === "stage_off") return t("enrich.stage_off");
    return code;
  }
  async function changed() {
    emit("changed");
    await load();
  }
  async function undo() {
    const row = run.value,
      id = tenant.value;
    if (!row || !id || busy.value) return;
    if (
      (await confirm.open({ title: t("enrich.undo"), message: t("enrich.undo_body"), tone: "destructive" }))
        .isCanceled ||
      row !== run.value ||
      id !== tenant.value
    )
      return;
    busy.value = true;
    try {
      const result = read(await api.enrich.undo(id, row.ID));
      if (run.value?.ID === row.ID && id === tenant.value) {
        report.value = result;
        await changed();
      }
    } catch (e) {
      error.value = problem(e);
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <section
    id="enrichment"
    ref="root"
    tabindex="-1"
    data-testid="enrichment-panel"
    class="mt-4 min-w-0 space-y-4 rounded-lg border bg-card p-4 [overflow-wrap:anywhere] sm:p-5"
  >
    <div v-for="row in duplicates" :key="row.id" class="space-y-2 rounded-md bg-muted p-3">
      <p class="font-semibold">{{ t("inbox.duplicate") }}</p>
      <NuxtLink
        class="underline"
        :to="row.actions.find(a => a.kind === 'open' && a.href !== '/item/' + itemId)?.href ?? '/inbox'"
        >{{ row.detail }}</NuxtLink
      >
      <p class="text-sm">{{ t("inbox.shared") }}</p>
      <Button size="sm" variant="outline" :disabled="busy || readOnly" @click="dismissDuplicate(row)">{{
        t("inbox.actions.distinct")
      }}</Button>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 class="text-lg font-semibold">{{ t("enrich.title") }}</h2>
        <Badge v-if="preview" variant="outline">{{ t("enrich.dry") }}</Badge>
        <p v-if="run" class="text-sm text-muted-foreground">
          {{ t("enrich.last", { date: fmtDate(run.StartedAt || run.CreatedAt, "human", "datetime") }) }} ·
          {{ t("enrich.cost", { amount: cost(run) }) }}
          <span v-if="run.UnknownCosts">{{ t("enrich.unknown", { count: run.UnknownCosts }) }}</span>
        </p>
      </div>
      <Button
        v-if="run"
        :disabled="readOnly"
        variant="outline"
        @click="openDialog(DialogID.Enrich, { params: { itemIds: [itemId], explicit: true } })"
        >{{ t("enrich.again") }}</Button
      >
    </div>
    <p v-if="error" role="alert">
      {{ t(error) }} <Button variant="outline" @click="load()">{{ t("global.retry") }}</Button>
    </p>
    <p v-else-if="!status" role="status">{{ t("global.loading") }}</p>
    <p v-else-if="!run">{{ t("enrich.empty") }}</p>
    <details v-if="status?.value" class="rounded-lg bg-muted/60 px-4 py-3 text-sm" data-testid="saved-value">
      <summary class="cursor-pointer font-medium">
        {{ t("enrich.saved_value") }} · {{ fmtMoney(status.value.amount, status.value.currency) }}
        <span v-if="status.value.basis"> · {{ status.value.basis }}</span>
        <span v-if="status.value.date"> · {{ status.value.date }}</span>
      </summary>
      <p class="mt-2 whitespace-pre-line">{{ status.value.lines.join("\n") }}</p>
      <template v-for="link in status.value.links" :key="link">
        <a
          v-if="link.startsWith('https://')"
          :href="link"
          target="_blank"
          rel="noreferrer"
          class="mt-2 block underline"
          >{{ link }}</a
        >
      </template>
    </details>
    <template v-if="run">
      <div class="divide-y">
        <details v-for="row in stages" :key="row.Stage" data-testid="enrichment-stage" class="py-2">
          <summary class="cursor-pointer">
            <span
              class="inline-grid w-[92%] grid-cols-[1fr_auto] items-baseline gap-1 align-top sm:grid-cols-[9rem_10rem_1fr]"
            >
              <span class="font-medium">{{ t("enrich.stage." + row.Stage) }}</span>
              <Badge class="w-fit" :variant="row.State === 'waiting' ? 'default' : 'secondary'">{{
                t(preview && row.State === "waiting" ? "enrich.preview_waiting" : "enrich.state." + row.State)
              }}</Badge>
              <span class="col-span-full text-sm text-muted-foreground sm:col-auto">
                <span v-if="row.files">{{ t("enrich.file_counts", row.files.counts) }}</span>
                <span v-else>{{ reason(row.Reason) }}</span>
              </span>
            </span>
          </summary>
          <NuxtLink
            v-if="row.receiptId"
            class="block px-4 pt-2 text-sm underline"
            :to="{ path: '/receipts', query: { id: row.receiptId } }"
            >{{ t("receipts.view") }}</NuxtLink
          >
          <p
            v-if="typeof row.coverage === 'string'"
            class="whitespace-pre-line px-4 pt-2 text-sm [overflow-wrap:anywhere]"
          >
            {{ row.coverage }}
          </p>
          <section v-if="row.recalls?.length" class="space-y-2 break-words px-4 pt-2 text-sm">
            <h4 class="font-medium">{{ t("enrich.possible_recalls") }}</h4>
            <div v-for="recall in row.recalls" :key="recall.campaign">
              <a class="underline" :href="recall.url" target="_blank" rel="noopener noreferrer"
                >{{ recall.campaign }} · {{ recall.component }}</a
              >
              <p>{{ recall.summary }}</p>
            </div>
          </section>
          <div v-if="row.files" class="space-y-2 px-4 pt-2 text-sm">
            <p v-if="row.Reason && !attemptFor(row.Stage).some(attempt => attempt.Reason === row.Reason)">
              {{ reason(row.Reason) }}
            </p>
            <div v-for="(file, index) in row.files.links" :key="index">
              <a
                v-if="file.url && /^https?:\/\//i.test(file.url)"
                class="underline"
                :href="file.url"
                target="_blank"
                rel="noopener noreferrer"
                >{{ file.title || file.url }}</a
              >
              <span v-else>{{ file.title }}</span>
              <p class="text-muted-foreground">{{ file.blocker }}</p>
            </div>
            <div v-if="row.files.platforms.length" class="overflow-x-auto">
              <table class="w-full whitespace-nowrap text-left" :aria-label="t('enrich.stage.drivers')">
                <thead class="text-muted-foreground">
                  <tr>
                    <th
                      v-for="key in ['platform', 'architecture', 'version', 'status']"
                      :key="key"
                      scope="col"
                      class="py-2 pr-3 font-medium"
                    >
                      {{ t("enrich.driver." + key) }}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(target, index) in row.files.platforms" :key="index" class="border-t">
                    <td class="py-2 pr-3">{{ t("enrich.driver." + target.platform) }}</td>
                    <td class="pr-3">{{ t("enrich.driver." + target.architecture) }}</td>
                    <td class="pr-3">{{ target.version || "—" }}</td>
                    <td>{{ t("enrich.driver." + target.status) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
          <p v-if="!attemptFor(row.Stage).length" class="p-2 text-sm">{{ t("enrich.no_attempts") }}</p>
          <div
            v-for="(attempt, i) in attemptFor(row.Stage)"
            :key="attempt.ID"
            class="flex flex-wrap gap-2 px-4 py-2 text-sm"
          >
            {{ t("enrich.attempt", { number: i + 1 }) }} · {{ fmtDate(attempt.StartedAt, "human", "datetime") }}
            {{ attempt.Profile }} {{ attempt.Error || attempt.Reason }}
            <NuxtLink class="underline" :to="{ query: { run: run.ID, attempt: attempt.ID }, hash: '#transcript' }">{{
              t("enrich.transcript")
            }}</NuxtLink>
          </div>
        </details>
      </div>
      <QuestionCard v-for="q in questions" :key="q.ID" :question="q" @answered="changed" />
      <div class="flex flex-wrap items-center gap-3">
        <NuxtLink class="underline" :to="'/enrichment/' + run.BatchID">{{ t("enrich.batch") }}</NuxtLink>
        <NuxtLink class="underline" :to="{ query: { tab: 'history', historyRun: run.ID } }">{{
          t("enrich.history")
        }}</NuxtLink>
        <Button v-if="!runs.length" variant="outline" :disabled="busy" @click="earlier">{{
          t("enrich.earlier")
        }}</Button>
        <Button
          v-if="!preview && ['waiting', 'done', 'failed', 'cancelled'].includes(run.State)"
          variant="outline"
          :disabled="busy || readOnly"
          @click="undo"
          >{{ t("enrich.undo") }}</Button
        >
      </div>
      <div v-if="report" role="status">
        <p>{{ t("enrich.restored", { count: report.restored?.length || 0 }) }} {{ report.restored?.join(", ") }}</p>
        <p>{{ t("enrich.skipped", { count: report.skipped?.length || 0 }) }}</p>
        <p v-for="skip in report.skipped" :key="skip.Field">{{ skip.Field }} · {{ skip.Reason }}</p>
        <p>{{ t("enrich.removed", { count: report.removedAttachments }) }}</p>
      </div>
      <ul v-if="runs.length">
        <li v-for="entry in runs" :key="entry.ID">
          <NuxtLink class="underline" :to="{ query: { run: entry.ID }, hash: '#enrichment' }"
            >{{ fmtDate(entry.CreatedAt, "human", "datetime") }} · {{ t("enrich.state." + entry.State) }}</NuxtLink
          >
        </li>
      </ul>
      <Button v-if="more" variant="outline" :disabled="busy" @click="earlier">{{ t("item_history.load_more") }}</Button>
      <TranscriptViewer v-if="attemptId" :attempt-id="attemptId" />
    </template>
  </section>
</template>
