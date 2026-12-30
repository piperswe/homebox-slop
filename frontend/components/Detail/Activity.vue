<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { itemPath, type ItemTab } from "~/lib/item-detail";
  import type { DetailEvent } from "~/lib/api/types/data-contracts";
  import { usageDecimal } from "~/lib/garage-usage";
  const props = defineProps<{
    itemId: string;
    timeZone: string;
    dispositionKind?: string;
    revision: object;
    active: boolean;
  }>();
  const { tenant, session, readOnly } = useGarageContext();
  const { items } = useUserApi();
  const route = useRoute();
  const { t, locale } = useI18n();
  const events = shallowRef<DetailEvent[]>([]);
  const cursor = ref("");
  const busy = ref(false);
  const failed = ref(false);
  const retryCursor = ref("");
  let pending: AbortController | undefined;

  async function load(after = "") {
    pending?.abort();
    const controller = new AbortController();
    pending = controller;
    const group = tenant.value;
    if (!group || !session.value || readOnly.value) return;
    busy.value = true;
    failed.value = false;
    retryCursor.value = after;
    try {
      const result = await items.detailActivity(props.itemId, group, after, controller.signal);
      if (controller.signal.aborted) return;
      if (result.error || result.data.groupId !== group || result.data.itemId !== props.itemId) {
        if ([401, 403, 404].includes(result.status)) {
          events.value = [];
          cursor.value = "";
        }
        failed.value = true;
        return;
      }
      const next = new Map<string, DetailEvent>();
      for (const row of [...(after ? events.value : []), ...result.data.events])
        next.set(row.kind + "/" + row.recordId, row);
      events.value = [...next.values()];
      cursor.value = result.data.nextCursor || "";
    } catch {
      if (!controller.signal.aborted) failed.value = true;
    } finally {
      if (!controller.signal.aborted) busy.value = false;
    }
  }
  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      events.value = [];
      cursor.value = "";
      failed.value = false;
      busy.value = false;
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  watch(
    () => props.revision,
    () => void load()
  );
  watch(
    () => props.active,
    active => {
      if (active) void load();
    }
  );
  onScopeDispose(() => pending?.abort());
  onPageRefresh(() => load());
  const tabs: Record<string, ItemTab> = {
    energy: "usage",
    reading: "usage",
    document: "files",
    issue: "issues",
    historical: "service",
    maintenance: "service",
    purchased: "ownership",
    sold: "ownership",
    disposition: "ownership",
    enabled: "overview",
    profile_updated: "overview",
  };
  /** How much was measured or bought, and for how much. */
  function amount({ kind, stream, quantity, unit, expense }: DetailEvent) {
    if (!quantity || !unit) return "";
    const units = kind === "energy" ? "garage.energy.units" : "garage.usage.units";
    return [
      stream && t(`garage.energy.${stream}`),
      `${usageDecimal(quantity, locale.value)} ${t(`${units}.${unit}`, unit)}`,
      kind === "energy" &&
        (expense?.amount == null ? t("garage.energy.unknown_price") : fmtMoney(expense.amount, expense.currency)),
    ]
      .filter(Boolean)
      .join(" · ");
  }
  function link(event: DetailEvent) {
    const tab = tabs[event.kind];
    if (!tab) return;
    return itemPath(
      route.fullPath,
      props.itemId,
      { tab },
      event.visitId ? { kind: "visit", id: event.visitId } : undefined
    );
  }
</script>
<template>
  <section class="space-y-3 rounded-lg border bg-card p-4 sm:p-5" :aria-label="$t('garage.activity')">
    <h2 class="text-lg font-semibold">{{ $t("garage.activity") }}</h2>
    <p v-if="readOnly" role="status">{{ $t("garage.offline") }}</p>
    <ol class="divide-y">
      <li
        v-for="event in events"
        :key="event.kind + event.recordId"
        class="flex flex-wrap items-baseline justify-between gap-2 py-2"
      >
        <div class="min-w-0 break-words">
          <NuxtLink v-if="link(event)" :to="link(event)" class="font-medium underline underline-offset-4">{{
            event.kind === "disposition" && dispositionKind
              ? $t("ownership.disposition.kinds." + dispositionKind)
              : $t("garage.events." + event.kind)
          }}</NuxtLink>
          <span v-else>{{
            event.kind === "disposition" && dispositionKind
              ? $t("ownership.disposition.kinds." + dispositionKind)
              : $t("garage.events." + event.kind)
          }}</span>
          <p v-if="event.name">{{ event.name }}</p>
          <p v-if="amount(event)">{{ amount(event) }}</p>
          <p v-if="event.dateFrom && event.precision !== 'instant'" class="text-sm">
            {{ fmtKnownDate(event) }}
          </p>
          <p v-else-if="event.precision === 'unknown'">{{ $t("ownership.disposition.dates.unknown") }}</p>
        </div>
        <time :datetime="event.at" class="text-sm text-muted-foreground"
          ><template v-if="isRecordedDate(event)">{{ `${$t("detail_tabs.recorded")} ` }}</template
          >{{ fmtActivityDate(event, timeZone) }}</time
        >
      </li>
    </ol>
    <p v-if="busy" role="status">{{ $t("global.loading") }}</p>
    <div v-else-if="failed" role="alert">
      {{ $t("detail_tabs.activity_failed") }}
      <Button variant="outline" @click="load(retryCursor)">{{ $t("global.retry") }}</Button>
    </div>
    <Button v-else-if="cursor" variant="outline" @click="load(cursor)">{{ $t("garage.load_more") }}</Button>
  </section>
</template>
