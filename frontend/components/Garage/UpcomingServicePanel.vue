<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import ScheduleStatusList from "~/components/Garage/ScheduleStatusList.vue";
  import type { ServiceUpcomingItem } from "~/lib/api/types/data-contracts";
  import { useI18n } from "vue-i18n";

  const { t } = useI18n();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const items = shallowRef<ServiceUpcomingItem[]>([]);
  const next = ref<string | null>();
  const enabled = ref(false);
  const busy = ref(false);
  const error = ref(false);
  let request: AbortController | undefined;

  async function load(cursor?: string | null) {
    request?.abort();
    const current = new AbortController();
    request = current;
    const group = tenant.value;
    if (!cursor) {
      items.value = [];
      next.value = null;
      enabled.value = false;
    }
    busy.value = false;
    error.value = false;
    if (!group || !session.value || readOnly.value) return;
    busy.value = true;
    const result = await garageRequest(api.garage.upcomingService(group, cursor, current.signal), current.signal);
    if (!result || request !== current) return;
    busy.value = false;
    if (result.error) {
      error.value = true;
      return;
    }
    if (result.data.groupId !== group) return;
    enabled.value = result.data.enabled;
    next.value = result.data.nextCursor;
    items.value = cursor ? [...items.value, ...result.data.items] : result.data.items;
  }

  watch([tenant, session, readOnly], () => void load(), { immediate: true, flush: "sync" });
  onPageRefresh(() => load());
  onScopeDispose(() => request?.abort());
  defineExpose({ refresh: () => load() });
</script>

<template>
  <section v-if="enabled || error" class="space-y-3 rounded-lg border bg-card p-4">
    <h2 class="text-lg font-semibold">{{ t("garage.schedules.upcoming") }}</h2>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ t("garage.load_error") }}</p>
    <p v-if="!items.length && !busy && !next && !error" class="text-sm text-muted-foreground">
      {{ t("garage.schedules.no_upcoming") }}
    </p>
    <article v-for="item in items" :key="item.itemId" class="rounded border px-3 py-2">
      <NuxtLink :to="`/item/${item.itemId}/maintenance`" class="font-semibold underline">{{ item.name }}</NuxtLink>
      <p v-if="item.projectionLimited" class="text-sm text-destructive">{{ t("garage.schedules.upcoming_limited") }}</p>
      <ScheduleStatusList v-else :statuses="item.upcoming.flatMap(group => group.reasons)" />
    </article>
    <Button v-if="next" variant="outline" :disabled="busy" @click="load(next)">{{
      t("garage.schedules.load_more")
    }}</Button>
  </section>
</template>
