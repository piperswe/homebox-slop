import type { EntitySummary } from "~~/lib/api/types/data-contracts";
import type { UserClient } from "~~/lib/api/user";

export function itemsTable(api: UserClient) {
  // Keeps what is on screen when a reload fails.
  let last: EntitySummary[] = [];

  const { data: items, refresh } = useAsyncData(
    "items",
    async () => {
      const { data, error } = await api.items.getAll({
        page: 1,
        pageSize: 5,
        orderBy: "createdAt",
        orderDirection: "desc",
      });
      if (!error) last = data.items;
      return last;
    },
    {
      deep: true,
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
