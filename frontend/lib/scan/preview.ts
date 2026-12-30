import type { ItemsApi } from "../api/classes/items";

type Children = { parentItemIds: string[] } | { parentIds: string[] } | { tags: string[] };

/** AR cards display three names. An unavailable count is different from an empty container. */
export async function childPreview(api: Pick<ItemsApi, "getAll">, query: Children) {
  const response = await api.getAll({ ...query, page: 1, pageSize: 3 }).catch(() => null);
  if (!response || response.error || !Array.isArray(response.data?.items)) return null;
  return { childItems: response.data.items, totalItems: response.data.total };
}
