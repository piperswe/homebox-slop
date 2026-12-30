<script setup lang="ts">
  import BaseContainer from "~/components/Base/Container.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Badge } from "~/components/ui/badge";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { read, problem, cost, isOwner, outcome } from "~/components/Enrich/shared";
  import type { EnrichBatch, EnrichQuestion, EnrichRun } from "~/lib/api/types/data-contracts";
  definePageMeta({ middleware: ["auth"] });
  const { t } = useI18n();
  usePageTitle(() => t("enrich.batch_title"));
  const route = useRoute();
  const id = computed(() => String(route.params.id));
  const { tenant, session, readOnly } = useGarageContext();
  const confirm = useConfirm();
  const api = useUserApi(null);
  const auth = useAuthContext();
  const batch = shallowRef<EnrichBatch>();
  const runs = shallowRef<EnrichRun[]>([]);
  const questions = shallowRef<EnrichQuestion[]>([]);
  const renames = computed(() => questions.value.filter(q => q.Kind === "rename" && q.Key === "rename:name"));
  const owner = ref(false),
    busy = ref(false),
    error = ref(""),
    page = ref(1);
  const size = 20;
  const pages = computed(() => Math.ceil((batch.value?.Total ?? 0) / size));
  const done = computed(() =>
    batch.value ? batch.value.Total - (batch.value.Counts.queued ?? 0) - (batch.value.Counts.running ?? 0) : 0
  );
  let timer: ReturnType<typeof setTimeout> | undefined;
  let request: AbortController | undefined;
  function stop() {
    request?.abort();
    clearTimeout(timer);
  }
  onBeforeUnmount(stop);
  async function load() {
    stop();
    const gid = tenant.value;
    if (!gid) return;
    request = new AbortController();
    const { signal } = request;
    error.value = "";
    try {
      const [b, r, q] = await Promise.all([
        api.enrich.batch(gid, id.value, signal),
        api.enrich.runs(gid, id.value, { page: page.value, pageSize: size }, signal),
        api.enrich.questions(gid, { batch: id.value, state: "open" }, signal),
      ]);
      if (signal.aborted) return;
      batch.value = read(b);
      runs.value = read(r).items ?? [];
      questions.value = read(q) ?? [];
    } catch (e) {
      if (!signal.aborted) error.value = problem(e);
    } finally {
      if (!signal.aborted && batch.value?.State === "running") timer = setTimeout(load, 5000);
    }
  }
  watch(
    [tenant, session, id],
    async ([gid], _, cleanup) => {
      batch.value = undefined;
      runs.value = [];
      questions.value = [];
      owner.value = false;
      page.value = 1;
      let current = true;
      cleanup(() => {
        current = false;
      });
      void load();
      if (gid && (await isOwner(api, gid, auth.user?.id)) && current) owner.value = true;
    },
    { immediate: true }
  );
  onPageRefresh(load);
  async function action(kind: "pause" | "resume" | "cancel" | "accept") {
    const gid = tenant.value,
      target = id.value;
    if (!gid || busy.value) return;
    busy.value = true;
    try {
      if (kind === "cancel" || kind === "accept") {
        const result = await confirm.open({
          title: t("enrich." + kind),
          message: t("enrich." + kind + "_body", { count: renames.value.length }),
          tone: kind === "cancel" ? "destructive" : "default",
        });
        if (result.isCanceled || gid !== tenant.value || target !== id.value) return;
      }
      stop();
      if (kind === "accept") read(await api.enrich.answerAll(gid, target, { key: "rename:name", choice: "apply" }));
      else read(await api.enrich[kind](gid, target));
      await load();
    } catch (e) {
      await load();
      error.value = problem(e);
    } finally {
      busy.value = false;
    }
  }
  function results(row: EnrichRun) {
    const data = outcome(row);
    return t("enrich.results", {
      applied: data?.applied ?? 0,
      questions: questions.value.filter(q => q.RunID === row.ID).length,
      attachments: t("enrich.file_counts", { files: data?.files ?? 0, links: data?.links ?? 0 }),
    });
  }
  function changePage(n: number) {
    page.value = n;
    runs.value = [];
    void load();
  }
