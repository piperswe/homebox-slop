import { useDebounceFn } from "@vueuse/core";
import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
import { useI18n } from "vue-i18n";
import { knownAmount } from "~~/lib/money";
import type { UserClient } from "~~/lib/api/user";

type StatCard = {
  label: string;
  value: number | null;
  type: "currency" | "number";
  /** What the number counts. */
  hint?: string;
};

export function statCardData(api: UserClient) {
  const { t } = useI18n();

  const { data: statistics, pending } = useAsyncData(
    "statistics",
    async () => {
      const { data, error } = await api.stats.group();
      return error ? null : data;
    },
    {
      deep: true,
    }
  );

  const refresh = onDataRefresh(statistics, pending, async () => unwrap(await api.stats.group()));
  const refreshOnEvent = useDebounceFn(() => refresh().catch(() => {}), 150);
  onServerEvent(ServerEvent.EntityMutation, refreshOnEvent);
  onServerEvent(ServerEvent.TagMutation, refreshOnEvent);
  onServerEvent(ServerEvent.ImportMutation, refreshOnEvent);

  return computed(() => {
    const stats = statistics.value;
    return [
      {
        label: t("home.total_value"),
        // Items without a single known value are not worth $0.00.
        value: stats ? knownAmount(stats.totalItemPrice, !stats.totalItems || !!stats.valuedItems) : null,
        type: "currency",
        hint: t("home.total_value_hint"),
      },
      {
        label: t("home.total_items"),
        value: statistics.value?.totalItems ?? null,
        type: "number",
        hint: t("home.total_items_hint"),
      },
      {
        label: t("home.total_locations"),
        value: statistics.value?.totalLocations ?? null,
        type: "number",
      },
      {
        label: t("home.total_tags"),
        value: statistics.value?.totalTags ?? null,
        type: "number",
      },
    ] as StatCard[];
  });
}
