import type { EntitySummary, TagSummary } from "~~/lib/api/types/data-contracts";
import type { UserClient } from "~~/lib/api/user";

type SearchOptions = {
  /** This picker matches display labels locally and must see every page. */
  localSearch?: boolean;
  immediate?: boolean;
  liveScope?: { tenant: string; signal: AbortSignal; current: () => boolean };
};

export type ItemSearchOutcome = {
  query: string;
  revision: number;
  success: boolean;
};

export function useItemSearch(client: UserClient, opts?: SearchOptions) {
  const query = ref("");
  const locations = ref<EntitySummary[]>([]);
  const tags = ref<TagSummary[]>([]);
  const results = ref<EntitySummary[]>([]);
  const includeArchived = ref(false);
  const isLoading = ref(false);
  const pendingQuery = ref<string | null>(null);
  const searchOutcome = ref<ItemSearchOutcome>();
  let revision = 0;

  watchDebounced(query, search, { debounce: 250, maxWait: 1000 });
  async function search(): Promise<boolean> {
    const scope = opts?.liveScope;
    if (scope && (scope.signal.aborted || !scope.current())) return false;
    if (isLoading.value) {
      // Store the latest query to run after current search completes
      pendingQuery.value = query.value;
      return false;
    }

    const searchQuery = query.value;
    let success = false;
    isLoading.value = true;
    try {
      const locIds = locations.value.map(l => l.id);
      const tagIds = tags.value.map(t => t.id);

      const { data, error, fromCache } = await client.items.getAll(
        {
          q: searchQuery,
          ...(opts?.localSearch ? {} : { pageSize: 50 }),
          parentIds: locIds,
          tags: tagIds,
          includeArchived: includeArchived.value,
          ...(scope && { live: 1 }),
        },
        scope?.tenant,
        scope?.signal
      );

      if (scope && (scope.signal.aborted || !scope.current())) return false;
      // A proxy's login page or a broken answer is not an empty inventory.
      const items = data?.items === null ? [] : data?.items;
      if (
        error ||
        (scope && fromCache) ||
        !Array.isArray(items) ||
        !items.every(item => typeof item?.id === "string")
      ) {
        console.error("useItemSearch.search error:", error);
        return false;
      }

      results.value = items;
      success = true;
      return true;
    } finally {
      searchOutcome.value = { query: searchQuery, revision: ++revision, success };
      isLoading.value = false;

      // If user changed query while we were searching, run again with the latest query
      if (pendingQuery.value !== null && pendingQuery.value !== searchQuery) {
        const nextQuery = pendingQuery.value;
        pendingQuery.value = null;
        // Use nextTick to avoid potential recursion issues
        await nextTick();
        if (query.value === nextQuery) {
          await search();
        }
      } else {
        pendingQuery.value = null;
      }
    }
  }

  async function triggerSearch(): Promise<boolean> {
    try {
      return await search();
    } catch (err) {
      console.error("triggerSearch error:", err);
      return false;
    }
  }

  if (opts?.immediate) {
    search()
      .then(success => {
        if (!success) {
          console.error("Initial search failed");
        }
      })
      .catch(err => {
        if (opts.liveScope?.signal.aborted) return;
        console.error("Initial search error:", err);
      });
  }

  return {
    query,
    results,
    locations,
    tags,
    isLoading,
    searchOutcome,
    triggerSearch,
  };
}