</script>
<template>
  <BaseContainer>
    <AppPageHeader :title="t('enrich.batch_title')">
      <template v-if="batch" #description
        >{{ fmtDate(batch.CreatedAt, "human", "datetime") }} ·
        {{ t(batch.Explicit ? "enrich.picked" : "enrich.matching") }}
        <span v-if="batch.DryRun">· {{ t("enrich.dry") }}</span></template
      >
      <template v-if="batch" #actions>
        <Button
          v-if="batch.State === 'running'"
          variant="outline"
          :disabled="busy || readOnly"
          @click="action('pause')"
          >{{ t("enrich.pause") }}</Button
        >
        <Button v-if="batch.State === 'paused'" :disabled="busy || readOnly" @click="action('resume')">{{
          t("enrich.resume")
        }}</Button>
        <Button
          v-if="['running', 'paused'].includes(batch.State)"
          variant="outline"
          :disabled="busy || readOnly"
          @click="action('cancel')"
          >{{ t("enrich.cancel") }}</Button
        >
        <Button v-if="renames.length" :disabled="busy || readOnly" @click="action('accept')">{{
          t("enrich.accept")
        }}</Button>
      </template>
    </AppPageHeader>
    <p v-if="error" role="alert">
      {{ t(error) }} <Button variant="outline" @click="load">{{ t("global.retry") }}</Button>
    </p>
    <p v-else-if="!batch" role="status">{{ t("global.loading") }}</p>
    <template v-if="batch">
      <section class="space-y-3 rounded-lg border bg-card p-5" aria-live="polite">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="text-lg font-semibold">{{ t("enrich.state." + batch.State) }}</h2>
          <span>{{ t("enrich.progress", { done, total: batch.Total }) }}</span>
        </div>
        <progress
          class="h-2 w-full accent-primary"
          :aria-label="t('enrich.batch_title')"
          :value="done"
          :max="batch.Total"
        />
        <div class="flex flex-wrap items-center gap-3 text-sm">
          <Badge v-for="(count, state) in batch.Counts" :key="state" variant="secondary"
            >{{ t(batch.DryRun && state === "waiting" ? "enrich.preview_waiting" : "enrich.state." + state) }} ·
            {{ count }}</Badge
          >
          <span>{{ t("enrich.cost", { amount: cost(batch) }) }}</span>
          <span v-if="batch.UnknownCosts">{{ t("enrich.unknown", { count: batch.UnknownCosts }) }}</span>
          <span v-if="questions.length">{{ t("enrich.open_questions", { count: questions.length }) }}</span>
        </div>
        <p v-if="batch.PauseReason">{{ t(problem(batch.PauseReason)) }}</p>
        <p v-if="owner && batch.DryRun">
          {{ t("enrich.comparison", { agreed: batch.Agreed, different: batch.Different }) }}
        </p>
      </section>
      <h2 class="mb-2 mt-6 text-lg font-semibold">{{ t("enrich.items") }}</h2>
      <ul class="divide-y rounded-lg border bg-card">
        <li v-for="row in runs" :key="row.ID" class="flex flex-wrap items-baseline justify-between gap-2 p-4">
          <div class="min-w-0 space-y-1 [overflow-wrap:anywhere]">
            <NuxtLink
              v-if="row.EntityID"
              class="font-medium underline"
              :to="{ path: '/item/' + row.EntityID, query: { run: row.ID }, hash: '#enrichment' }"
              >{{ row.EntityName }}</NuxtLink
            >
            <span v-else>{{ t("enrich.removed_item") }}</span>
            <p v-if="row.SkipReason">{{ row.SkipReason }}</p>
            <p v-if="owner && batch.DryRun && row.Outcome" class="text-sm">
              {{
                t("enrich.comparison", { agreed: outcome(row)?.agreed ?? 0, different: outcome(row)?.different ?? 0 })
              }}
            </p>
            <p v-if="!batch.DryRun" class="text-sm text-muted-foreground">{{ results(row) }}</p>
          </div>
          <div class="flex flex-wrap items-center gap-3 text-sm">
            <span>{{ t("enrich.cost", { amount: cost(row) }) }}</span><span v-if="row.UnknownCosts">{{
              t("enrich.unknown", { count: row.UnknownCosts })
            }}</span
            ><Badge variant="secondary">{{
              t(batch.DryRun && row.State === "waiting" ? "enrich.preview_waiting" : "enrich.state." + row.State)
            }}</Badge>
          </div>
        </li>
      </ul>
      <div v-if="pages > 1" class="mt-4 flex flex-wrap items-center justify-between gap-2">
        <Button variant="outline" :disabled="page === 1" @click="changePage(page - 1)">{{
          t("enrich.previous")
        }}</Button>
        {{ t("enrich.page", { page, total: pages }) }}
        <Button variant="outline" :disabled="page >= pages" @click="changePage(page + 1)">{{
          t("enrich.next")
        }}</Button>
      </div>
    </template>
  </BaseContainer>
</template>
