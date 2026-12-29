<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { describeHistory } from "~/lib/ai-settings";
  import type { AiAudit, AiSettings, GroupMemberSummary } from "~/lib/api/types/data-contracts";

  const props = defineProps<{ rows: AiAudit[]; draft: AiSettings; members: GroupMemberSummary[] }>();
  const { t, te } = useI18n();
  const who = (id: string) => {
    const m = props.members.find(x => x.id === id);
    return m ? m.name || m.email : t("ai.former_member");
  };
  const lines = computed(() =>
    props.rows.map(a => ({
      ...describeHistory(a, props.draft, t, te),
      when: fmtDate(a.at * 1000, "human", "datetime"),
      who: who(a.actor),
    }))
  );
</script>
<template>
  <details data-ai-history>
    <summary>{{ t("ai.history") }}</summary>
    <p v-if="!lines.length">{{ t("ai.history_empty") }}</p>
    <ul v-else class="grid grid-cols-1 gap-1 py-2 text-sm">
      <li v-for="(l, i) in lines" :key="i" :class="l.rejected ? 'text-muted-foreground' : ''">
        {{ l.what }} <small>{{ l.who }} · {{ l.when }}</small>
      </li>
    </ul>
    <small>{{ t("ai.history_note") }}</small>
  </details>
</template>
