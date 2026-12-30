<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiInbox from "~icons/mdi/inbox";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseContainer from "~/components/Base/Container.vue";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { Textarea } from "~/components/ui/textarea";
  import type { InboxEvidence } from "~~/lib/api/types/data-contracts";

  definePageMeta({ middleware: ["auth"] });
  const { t } = useI18n();
  usePageTitle(() => t("inbox.title"));
  const api = useUserApi();
  const { entries, failed, notice, busy, draft, validNote, readOnly, act, load } = useInbox();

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
      <p v-if="notice" role="alert" class="text-sm font-medium">
        {{ t(notice) }}
      </p>
      <p v-if="failed" role="alert" class="text-sm text-destructive">
        {{ t("inbox.load_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ t("components.overview.retry") }}</Button>
      </p>
      <p v-else-if="!entries" role="status">{{ t("global.loading") }}</p>
      <Card v-else-if="!entries.length" role="status" class="flex flex-col items-center gap-3 border py-12 text-center">
        <MdiInbox aria-hidden="true" class="size-9 text-muted-foreground" />
        {{ t("inbox.empty") }}
      </Card>
      <ul v-else class="space-y-3">
        <li v-for="entry in entries" :key="entry.id">
          <Card class="space-y-3 border p-4 [overflow-wrap:anywhere] sm:p-5">
            <div>
              <p class="text-sm text-muted-foreground">
                {{ t("inbox.sources." + entry.source) }}
              </p>
              <h2 class="text-lg font-semibold">
                <NuxtLink :to="'/item/' + entry.itemId" class="underline-offset-4 hover:underline">{{
                  entry.itemName || t("inbox.withheld")
                }}</NuxtLink>
              </h2>
            </div>
            <div class="space-y-1">
              <p>{{ entry.statement }}</p>
              <p
                v-if="
                  entry.detail ||
                  (entry.source === 'enrichment' && !entry.actions.some(action => action.href?.endsWith('#enrichment')))
                "
                class="whitespace-pre-wrap font-medium"
              >
                {{ entry.detail || t("inbox.withheld") }}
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
                :disabled="busy || (readOnly && ['answer', 'dismiss'].includes(action.kind))"
                @click="act(entry, action)"
                >{{ t(action.label) }}</Button
              >
            </div>
          </Card>
        </li>
      </ul>
    </BaseContainer>
  </div>
</template>
