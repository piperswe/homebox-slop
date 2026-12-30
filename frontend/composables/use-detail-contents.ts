import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";
import type { EntityListResult } from "~/lib/api/types/data-contracts";
import type { ItemsApi, ItemsQuery } from "~/lib/api/classes/items";
import type { Pagination } from "~/components/Item/View/pagination";
import type { SortingState } from "@tanstack/vue-table";

/** Page one also discovers item children and primes their offline contents. */
export function useDetailContents(
  api: ItemsApi,
  id: Ref<string>,
  context: ReturnType<typeof useItemDetailContext>,
  filter: "parentIds" | "parentItemIds" | "tags"
) {
  const { t } = useI18n();
  const prefs = useViewPreferences();
  const { readOnly } = useConnectivity();
  const result = shallowRef<EntityListResult>();
  const pending = ref(false);
  const failed = ref(false);
  const page = ref(1);
  const size = computed(() => prefs.value.itemsPerTablePage || 12);
  const sorting = shallowRef<SortingState>([]);
  const selectionRevision = ref(0);
  let controller: AbortController | undefined;
  const query = (order: SortingState): ItemsQuery => {
    const sort = order[0];
    return {
      [filter]: [id.value],
      ...(sort && {
        orderBy: sort.id === "purchasePrice" ? "knownPurchasePrice" : sort.id,
        orderDirection: sort.desc ? "desc" : "asc",
      }),
    };
  };

  async function load(next: number, order: SortingState, source: "manual" | "automatic" | "refresh" = "manual") {
    const refresh = source === "refresh";
    controller?.abort();
    controller = new AbortController();
    const { signal } = controller;
    const target = context.capture(id.value);
    if (!target.current()) return;
    pending.value = true;
    const live = refresh && filter === "tags";
    const options = {
      ...query(order),
      pageSize: size.value,
      ...(filter !== "parentItemIds" && { allPagesValue: true }),
      ...(live && { live: 1 as const }),
    };
    try {
      for (let attempt = 0; attempt < 2; attempt++) {
        const response = await api.getAll({ ...options, page: next }, undefined, signal);
        if (signal.aborted || !target.current()) return;
        if (response.error || !Array.isArray(response.data?.items) || (live && response.fromCache))
          throw new Error("Failed to read contents");
        const data = response.data;
        const last = Math.max(1, Math.ceil(data.total / options.pageSize));
        if (next > last) {
          next = last;
          continue;
        }
        if (refresh || data.total !== result.value?.total) selectionRevision.value++;
        page.value = next;
        sorting.value = order;
        result.value = data;
        failed.value = false;
        return;
      }
      throw new Error("Contents changed during pagination");
    } catch (error) {
      if (signal.aborted || !target.current()) return;
      // The item shell reports its own cache miss. A missing later page still
      // needs feedback because the last successful page remains on screen.
      if (result.value || filter !== "parentItemIds" || !readOnly.value) {
        if (!failed.value || source === "manual")
          toast.error(t(readOnly.value ? "offline.not_cached" : "items.toast.failed_load_items"));
      }
      failed.value = true;
      if (refresh) throw error;
    } finally {
      if (!signal.aborted) pending.value = false;
    }
  }
  watch(
    [id, context.scopeCurrent],
    () => {
      controller?.abort();
      result.value = undefined;
      pending.value = false;
      failed.value = false;
      page.value = 1;
      sorting.value = [];
      selectionRevision.value++;
      if (context.scopeCurrent.value && id.value) void load(1, []);
    },
    { immediate: true, flush: "sync" }
  );
  watch(size, () => void load(1, sorting.value));
  onScopeDispose(() => controller?.abort());
  const refresh = () => load(page.value, sorting.value, "refresh");
  onPageRefresh(refresh);
  const pagination = computed<Pagination>(() => ({
    page: page.value,
    pageSize: size.value,
    totalSize: result.value?.total ?? 0,
    setPage: next => void load(next, sorting.value),
    sorting: sorting.value,
    setSorting: order => void load(1, order),
    selectionRevision: selectionRevision.value,
    async fetchAllMatching() {
      const target = context.capture(id.value);
      const response = await api.selectMatching(query([])).catch(() => null);
      if (!target.current()) return null;
      if (!response || response.error || !Array.isArray(response.data)) {
        toast.error(t("items.toast.failed_load_items"));
        return null;
      }
      return response.data.map(row => ({
        id: row.id,
        archived: row.archived,
        entityType: { isLocation: row.isLocation },
      }));
    },
    async fetchExportRows() {
      const target = context.capture(id.value);
      const response = await api.getAll(query(sorting.value));
      return !target.current() || response.error ? null : response.data.items;
    },
  }));
  // Reconnect attempts share one error notification until a read succeeds.
  const retry = (source: "manual" | "automatic" = "manual") => load(page.value, sorting.value, source);
  return { result, pending, failed, pagination, refresh, retry };
}
