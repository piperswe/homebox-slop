<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import type { EnrichQuestion } from "~/lib/api/types/data-contracts";
  import { read, problem } from "./shared";
  const props = defineProps<{ question: EnrichQuestion }>();
  const emit = defineEmits<{ answered: [] }>();
  const { t } = useI18n();
  const { tenant, readOnly } = useGarageContext();
  const api = useUserApi(null);
  const choices = computed(() => (props.question.Choices ?? []) as { ID: string; Label: string }[]);
  const evidence = computed(
    () =>
      (props.question.Evidence ?? []) as {
        url?: string;
        title?: string;
        field?: string;
        kind: string;
        note?: string;
        attachmentId?: string;
      }[]
  );
  const note = ref(""),
    busy = ref(false),
    error = ref("");
  function shown(value: unknown) {
    return value == null ? t("enrich.withheld") : typeof value === "string" ? value : JSON.stringify(value);
  }
  async function answer(choice: string) {
    if (!tenant.value || busy.value) return;
    busy.value = true;
    error.value = "";
    try {
      read(await api.enrich.answer(tenant.value, props.question.ID, { choice, note: note.value }));
      emit("answered");
    } catch (e) {
      error.value = problem(e);
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <section class="space-y-3 rounded-lg border border-primary/30 bg-muted/50 p-4 [overflow-wrap:anywhere]">
    <h3 class="font-semibold">{{ question.Prompt }}</h3>
    <dl class="grid gap-3 sm:grid-cols-2">
      <div>
        <dt class="text-sm text-muted-foreground">{{ t("enrich.current") }}</dt>
        <dd>{{ shown(question.Current) }}</dd>
      </div>
      <div>
        <dt class="text-sm text-muted-foreground">{{ t("enrich.proposed") }}</dt>
        <dd class="font-medium">{{ shown(question.Proposed) }}</dd>
      </div>
    </dl>
    <div v-if="evidence.length" class="text-sm">
      <strong>{{ t("enrich.evidence") }}</strong>
      <ul>
        <li v-for="(source, i) in evidence" :key="i">
          <a
            v-if="source.url && /^https?:\/\//i.test(source.url)"
            :href="source.url"
            class="underline"
            target="_blank"
            rel="noreferrer"
            >{{ source.title || source.url }}</a
          >
          <a
            v-else-if="source.attachmentId"
            :href="api.authURL('/entities/' + question.EntityID + '/attachments/' + source.attachmentId)"
            class="underline"
            target="_blank"
            rel="noreferrer"
            >{{ source.title || t("enrich.attachment") }}</a
          >
          <span v-else>{{
            source.title || (source.field ? t("enrich.field", { field: source.field }) : source.kind)
          }}</span>
          {{ source.note }}
        </li>
      </ul>
    </div>
    <Input v-model="note" :aria-label="t('enrich.note')" :placeholder="t('enrich.note')" />
    <div class="flex flex-wrap gap-2">
      <Button
        v-for="(choice, i) in choices"
        :key="choice.ID"
        :variant="i ? 'outline' : 'default'"
        :disabled="busy || readOnly"
        @click="answer(choice.ID)"
        >{{ choice.Label }}</Button
      >
    </div>
    <p v-if="error" role="alert">{{ t(error) }}</p>
  </section>
</template>
