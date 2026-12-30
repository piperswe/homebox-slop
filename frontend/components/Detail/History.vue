<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import DateTime from "@/components/global/DateTime.vue";
  import { Badge } from "~/components/ui/badge";
  import { Button } from "~/components/ui/button";
  import {
    actorKind,
    groupChanges,
    historyLabel,
    historyValue,
    isEvent,
    type HistoryChange,
    type HistoryText,
  } from "~/lib/item-history";

  const props = defineProps<{ itemId: string; active: boolean }>();
  const { items } = useUserApi();
  const { t, te } = useI18n();

  const changes = shallowRef<HistoryChange[]>([]);
  const cursor = ref("");
  const busy = ref(false);
  const failed = ref(false);
  const loaded = ref(false);
  const retryCursor = ref("");
  // A reply that arrives after the item changed, or after a newer request,
  // is dropped.
  let request = 0;

  async function load(after = "") {
    const mine = ++request;
    const id = props.itemId;
    busy.value = true;
    failed.value = false;
    retryCursor.value = after;
    try {
      const result = await items.history(id, after);
      if (mine !== request) return;
      if (result.error || !result.data) {
        failed.value = true;
        return;
      }
      const seen = new Map<string, HistoryChange>();
      for (const row of [...(after ? changes.value : []), ...(result.data.changes as HistoryChange[])])
        seen.set(row.id, row);
      changes.value = [...seen.values()];
      cursor.value = result.data.nextCursor || "";
      loaded.value = true;
    } catch {
      if (mine === request) failed.value = true;
    } finally {
      if (mine === request) busy.value = false;
    }
  }

  // The tab is opened after the item was edited more often than before, so
  // each time it is shown the first page is read again.
  watch(
    [() => props.itemId, () => props.active],
    ([id, active], previous) => {
      if (id !== previous?.[0]) {
        request++;
        changes.value = [];
        cursor.value = "";
        loaded.value = false;
        failed.value = false;
        busy.value = false;
      }
      if (active) void load();
    },
    { immediate: true }
  );
  onPageRefresh(() => (props.active ? load() : Promise.resolve()));

  const route = useRoute();
  const filter = computed(() => (typeof route.query.historyRun === "string" ? route.query.historyRun : ""));
  const groups = computed(() =>
    groupChanges(changes.value.filter(row => !filter.value || row.actor.runId === filter.value))
  );

  function label(change: HistoryChange) {
    const found = historyLabel(change);
    if ("text" in found) return found.text;
    return te(found.key) ? t(found.key) : found.fallback;
  }
  function shown(value: HistoryText) {
    if (!value) return "";
    return "text" in value ? value.text : t(value.key);
  }
  /** The name an event is about: the tag, the file, the other item. */
  function subject(change: HistoryChange) {
    return change.refLabel || shown(historyValue(change, "new")) || shown(historyValue(change, "old"));
  }
</script>

<template>
  <section class="space-y-3 rounded-lg border bg-card p-4 sm:p-5" :aria-label="$t('item_history.title')">
    <h2 class="text-lg font-semibold">{{ $t("item_history.title") }}</h2>
    <NuxtLink v-if="filter" class="underline" :to="{ query: { tab: 'history' } }">{{ $t("enrich.changes") }}</NuxtLink>
    <ol v-if="groups.length" class="space-y-3">
      <li v-for="group in groups" :key="group.id" class="rounded-md border p-3" data-testid="history-group">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <span class="break-words font-medium" data-testid="history-actor">{{
              group.actor.label || $t("item_history.actors." + actorKind(group.actor))
            }}</span>
            <Badge variant="secondary">{{ $t("item_history.actors." + actorKind(group.actor)) }}</Badge>
            <NuxtLink
              v-if="group.actor.runId"
              data-testid="history-run"
              :to="{ query: { run: group.actor.runId }, hash: '#enrichment' }"
              ><Badge variant="outline" class="underline">{{ $t("item_history.run") }}</Badge></NuxtLink
            >
            <NuxtLink
              v-if="group.actor.runId && group.actor.attemptId"
              class="underline"
              :to="{ query: { run: group.actor.runId, attempt: group.actor.attemptId }, hash: '#transcript' }"
              >{{ $t("enrich.transcript") }}</NuxtLink
            >
            <Badge v-if="group.imported" variant="outline">{{ $t("item_history.imported") }}</Badge>
          </div>
          <time
            :datetime="new Date(group.at).toISOString()"
            :title="fmtDate(group.at, 'human', 'datetime')"
            class="text-sm text-muted-foreground"
          >
            <DateTime :date="group.at" format="relative" datetime-type="time" />
          </time>
        </div>
        <ul class="mt-2 space-y-1">
          <li
            v-for="change in group.changes"
            :key="change.id"
            class="flex flex-wrap items-baseline gap-x-2 break-words text-sm"
            data-testid="history-row"
          >
            <span class="font-medium">{{ label(change) }}</span>
            <span v-if="change.masked" class="text-muted-foreground">{{ $t("item_history.hidden") }}</span>
            <span v-else-if="isEvent(change)">{{ subject(change) }}</span>
            <template v-else>
              <template v-if="historyValue(change, 'old')">
                <span class="sr-only">{{ $t("item_history.was") }}</span>
                <s class="text-muted-foreground">{{ shown(historyValue(change, "old")) }}</s>
              </template>
              <template v-if="historyValue(change, 'new')">
                <span class="sr-only">{{ $t("item_history.now") }}</span>
                <span>{{ shown(historyValue(change, "new")) }}</span>
              </template>
              <span v-else-if="historyValue(change, 'old')" class="text-muted-foreground">{{
                $t("item_history.cleared")
              }}</span>
              <span v-else class="text-muted-foreground">{{ $t("item_history.changed") }}</span>
            </template>
          </li>
        </ul>
      </li>
    </ol>
    <p v-else-if="loaded && !failed && !cursor" data-testid="history-empty">{{ $t("item_history.empty") }}</p>
    <p v-if="busy" role="status">{{ $t("global.loading") }}</p>
    <div v-else-if="failed" role="alert">
      {{ $t("item_history.failed") }}
      <Button variant="outline" @click="load(retryCursor)">{{ $t("global.retry") }}</Button>
    </div>
    <Button v-else-if="cursor" variant="outline" @click="load(cursor)">{{ $t("item_history.load_more") }}</Button>
  </section>
</template>
