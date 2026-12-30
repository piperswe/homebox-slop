import type { ShallowUnwrapRef } from "vue";
import type { EntitySummary } from "~/lib/api/types/data-contracts";

import type { SelectionItem } from "~/lib/item-selection";
export type Pagination = ShallowUnwrapRef<{
  page: WritableComputedRef<number, number>;
  pageSize: ComputedRef<number>;
  totalSize: Ref<number, number>;
  /** Detail pages keep selections across pages within the same listing. */
  selectionRevision?: number;
  sorting?: import("@tanstack/vue-table").SortingState;
  setSorting?: (order: import("@tanstack/vue-table").SortingState) => void;
  setPage: (newPage: number) => void;
  /** Every item matching the listed results, on all pages. Null if they could not be loaded. */
  fetchAllMatching?: () => Promise<SelectionItem[] | null>;
  fetchExportRows?: () => Promise<EntitySummary[] | null>;
}>;
