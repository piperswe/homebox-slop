<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { toggled } from "~/lib/form-select";
  import { evidenceFeature, testFeatureKey, describeCost, describeOutcome, formatDuration } from "~/lib/ai-settings";
  import type { AiEvidence, AiProfile, AiRequirement } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    requirements: AiRequirement[];
    unavailable: string[];
    /** Profiles whose use and provider fit a feature. */
    candidates: (feature: string) => AiProfile[];
    endpoint: (profile: AiProfile) => string;
    results: AiEvidence[];
    tested: string;
    dirty: boolean;
    busy: boolean;
  }>();
  const emit = defineEmits<{
    run: [ids: string[], feature: string];
    costs: [];
  }>();
  const { t, te } = useI18n();
  const tests = computed(() => props.requirements.filter(r => evidenceFeature(r.feature) === r.feature));
  const usable = (f: string) => !props.unavailable.includes(f) && props.candidates(f).length > 0;
  const feature = ref("");
  const chosen = ref<string[]>([]);
  // Start on a feature that can actually be tested, and move off one that no longer can.
  watchEffect(() => {
    if (feature.value && usable(feature.value)) return;
    feature.value = tests.value.find(r => usable(r.feature))?.feature ?? feature.value;
  });
  const offered = computed(() => (feature.value ? props.candidates(feature.value) : []));
  watch(
    [feature, offered],
    () => {
      chosen.value = chosen.value.filter(id => offered.value.some(p => p.id === id));
      if (!chosen.value.length && offered.value.length === 1) chosen.value = [offered.value[0]!.id];
    },
    { immediate: true }
  );
  const needs = (f: string) =>
    (tests.value.find(r => r.feature === f)?.operations ?? [])
      .map(op => (te("ai.operations." + op) ? t("ai.operations." + op) : op))
      .join(" / ");
  const why = computed(() => {
    if (props.dirty) return t("ai.test.save_first");
    if (!chosen.value.length) return t("ai.test.choose");
    if (chosen.value.length > 5) return t("ai.test.too_many");
    return "";
  });
  const signal = (s: string) => (te("ai.signals." + s) ? t("ai.signals." + s) : s);
  const name = (id: string) => tests.value.flatMap(r => props.candidates(r.feature)).find(p => p.id === id)?.name ?? "";
</script>
<template>
  <Card id="ai-test" class="grid min-w-0 grid-cols-1 gap-3 p-5" data-ai-test>
    <h3>{{ t("ai.probes") }}</h3>
    <p>{{ t("ai.probe_help") }}</p>
    <template v-if="feature">
      <label
        >{{ t("ai.task")
        }}<FormSelect
          v-model="feature"
          :options="
            tests.map(r => ({
              value: r.feature,
              label: usable(r.feature)
                ? t('ai.features.' + testFeatureKey(r.feature))
                : t('ai.test.feature_unusable', {
                    feature: t('ai.features.' + testFeatureKey(r.feature)),
                    reason: unavailable.includes(r.feature) ? t('ai.test.no_driver') : t('ai.test.no_profile'),
                  }),
              disabled: !usable(r.feature),
            }))
          "
      /></label>
      <fieldset class="grid grid-cols-1 gap-2">
        <legend class="text-sm font-medium">{{ t("ai.test.profiles") }}</legend>
        <label v-for="p in offered" :key="p.id" class="flex items-start gap-2"
          ><Checkbox
            class="mt-0.5"
            :model-value="chosen.includes(p.id)"
            @update:model-value="chosen = toggled(chosen, p.id, $event === true)"
          />
          <span
            >{{ p.name }} <small>{{ p.model }} · {{ endpoint(p) }}</small></span
          ></label
        >
      </fieldset>
      <div class="flex flex-wrap items-center gap-2">
        <Button variant="outline" :disabled="busy || !!why" @click="emit('run', [...chosen], feature)">{{
          t(chosen.length > 1 ? "ai.compare" : "ai.probe")
        }}</Button>
        <small>{{ why || t("ai.test.asks_first") }}</small>
      </div>
    </template>
    <p v-else>
      {{
        t("ai.test.nothing", {
          use: tests.map(r => needs(r.feature))[0] ?? "",
        })
      }}
    </p>

    <div v-if="results.length" class="overflow-auto" data-ai-test-results>
      <h4>
        {{ t("ai.test.results", { feature: t("ai.features." + testFeatureKey(tested)) }) }}
      </h4>
      <table class="w-full text-sm">
        <thead>
          <tr>
            <th v-for="k in ['profile', 'result', 'checked', 'time', 'requests', 'tokens', 'cost']" :key="k">
              {{ t("ai.test.col." + k) }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="e in results" :key="e.profile">
            <td>{{ name(e.profile) }}</td>
            <td class="min-w-48 !whitespace-normal" :class="e.status === 'supported' ? '' : 'text-destructive'">
              {{ describeOutcome(e, t, te) }}
              <small v-if="e.servedModel">{{ t("ai.served", { model: e.servedModel }) }}</small>
            </td>
            <td class="!whitespace-normal">
              {{ e.signals?.map(signal).join(", ") || "—" }}
              <template v-if="e.dimensions"> · {{ t("ai.test.dimensions", { n: e.dimensions }) }}</template>
            </td>
            <td>{{ e.attempts ? formatDuration(e.latencyMs) : "—" }}</td>
            <td>{{ e.attempts }}</td>
            <td>
              {{ e.attempts ? t("ai.test.tokens", { input: e.inputTokens, output: e.outputTokens }) : "—" }}
            </td>
            <td class="!whitespace-normal">{{ e.attempts ? describeCost(e, t) : "—" }}</td>
          </tr>
        </tbody>
      </table>
      <p v-if="results.some(e => ['unpriced', 'budget'].includes(e.status))" data-ai-test-costs>
        <Button variant="link" class="h-auto p-0" @click="emit('costs')">{{ t("ai.open_costs") }}</Button>
      </p>
    </div>
  </Card>
</template>
