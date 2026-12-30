<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiInbox from "~icons/mdi/inbox";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseContainer from "~/components/Base/Container.vue";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { Textarea } from "~/components/ui/textarea";
  import type { InboxAction, InboxEntry, InboxEvidence } from "~~/lib/api/types/data-contracts";

  definePageMeta({ middleware: ["auth"] });
  const { t } = useI18n();
  usePageTitle(() => t("inbox.title"));
  const api = useUserApi();
  const { sources, filter, filtered, counts, entries, failed, notice, busy, draft, validNote, readOnly, act, load } =
    useInbox();

  const confirm = useConfirm();
  async function choose(entry: InboxEntry, action: InboxAction) {
    if (action.kind === "discard") {
      const result = await confirm.open({
        title: t("inbox.actions.discard"),
        message: t("inbox.discard_confirm"),
        tone: "destructive",
      });
      if (result.isCanceled || !entries.value?.includes(entry)) return;
    }
    await act(entry, action);
  }
  function statement(entry: InboxEntry) {
    if (entry.id.startsWith("duplicate:")) return t("inbox.duplicate");
    if (entry.source === "warranty") return t("inbox.expires", { date: entry.statement });
    if (entry.source === "capture") return t("inbox.review", { task: t("capture." + entry.statement) });
    return entry.statement;
  }
  function evidenceLink(itemId: string, source: InboxEvidence) {
    if (source.attachmentId && itemId) return api.authURL(`/entities/${itemId}/attachments/${source.attachmentId}`);
    if (/^https?:\/\//i.test(source.url)) return source.url;
  }
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <AppPageHeader :title="t('inbox.title')" class="mb-0">
        <template #description>{{ t("inbox.description") }}</template>
      </AppPageHeader>
      <div v-if="entries" role="group" :aria-label="t('inbox.filter')" class="flex flex-wrap gap-2">
        <Button
          v-for="key in sources"
          :key="key"
          size="sm"
          :variant="filter === key ? 'default' : 'outline'"
          :aria-pressed="filter === key"
          @click="filter = key"
          >{{ t("inbox.groups." + key) }} <span class="tabular-nums">{{ counts[key] }}</span></Button
        >
      </div>
      <p v-if="notice" role="alert" class="text-sm font-medium">
        {{ t(notice) }}
      </p>
      <p v-if="failed" role="alert" class="text-sm text-destructive">
        {{ t("inbox.load_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ t("components.overview.retry") }}</Button>
      </p>
      <p v-else-if="!entries" role="status">{{ t("global.loading") }}</p>
      <Card
        v-else-if="!filtered.length"
        role="status"
        class="flex flex-col items-center gap-3 border py-12 text-center"
      >
        <MdiInbox aria-hidden="true" class="size-9 text-muted-foreground" />
        {{ t(filter === "all" ? "inbox.empty" : "inbox.filtered_empty") }}
      </Card>
      <ul v-else class="space-y-3">
        <li v-for="entry in filtered" :key="entry.id">
          <Card class="space-y-3 border p-4 [overflow-wrap:anywhere] sm:p-5">
            <div>
              <p class="text-sm text-muted-foreground">
                {{ t(entry.id.startsWith("duplicate:") ? "inbox.groups.enrichment" : "inbox.sources." + entry.source) }}
              </p>
              <h2 class="text-lg font-semibold">
                <NuxtLink :to="'/item/' + entry.itemId" class="underline-offset-4 hover:underline">{{
                  entry.itemName || t("inbox.withheld")
                }}</NuxtLink>
              </h2>
            </div>
            <div class="space-y-1">
              <p>{{ statement(entry) }}</p>
              <p
                v-if="
                  entry.detail ||
                  (entry.source === 'enrichment' && !entry.actions.some(action => action.href?.endsWith('#enrichment')))
                "
                class="whitespace-pre-wrap font-medium"
              >
                {{
                  entry.source === "garage" ? t("inbox.stages." + entry.detail) : entry.detail || t("inbox.withheld")
                }}
              </p>
            </div>
            <div v-if="entry.evidence.length" class="flex flex-wrap items-baseline gap-x-3 text-sm">
              <span class="text-muted-foreground">{{ t("inbox.evidence") }}</span>
              <template v-for="(source, index) in entry.evidence" :key="index">
                <a
                  v-if="evidenceLink(entry.itemId, source)"
                  :href="evidenceLink(entry.itemId, source)"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="underline underline-offset-4"
                  >{{ source.label }}</a
                >
                <span v-else>{{ source.label }}</span>
              </template>
            </div>
            <p v-if="entry.actions.some(action => action.kind === 'dismiss')" class="text-sm text-muted-foreground">
              {{ t("inbox.shared") }}
            </p>
            <p v-if="entry.actions.some(action => action.kind === 'snooze')" class="text-sm text-muted-foreground">
              {{ t("inbox.snooze_shared") }}
            </p>
            <form v-if="draft?.id === entry.id" class="space-y-2" @submit.prevent="act(entry, draft.action)">
              <label :for="entry.id" class="text-sm font-medium">{{ t("inbox.note") }}</label>
              <Textarea :id="entry.id" v-model="draft.note" required :disabled="busy" />
              <div class="flex gap-2">
                <Button type="submit" :disabled="busy || readOnly || !validNote">{{ t(draft.action.label) }}</Button>
                <Button type="button" variant="outline" :disabled="busy" @click="draft = undefined">{{
                  t("global.cancel")
                }}</Button>
              </div>
            </form>
            <div v-else class="flex flex-wrap gap-2">
              <Button
                v-for="(action, index) in entry.actions"
                :key="action.id"
                :variant="index === 0 ? 'default' : 'outline'"
                :disabled="busy || (readOnly && action.kind !== 'open')"
                @click="choose(entry, action)"
                >{{ t(action.label) }}</Button
              >
            </div>
          </Card>
        </li>
      </ul>
    </BaseContainer>
  </div>
</template>
