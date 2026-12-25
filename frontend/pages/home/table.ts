import type { EntitySummary } from "~~/lib/api/types/data-contracts";
import type { UserClient } from "~~/lib/api/user";
import { type RecentMode, recentQuery } from "~~/lib/overview/recent";

export function itemsTable(api: UserClient, mode: Ref<RecentMode>) {
  // Keeps what is on screen when a reload fails.
  let last: EntitySummary[] = [];

  const { data: items, refresh } = useAsyncData(
    "items",
    async () => {
      const { data, error } = await api.items.getAll(recentQuery(mode.value));
      if (!error) last = data.items;
      return last;
    },
    {
      deep: true,
      watch: [mode],
    }
  );

  onServerEvent(ServerEvent.EntityMutation, () => {
    console.log("entity mutation");
    refresh();
  });

  return computed(() => {
    return {
      items: items.value || [],
    };
  });
}
