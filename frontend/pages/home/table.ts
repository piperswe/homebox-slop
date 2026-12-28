import type { EntitySummary } from "~~/lib/api/types/data-contracts";
import type { UserClient } from "~~/lib/api/user";
import { type RecentMode, recentQuery } from "~~/lib/overview/recent";

export function itemsTable(api: UserClient, mode: Ref<RecentMode>) {
  // Keeps what was last read for each mode, to show when a reload fails.
  const last = reactive(new Map<RecentMode, EntitySummary[]>());
  let request = 0;

  const {
    data: items,
    pending,
    refresh,
  } = useAsyncData(
    "items",
    async () => {
      const requested = mode.value;
      const generation = ++request;
      const { data, error } = await api.items.getAll(recentQuery(requested));
      if (!error && request === generation && mode.value === requested) return { mode: requested, rows: data.items };
      // Another mode's rows would be shown under the wrong heading.
      return { mode: requested, rows: last.get(requested) ?? null };
    },
    {
      deep: true,
      watch: [mode],
    }
  );

  onDataRefresh(
    items,
    pending,
    async () => {
      const requested = mode.value;
      const rows = unwrap(await api.items.getAll(recentQuery(requested))).items;
      return { mode: requested, rows };
    },
    () => mode.value
  );

  watch(
    items,
    entry => {
      if (entry?.rows) last.set(entry.mode, entry.rows);
    },
    { immediate: true, flush: "sync" }
  );

  onServerEvent(ServerEvent.EntityMutation, () => {
    console.log("entity mutation");
    refresh();
  });

  return computed(() => {
    const current = items.value?.mode === mode.value;
    return {
      items: (current ? items.value?.rows : last.get(mode.value)) ?? [],
      loading: !current && !last.has(mode.value),
      unavailable: current && items.value?.rows === null,
    };
  });
}
