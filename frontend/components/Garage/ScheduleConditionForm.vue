<script setup lang="ts">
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
        <select v-model="draft.roleId" class="h-9 rounded-md border bg-background px-2">
          <option :value="undefined">{{ t("garage.schedules.whole_item") }}</option>
          <option v-for="role in roles" :key="role.id" :value="role.id">{{ role.name }}</option>
        </select>
      </label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.observed_on")
        }}<Input v-model="draft.date" type="date" :disabled="!!draft.visitId" required
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.visit") }}
        <select v-model="draft.visitId" class="h-9 rounded-md border bg-background px-2" @change="visitChanged">
          <option :value="undefined">{{ t("garage.schedules.no_visit") }}</option>
          <option v-if="draft.visitId && !visits.some(visit => visit.id === draft.visitId)" :value="draft.visitId">
            {{ t("garage.schedules.linked_visit_unloaded", { id: draft.visitId }) }}
          </option>
          <option v-for="visit in visits" :key="visit.id" :value="visit.id">
            {{ visit.date }} · {{ visit.title }}
          </option>
        </select>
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
      ><input v-model="draft.afterService" type="checkbox" />{{ t("garage.schedules.after_service") }}</label
    >
    <label class="flex items-center gap-2"
      ><input v-model="draft.indicatedDue" type="checkbox" />{{ t("garage.schedules.reported_due") }}</label
    >
    <label class="flex items-center gap-2"
      ><input v-model="draft.verified" type="checkbox" />{{ t("garage.schedules.verify_observation") }}</label
    >
    <div class="flex gap-2">
      <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button>
      <Button type="button" variant="ghost" @click="emit('cancel')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
