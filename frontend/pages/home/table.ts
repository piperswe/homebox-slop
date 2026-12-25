import type { UserClient } from "~~/lib/api/user";
import { type RecentMode, recentQuery } from "~~/lib/overview/recent";

export function itemsTable(api: UserClient, mode: Ref<RecentMode>) {
  const {
    data: items,
    pending,
    refresh,
  } = useAsyncData(
    "items",
    async () => {
      const { data } = await api.items.getAll(recentQuery(mode.value));
      return data.items;
    },
    {
      deep: true,
      watch: [mode],
    }
  );

  onDataRefresh(
    items,
    pending,
    async () => unwrap(await api.items.getAll(recentQuery(mode.value))).items,
    () => mode.value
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
