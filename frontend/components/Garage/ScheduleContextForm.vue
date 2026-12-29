<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import type { ScheduleContextView } from "~/lib/api/types/data-contracts";
  import type { ScheduleContextDraft } from "~/lib/garage-schedules";
  import { useI18n } from "vue-i18n";

  const props = defineProps<{ contexts: ScheduleContextView[]; busy: boolean }>();
  const draft = defineModel<ScheduleContextDraft>({ required: true });
  const emit = defineEmits<{ save: []; cancel: [] }>();
  const { t } = useI18n();

  const activeSeries = computed(() =>
    props.contexts.filter(
      value =>
        value.kind === "track" &&
        !value.seriesId &&
        !!value.seriesDate &&
        !value.cancelled &&
        value.repeatMonths + value.repeatDays > 0
    )
  );

  function seriesChanged() {
    const series = draft.value.seriesId;
    if (!series) {
      draft.value.occurrence = 1;
      return;
    }
    const occupied = new Set(props.contexts.filter(value => value.seriesId === series).map(value => value.occurrence));
    let next = 2;
    while (occupied.has(next)) next++;
    draft.value.occurrence = next;
  }

  function kindChanged() {
    draft.value.seriesId = undefined;
    draft.value.occurrence = 1;
    draft.value.repeatMonths = draft.value.repeatDays = 0;
    draft.value.sessionCount = draft.value.kind === "ride" ? 1 : 0;
    draft.value.sessionsOpened = draft.value.sessionsClosed = 0;
    draft.value.distance = draft.value.distanceUnit = draft.value.duration = draft.value.durationUnit = "";
  }
</script>

<template>
  <form class="space-y-3 rounded-lg border p-3" @submit.prevent="emit('save')">
    <div class="grid gap-2 sm:grid-cols-2">
      <label class="grid gap-1"
        >{{ t("garage.schedules.context_type") }}
        <select
          v-model="draft.kind"
          class="h-9 rounded-md border bg-background px-2"
          :disabled="!!draft.expectedRevision"
          @change="kindChanged"
        >
          <option v-for="kind in ['track', 'ride', 'storage']" :key="kind" :value="kind">
            {{ t(`garage.schedules.context.${kind}`) }}
          </option>
        </select>
      </label>
      <label v-if="!draft.expectedRevision && draft.kind === 'track'" class="grid gap-1"
        >{{ t("garage.schedules.series") }}
        <select v-model="draft.seriesId" class="h-9 rounded-md border bg-background px-2" @change="seriesChanged">
          <option :value="undefined">{{ t("garage.schedules.no_series") }}</option>
          <option v-for="context in activeSeries" :key="context.id" :value="context.id">
            {{ context.name }}
          </option>
        </select>
      </label>
      <label v-if="draft.seriesId && !draft.expectedRevision" class="grid gap-1"
        >{{ t("garage.schedules.occurrence_number")
        }}<Input
          :model-value="draft.occurrence"
          type="number"
          min="2"
          required
          @update:model-value="draft.occurrence = Number($event)"
      /></label>
      <label class="grid gap-1"
        >{{ t("garage.schedules.name")
        }}<Input v-model="draft.name" :required="!draft.seriesId || !!draft.expectedRevision" maxlength="200"
      /></label>
      <template v-if="!draft.seriesId || draft.expectedRevision">
        <label class="grid gap-1"
          >{{ t("garage.schedules.start_date") }}<Input v-model="draft.date" type="date" required
        /></label>
        <label class="grid gap-1"
          >{{ t(draft.kind === "storage" ? "garage.schedules.return_date" : "garage.schedules.finish_date")
          }}<Input v-model="draft.finishDate" type="date"
        /></label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.time_zone") }}<Input v-model="draft.timeZone" required maxlength="100"
        /></label>
      </template>
      <template v-if="draft.kind === 'track' && !draft.seriesId">
        <label class="grid gap-1"
          >{{ t("garage.schedules.repeat_months")
          }}<Input
            :model-value="draft.repeatMonths"
            type="number"
            min="0"
            max="1200"
            @update:model-value="draft.repeatMonths = Number($event)"
        /></label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.repeat_days")
          }}<Input
            :model-value="draft.repeatDays"
            type="number"
            min="0"
            max="36600"
            @update:model-value="draft.repeatDays = Number($event)"
        /></label>
      </template>
      <template v-if="draft.kind !== 'storage' && (!draft.seriesId || draft.expectedRevision)">
        <label class="grid gap-1"
          >{{ t("garage.schedules.session_count")
          }}<Input
            :model-value="draft.sessionCount"
            type="number"
            min="0"
            :max="draft.kind === 'ride' ? 1 : 100"
            @update:model-value="draft.sessionCount = Number($event)"
        /></label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.sessions_opened")
          }}<Input
            :model-value="draft.sessionsOpened"
            type="number"
            min="0"
            :max="draft.sessionCount"
            @update:model-value="draft.sessionsOpened = Number($event)"
        /></label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.sessions_closed")
          }}<Input
            :model-value="draft.sessionsClosed"
            type="number"
            min="0"
            :max="draft.sessionsOpened"
            @update:model-value="draft.sessionsClosed = Number($event)"
        /></label>
      </template>
      <template v-if="draft.kind === 'track' && (!draft.seriesId || draft.expectedRevision)">
        <label class="grid gap-1"
          >{{ t("garage.schedules.track_distance") }}<Input v-model="draft.distance" inputmode="decimal"
        /></label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.distance_unit") }}
          <select v-model="draft.distanceUnit" class="h-9 rounded-md border bg-background px-2">
            <option value="" />
            <option value="mi">mi</option>
            <option value="km">km</option>
          </select>
        </label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.track_time") }}<Input v-model="draft.duration" inputmode="decimal"
        /></label>
        <label class="grid gap-1"
          >{{ t("garage.schedules.time_unit") }}
          <select v-model="draft.durationUnit" class="h-9 rounded-md border bg-background px-2">
            <option value="" />
            <option value="h">h</option>
            <option value="min">min</option>
          </select>
        </label>
      </template>
    </div>
    <label v-if="draft.expectedRevision" class="flex items-center gap-2"
      ><input v-model="draft.cancelled" type="checkbox" />{{ t("garage.schedules.cancel_event") }}</label
    >
    <div class="flex gap-2">
      <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button>
      <Button type="button" variant="ghost" @click="emit('cancel')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
