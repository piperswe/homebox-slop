<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { factFields, factKind, formatMicros } from "~/lib/ai-settings";
  import MoneyInput from "~/components/AI/MoneyInput.vue";
  import type { AiAnnotation } from "~/lib/api/types/data-contracts";

  /** One profile's corrections. The form is this card's own, so two cards never share what was typed. */
  const props = defineProps<{ facts: Record<string, AiAnnotation>; dirty: boolean; busy: boolean }>();
  const emit = defineEmits<{ set: [field: string, value: string, reason: string, done: () => void] }>();
  const { t, te } = useI18n();
  const field = ref("vision");
  const value = ref<string | number>("");
  const reason = ref("");
  // A number box hands back a number, and 0 is a value like any other.
  const blank = computed(() => String(value.value ?? "").trim() === "");
  // This form's own count of dollar boxes showing something that is not an amount.
  // It also keeps such a box from blocking the page's Save draft.
  const badAmounts = ref(0);
  provide("ai-money-errors", badAmounts);
  const kind = computed(() => factKind(field.value));
  const overridden = computed(() => props.facts[field.value]?.source === "override");
  watch(field, () => (value.value = ""));

  const name = (k: string) => (te("ai.facts_labels." + k) ? t("ai.facts_labels." + k) : k);
  function shown(k: string, v: string) {
    if (factKind(k) === "capability" && te("ai.capability." + v)) return t("ai.capability." + v);
    if (k.endsWith("Micros") && /^\d+$/.test(v)) return formatMicros(Number(v));
    if (factKind(k) === "date") return fmtWrittenDate(v);
    return v;
  }
  function time(unix?: number) {
    return unix ? fmtDate(unix * 1000, "human", "datetime") : "";
  }
  function send(next: string) {
    emit("set", field.value, next, reason.value.trim(), () => {
      value.value = "";
      reason.value = "";
    });
  }
</script>
<template>
  <details data-ai-overrides>
    <summary>{{ t("ai.facts") }}</summary>
    <p v-if="!Object.keys(facts).length">{{ t("ai.facts_empty") }}</p>
    <ul v-else class="grid grid-cols-1 gap-1 py-2 text-sm">
      <li v-for="(fact, k) in facts" :key="k">
        <b>{{ name(String(k)) }}</b> · {{ shown(String(k), fact.value) }}
        <small
          >{{ t("ai.fact_sources." + fact.source) }}<template v-if="fact.at"> · {{ time(fact.at) }}</template
          ><template v-if="fact.reason"> · {{ t("ai.fact_reason", { reason: fact.reason }) }}</template
          ><template v-if="fact.source === 'override' && fact.upstream">
            · {{ t("ai.fact_upstream", { value: shown(String(k), fact.upstream) }) }}</template
          ></small
        >
      </li>
    </ul>
    <h4 class="pt-2 text-sm font-semibold">{{ t("ai.override_title") }}</h4>
    <p>{{ t("ai.override_help") }}</p>
    <div class="grid grid-cols-1 gap-2 py-2 sm:grid-cols-2">
      <label
        >{{ t("ai.fact")
        }}<FormSelect
          v-model="field"
          :options="
            (['capability', 'number', 'date'] as const).flatMap(group =>
              factFields[group].map(f => ({ value: f as string, label: name(f), group: t('ai.fact_groups.' + group) }))
            )
          "
      /></label>
      <label
        >{{ t("ai.value") }}
        <FormSelect
          v-if="kind === 'capability'"
          v-model="value"
          :options="[
            { value: '', label: t('ai.choose'), disabled: true },
            ...['supported', 'unsupported', 'unknown'].map(v => ({ value: v, label: t('ai.capability.' + v) })),
          ]"
        />
        <input v-else-if="kind === 'date'" v-model="value" type="date" data-field="value" />
        <MoneyInput
          v-else-if="field.endsWith('Micros')"
          :key="field"
          :model-value="value ? Number(value) : undefined"
          field="value"
          @update:model-value="value = $event === undefined ? '' : String($event)"
        />
        <input v-else v-model="value" type="number" min="0" step="1" inputmode="numeric" data-field="value" />
        <small v-if="field.endsWith('Micros')">{{ t("ai.override_micros") }}</small>
      </label>
      <label class="sm:col-span-2"
        >{{ t("ai.reason") }}<input v-model="reason" maxlength="256" data-field="reason" />
        <small>{{ t("ai.reason_help") }}</small></label
      >
      <div class="flex flex-wrap items-center gap-2 sm:col-span-2">
        <Button
          variant="outline"
          :disabled="busy || dirty || !reason.trim() || blank || badAmounts > 0"
          @click="send(String(value))"
          >{{ t("ai.override") }}</Button
        >
        <Button variant="outline" :disabled="busy || dirty || !reason.trim() || !overridden" @click="send('')">{{
          t("ai.reset")
        }}</Button>
        <small v-if="dirty">{{ t("ai.save_before_override") }}</small>
        <small v-else-if="!reason.trim()">{{ t("ai.reason_needed") }}</small>
        <small v-else-if="!overridden">{{ t("ai.reset_none") }}</small>
      </div>
    </div>
  </details>
</template>
