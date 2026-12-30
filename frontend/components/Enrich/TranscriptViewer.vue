<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { EnrichTranscriptEvent } from "~/lib/api/types/data-contracts";
  import { read, problem } from "./shared";
  const props = defineProps<{ attemptId: string }>();
  const { t, te } = useI18n();
  const { tenant, session } = useGarageContext();
  const api = useUserApi(null);
  const events = shallowRef<EnrichTranscriptEvent[]>();
  const error = ref("");
  const root = ref<HTMLElement>();
  watch(
    [tenant, session, () => props.attemptId],
    async ([id, , attempt], _, cleanup) => {
      events.value = undefined;
      error.value = "";
      if (!id) return;
      const request = new AbortController();
      cleanup(() => request.abort());
      try {
        const rows = read(await api.enrich.transcript(id, attempt, {}, request.signal));
        if (request.signal.aborted) return;
        events.value = rows ?? [];
        await nextTick();
        root.value?.focus();
      } catch (e) {
        if (!request.signal.aborted) error.value = problem(e);
      }
    },
    { immediate: true }
  );
  function content(event: EnrichTranscriptEvent) {
    if (!event.Payload) return t("enrich.withheld");
    const { text, at, kind, restricted, ...extra } = event.Payload as {
      text?: string;
      at?: string;
      kind?: string;
      restricted?: boolean;
    };
    return [text, Object.keys(extra).length ? JSON.stringify(extra, null, 2) : ""].filter(Boolean).join("\n");
  }
</script>
<template>
  <section
    id="transcript"
    ref="root"
    tabindex="-1"
    data-testid="transcript"
    class="min-w-0 space-y-3 rounded-lg border bg-card p-4"
  >
    <h3 class="font-semibold">{{ t("enrich.events") }}</h3>
    <p v-if="error" role="alert">{{ t(error) }}</p>
    <p v-else-if="!events">{{ t("global.loading") }}</p>
    <p v-else-if="!events.length">{{ t("enrich.no_events") }}</p>
    <ol class="divide-y">
      <li v-for="event in events" :key="event.Position" class="space-y-1 py-3">
        <p class="text-xs text-muted-foreground">
          {{ fmtDate(event.CreatedAt, "human", "datetime") }} · {{ t("enrich.size", { size: event.Size }) }}
        </p>
        <component :is="event.Kind.startsWith('tool') ? 'details' : 'div'">
          <component :is="event.Kind.startsWith('tool') ? 'summary' : 'h4'" class="font-medium">{{
            te("enrich.event." + event.Kind) ? t("enrich.event." + event.Kind) : event.Kind
          }}</component>
          <pre class="mt-1 whitespace-pre-wrap text-sm [overflow-wrap:anywhere]">{{ content(event) }}</pre>
        </component>
      </li>
    </ol>
  </section>
</template>
