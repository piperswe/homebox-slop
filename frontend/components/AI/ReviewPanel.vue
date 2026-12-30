<script setup lang="ts">
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { toggled } from "~/lib/form-select";
  import { featureKey, describeBlocker, describeChange, type Place } from "~/lib/ai-settings";
  import type { AiImpact, AiSettings } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    impact: AiImpact;
    draft: AiSettings;
    /** What is published now, for showing old values. */
    published?: AiSettings;
    /** Whether the saved draft differs from what is published. */
    unpublished?: boolean;
    busy: boolean;
    reactivated: string[];
  }>();
  const emit = defineEmits<{ apply: [approve: string[], clear: boolean]; cancel: []; go: [place: Place] }>();
  const { t, te } = useI18n();
  const approved = ref<string[]>([]);
  const clear = ref(false);
  const confirmDisabled = ref(false);
  const label = (f: string) => t("ai.features." + featureKey(f));
  const blockers = computed(() => props.impact.blocked.map(code => describeBlocker(code, props.draft, t, te)));
  const changes = computed(() =>
    (props.impact.changes ?? []).map(c =>
      // A rollback publishes an earlier revision, whose settings come with the review.
      describeChange(c, t, te, props.published, props.impact.rollback ? props.impact.restores : props.draft)
    )
  );
  const pending = computed(() => props.impact.flows.filter(f => f.changed));
  const ready = computed(
    () =>
      !props.impact.blocked.length &&
      (!props.impact.disabled.length || confirmDisabled.value) &&
      (!props.impact.purge.length || clear.value) &&
      pending.value.every(f => approved.value.includes(f.digest))
  );
  const waiting = computed(() => {
    if (props.impact.blocked.length) return t("ai.review.waiting_blocked");
    if (!ready.value) return t("ai.review.waiting_boxes");
    return "";
  });
  const profile = (id: string) => props.draft.profiles.find(p => p.id === id)?.name ?? "";
</script>
<template>
  <Card id="ai-impact" tabindex="-1" class="grid grid-cols-1 gap-4 p-5" data-ai-review>
    <div>
      <h3>
        {{
          impact.rollback ? t("ai.review.rollback_title", { revision: impact.rollbackRevision }) : t("ai.review.title")
        }}
      </h3>
      <p>
        {{
          impact.rollback
            ? t("ai.review.rollback_intro", { revision: impact.rollbackRevision, next: impact.to })
            : impact.from
              ? t("ai.review.intro", { from: impact.from, next: impact.to })
              : t("ai.review.first_intro", { next: impact.to })
        }}
      </p>
      <p v-if="impact.rollback && unpublished" role="alert" data-ai-rollback-draft>
        {{ t("ai.review.rollback_draft", { revision: impact.rollbackRevision }) }}
      </p>
    </div>

    <div v-if="blockers.length" role="alert" class="grid grid-cols-1 gap-2 rounded-md border border-destructive/50 p-3">
      <b>{{ t("ai.blocked") }}</b>
      <ul class="grid grid-cols-1 gap-2">
        <li v-for="(b, i) in blockers" :key="i" class="flex flex-wrap items-center justify-between gap-2">
          <span>{{ b.message }}</span>
          <Button v-if="b.section" size="sm" variant="outline" @click="emit('go', b)">{{
            t("ai.review.go", { tab: t("ai." + b.section) })
          }}</Button>
        </li>
      </ul>
    </div>

    <div>
      <h4>{{ t("ai.review.changes") }}</h4>
      <ul v-if="changes.length" class="list-disc pl-5">
        <li v-for="(c, i) in changes" :key="i">{{ c }}</li>
      </ul>
      <p v-else>
        {{ impact.from ? t("ai.review.no_changes", { revision: impact.from }) : t("ai.review.no_changes_first") }}
      </p>
      <ul
        v-if="reactivated.length || impact.rebuild.length || (!impact.from && !impact.rollback)"
        class="list-disc pl-5"
      >
        <li v-if="reactivated.length">{{ t("ai.review.reactivate", { names: reactivated.join(", ") }) }}</li>
        <li v-if="impact.rebuild.length">
          {{ t("ai.review.rebuild", { features: impact.rebuild.map(label).join(", ") }) }}
        </li>
        <li v-if="!impact.from && !impact.rollback">{{ t("ai.review.defaults_stop") }}</li>
      </ul>
      <small>{{ t("ai.review.catalog_note") }}</small>
    </div>

    <div v-if="impact.disabled.length" class="grid grid-cols-1 gap-2">
      <p>{{ t("ai.will_disable") }} {{ impact.disabled.map(label).join(", ") }}</p>
      <label><Checkbox v-model="confirmDisabled" /> {{ t("ai.confirm_disabled") }}</label>
    </div>

    <div v-if="impact.flows.length" class="grid grid-cols-1 gap-2">
      <h4>{{ t("ai.review.flows") }}</h4>
      <p>{{ t("ai.sensitive") }}</p>
      <label v-for="f in impact.flows" :key="f.digest" class="flex items-start gap-3 border-t pt-3">
        <Checkbox
          v-if="f.changed"
          class="mt-0.5"
          :model-value="approved.includes(f.digest)"
          @update:model-value="approved = toggled(approved, f.digest, $event === true)"
        />
        <span
          ><b>{{ f.changed ? t("ai.approve") : t("ai.unchanged") }}</b> · {{ label(f.feature) }} ·
          {{ profile(f.profile) || f.model }}
          <small>{{ t("ai.review.sent_to", { model: f.model, endpoint: f.endpoint }) }}</small>
          <small>{{
            f.data.length
              ? t("ai.review.data", { fields: f.data.map(k => t("ai.fields." + k)).join(", ") })
              : t("ai.review.no_data")
          }}</small></span
        >
      </label>
    </div>

    <label v-if="impact.purge.length"
      ><Checkbox v-model="clear" /> {{ t("ai.purge") }} · {{ impact.purge.map(label).join(", ") }}</label
    >
    <div class="flex flex-wrap items-center gap-2">
      <Button :disabled="busy || !ready" @click="emit('apply', approved, clear)">{{
        impact.rollback ? t("ai.review.roll_back") : t("ai.apply")
      }}</Button>
      <Button variant="outline" @click="emit('cancel')">{{ t("ai.cancel") }}</Button>
      <small v-if="waiting">{{ waiting }}</small>
    </div>
  </Card>
</template>
