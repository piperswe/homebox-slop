<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { featureKey, formatDuration, formatMicros } from "~/lib/ai-settings";
  import type { AiSettings, AiUsage, GroupMemberSummary } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    rows: AiUsage[];
    draft: AiSettings;
    members: GroupMemberSummary[];
    busy: boolean;
    loading: boolean;
    error: string;
  }>();
  const emit = defineEmits<{ filter: [from: string, to: string, member: string] }>();
  const { t, te } = useI18n();
  // The page keeps the filters with the rows, so the two cannot disagree after a tab switch.
  const from = defineModel<string>("from", { required: true });
  const to = defineModel<string>("to", { required: true });
  const member = defineModel<string>("member", { required: true });
  const feature = (f: string) =>
    te("ai.features." + featureKey(f)) ? t("ai.features." + featureKey(f)) : t("ai.usage_features." + f, f);
  const source = (id: string) =>
    props.draft.profiles.find(p => p.id === id)?.name ??
    props.draft.connections.find(c => c.id === id)?.name ??
    t("ai.usage_table.removed");
  const columns = ["day", "feature", "profile", "sent", "tokens", "cost", "time"];
  /** The few things worth knowing about a row's requests, and nothing when all went well. */
  function detail(u: AiUsage) {
    const parts: string[] = [];
    if (u.retries) parts.push(t("ai.usage_table.sent_detail_retries", { n: u.retries }));
    if (u.errors) parts.push(t("ai.usage_table.sent_detail_errors", { n: u.errors }));
    if (u.reserved !== u.attempts) parts.push(t("ai.usage_table.sent_detail_reserved", { n: u.reserved }));
    return parts.join(" · ");
  }
  function costDetail(u: AiUsage) {
    const parts: string[] = [];
    if (u.estimatedMicros) parts.push(t("ai.usage_table.cost_estimated", { amount: formatMicros(u.estimatedMicros) }));
    const unknown = u.unknownCost + u.unsettled;
    if (unknown) parts.push(t("ai.usage_table.cost_unknown", { n: unknown }));
    return parts.join(" · ");
  }
  // A row where no request had a known cost is not free.
  function cost({ costMicros, attempts, unknownCost, unsettled }: AiUsage) {
    const unknown = unknownCost + unsettled;
    return unknown && unknown >= attempts && !costMicros ? t("ai.test.no_price") : formatMicros(costMicros);
  }
</script>
<template>
  <Card id="ai-usage" class="grid min-w-0 grid-cols-1 gap-3 p-5" data-ai-usage>
    <h3>{{ t("ai.usage") }}</h3>
    <p>{{ t("ai.usage_help") }}</p>
    <form class="flex flex-wrap items-end gap-3" @submit.prevent="emit('filter', from, to, member)">
      <label>{{ t("ai.from") }}<input v-model="from" type="date" data-field="from" /></label>
      <label>{{ t("ai.to") }}<input v-model="to" type="date" data-field="to" /></label>
      <label class="min-w-40"
        >{{ t("ai.principal")
        }}<FormSelect
          v-model="member"
          :options="[
            { value: '', label: t('ai.everyone') },
            ...members.map(m => ({ value: m.id, label: m.name || m.email })),
          ]"
      /></label>
      <Button variant="outline" type="submit" :disabled="busy">{{ t("ai.filter") }}</Button>
    </form>
    <p v-if="loading" role="status">{{ t("global.loading") }}</p>
    <p v-else-if="error" role="alert">{{ error }}</p>
    <div v-else-if="rows.length" class="overflow-auto">
      <table class="w-full text-sm">
        <thead>
          <tr>
            <th v-for="k in columns" :key="k">{{ t("ai.usage_table." + k) }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(u, i) in rows" :key="i">
            <td>{{ fmtDate(u.day) }}</td>
            <td>{{ feature(u.feature) }}</td>
            <td>{{ source(u.profile) }}</td>
            <td class="min-w-28 !whitespace-normal">
              {{ u.attempts }}
              <small v-if="detail(u)" class="block">{{ detail(u) }}</small>
            </td>
            <td>{{ t("ai.test.tokens", { input: u.inputTokens, output: u.outputTokens }) }}</td>
            <td class="min-w-40 !whitespace-normal" data-ai-usage-cost>
              {{ cost(u) }}
              <small v-if="costDetail(u)" class="block">{{ costDetail(u) }}</small>
            </td>
            <td>{{ formatDuration(u.latencyMs) }}</td>
          </tr>
        </tbody>
      </table>
      <small>{{ t("ai.usage_table.legend") }}</small>
    </div>
    <p v-else>{{ t("ai.no_usage") }}</p>
  </Card>
</template>
