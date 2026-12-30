<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import ScheduleStatusList from "~/components/Garage/ScheduleStatusList.vue";
  import type { GarageReminderStatus, ServiceUpcomingItem } from "~/lib/api/types/data-contracts";
  import DateTime from "~/components/global/DateTime.vue";
  import { useI18n } from "vue-i18n";

  const { t } = useI18n();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const items = shallowRef<ServiceUpcomingItem[]>([]);
  const reminders = shallowRef<GarageReminderStatus>();
  // Only owners can change the setting that the notice leads to.
  const role = useCollectionRole(() =>
    reminders.value?.paused && !reminders.value.serverPaused ? tenant.value : undefined
  );
  const next = ref<string | null>();
  const enabled = ref(false);
  const busy = ref(false);
  const error = ref(false);
  let request: AbortController | undefined;

  async function load(cursor?: string | null, fromRefresh = false) {
    request?.abort();
    const current = new AbortController();
    request = current;
    const group = tenant.value;
    error.value = false;
    if (!group || !session.value || readOnly.value) {
      busy.value = false;
      return;
    }

    busy.value = true;
    try {
      const response = await garageRequest(
        Promise.all([
          api.garage.upcomingService(group, cursor, current.signal),
          cursor ? undefined : api.garage.reminderStatus(group, current.signal),
        ]),
        current.signal
      );
      if (!response || request !== current) return;
      const [result, reminderStatus] = response;
      if (result.error || result.data.groupId !== group) throw new Error("failed to load upcoming service");
      enabled.value = result.data.enabled;
      if (reminderStatus && !reminderStatus.error && reminderStatus.data.groupId === group) {
        reminders.value = reminderStatus.data;
      }
      next.value = result.data.nextCursor;
      items.value = cursor ? [...items.value, ...result.data.items] : result.data.items;
      if (fromRefresh && reminderStatus?.error) throw new Error("failed to load reminder status");
    } catch (err) {
      if (request !== current || current.signal.aborted) return;
      error.value = true;
      if (fromRefresh) throw err;
    } finally {
      if (request === current) busy.value = false;
    }
  }

  watch(
    [tenant, session, readOnly],
    () => {
      items.value = [];
      reminders.value = undefined;
      next.value = null;
      enabled.value = false;
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  onPageRefresh(() => load(undefined, true));
  onScopeDispose(() => request?.abort());
  defineExpose({ refresh: () => load() });
</script>

<template>
  <section v-if="enabled || error" class="space-y-3 rounded-lg border bg-card p-4">
    <h2 class="text-lg font-semibold">{{ t("garage.schedules.upcoming") }}</h2>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ t("garage.load_error") }}</p>
    <div
      v-if="
        reminders &&
        (reminders.paused ||
          reminders.restoreReview ||
          reminders.lastEvaluatedAt ||
          reminders.lastFailureAt ||
          reminders.uncertain)
      "
      class="space-y-1 rounded-md bg-muted px-3 py-2 text-sm"
    >
      <p v-if="reminders.serverPaused">{{ t("garage.reminders.server_off") }}</p>
      <p v-else-if="reminders.restoreReview || reminders.paused">
        {{ t(reminders.restoreReview ? "garage.reminders.review_after_restore" : "garage.reminders.off") }}
        <NuxtLink
          v-if="role !== 'member'"
          to="/collection/settings#garage-reminders"
          class="font-medium underline underline-offset-4"
          >{{ t("garage.reminders.change") }}</NuxtLink
        >
        <template v-else>{{ t("garage.reminders.ask_owner") }}</template>
      </p>
      <p v-if="reminders.lastEvaluatedAt">
        {{ t("garage.reminders.last_evaluation") }} · <DateTime :date="reminders.lastEvaluatedAt" format="human" />
      </p>
      <p v-if="reminders.lastFailureAt" class="text-destructive">
        {{ t("garage.reminders.last_failure") }} · <DateTime :date="reminders.lastFailureAt" format="human" />
      </p>
      <p v-if="reminders.uncertain" class="text-destructive">
        {{ t("garage.reminders.uncertain", reminders.uncertain) }}
      </p>
    </div>
    <p
      v-if="!items.length && !busy && !next && !error && !reminders?.serverPaused"
      class="text-sm text-muted-foreground"
    >
      {{ t("garage.schedules.no_upcoming") }}
    </p>
    <article v-for="item in items" :key="item.itemId" class="rounded border px-3 py-2">
      <NuxtLink :to="`/item/${item.itemId}/maintenance`" class="font-semibold underline">{{ item.name }}</NuxtLink>
      <p v-if="item.projectionLimited" class="text-sm text-destructive">{{ t("garage.schedules.upcoming_limited") }}</p>
      <ScheduleStatusList v-else :item-id="item.itemId" :statuses="item.upcoming.flatMap(group => group.reasons)" />
    </article>
    <Button v-if="next" variant="outline" :disabled="busy" @click="load(next)">{{
      t("garage.schedules.load_more")
    }}</Button>
  </section>
</template>
