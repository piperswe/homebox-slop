<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import type { ServiceRole, ServiceVisit } from "~/lib/api/types/data-contracts";
  import type { ScheduleConditionDraft } from "~/lib/garage-schedules";
  import { useI18n } from "vue-i18n";

  const props = defineProps<{ roles: ServiceRole[]; visits: ServiceVisit[]; busy: boolean }>();
  const draft = defineModel<ScheduleConditionDraft>({ required: true });
  const emit = defineEmits<{ save: []; cancel: [] }>();
  const { t } = useI18n();

  function visitChanged() {
    if (!draft.value.visitId) {
      draft.value.afterService = false;
      return;
    }
    const visit = props.visits.find(row => row.id === draft.value.visitId);
    if (visit) draft.value.date = String(visit.date).slice(0, 10);
  }
</script>

<template>
  <form class="space-y-3 rounded-lg border p-3" @submit.prevent="emit('save')">
    <div class="grid gap-2 sm:grid-cols-2">
      <label class="grid gap-1"
        >{{ t("garage.schedules.signal") }}<Input v-model="draft.signal" required maxlength="120"
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.target") }}
        <FormSelect
          v-model="draft.roleId"
          :options="[
            { value: undefined, label: t('garage.schedules.whole_item') },
            ...roles.map(role => ({ value: role.id, label: role.name })),
          ]"
        />
      </label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.observed_on")
        }}<Input v-model="draft.date" type="date" :disabled="!!draft.visitId" required
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.visit") }}
        <FormSelect
          v-model="draft.visitId"
          :options="[
            { value: undefined, label: t('garage.schedules.no_visit') },
            ...(draft.visitId && !visits.some(visit => visit.id === draft.visitId)
              ? [{ value: draft.visitId, label: t('garage.schedules.linked_visit_unloaded', { id: draft.visitId }) }]
              : []),
            ...visits.map(visit => ({ value: visit.id, label: `${fmtDate(visit.date)} · ${visit.title}` })),
          ]"
          @change="visitChanged()"
        />
      </label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.value") }}<Input v-model="draft.value" inputmode="decimal"
      /></label>
      <label class="grid gap-1">{{ t("garage.schedules.unit") }}<Input v-model="draft.unit" maxlength="30" /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.method") }}<Input v-model="draft.method" maxlength="250"
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.source") }}<Input v-model="draft.source" maxlength="250"
      /></label>
    </div>
    <label v-if="draft.visitId" class="flex items-center gap-2"
      ><Checkbox v-model="draft.afterService" />{{ t("garage.schedules.after_service") }}</label
    >
    <label class="flex items-center gap-2"
      ><Checkbox v-model="draft.indicatedDue" />{{ t("garage.schedules.reported_due") }}</label
    >
    <label class="flex items-center gap-2"
      ><Checkbox v-model="draft.verified" />{{ t("garage.schedules.verify_observation") }}</label
    >
    <div class="flex gap-2">
      <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button>
      <Button type="button" variant="ghost" @click="emit('cancel')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
