import type { Table } from "@tanstack/vue-table";
import type { CableDeletion, EntitySummary } from "./api/types/data-contracts";

export type SelectionItem = Pick<EntitySummary, "id" | "archived"> & {
  entityType?: { isLocation: boolean } | null;
};

export type ItemTableMeta = {
  exportRows?: () => Promise<EntitySummary[] | null>;
  /** Full proven matching snapshot while selection may extend beyond the listed page. */
  allMatching: () => SelectionItem[] | null;
  /** Whether results are still loading, so the selection is not what the user asked for or can see. */
  selectionPending?: () => boolean;
};

export function allMatchingItems(table: Table<EntitySummary>): SelectionItem[] | null {
  return (table.options.meta as ItemTableMeta | undefined)?.allMatching() ?? null;
}

export function getSelectedItems(table: Table<EntitySummary>): SelectionItem[] {
  const snapshot = allMatchingItems(table);
  return snapshot
    ? snapshot.filter(item => table.getState().rowSelection[item.id])
    : table.getSelectedRowModel().rows.map(row => row.original);
}

export function isSelectionPending(table: Table<EntitySummary>): boolean {
  return (table.options.meta as ItemTableMeta | undefined)?.selectionPending?.() ?? false;
}

/** Whether the selection reaches entries the user can't see on the listed page. */
export function spansPages(table: Table<EntitySummary>): boolean {
  const listed = new Set(table.getRowModel().rows.map(row => row.id));
  return getSelectedItems(table).some(item => !listed.has(item.id));
}

/** Whether freshly loaded results still agree with the listed page and total. */
export function matchesListing(results: SelectionItem[], listed: SelectionItem[], total: number): boolean {
  const ids = new Set(results.map(item => item.id));
  return results.length === total && ids.size === total && listed.every(item => ids.has(item.id));
}

/** Drops selected ids that are no longer listed. Returns the same object if there are none. */
export function pruneSelection(selection: Record<string, boolean>, ids: string[]): Record<string, boolean> {
  const listed = new Set(ids);
  const entries = Object.entries(selection);
  const kept = entries.filter(([id]) => listed.has(id));
  return kept.length === entries.length ? selection : Object.fromEntries(kept);
}

export function needsArchiveChange(items: SelectionItem[], archived: boolean): SelectionItem[] {
  return items.filter(item => item.archived !== archived);
}

export function countLocations(items: SelectionItem[]): number {
  return items.filter(item => item.entityType?.isLocation).length;
}

/** The translation key that names a bulk action after what it applies to. */
export function bulkActionTitleKey(action: "archive" | "restore" | "delete" | "duplicate", items: SelectionItem[]) {
  const locations = countLocations(items);
  if (locations > 0) return `confirm.${action}_${items.length > 1 ? "entries" : "location"}`;
  return `components.item.view.table.dropdown.${action}_${items.length > 1 ? "selected" : "item"}`;
}

/**
 * Runs one request at a time: SQLite has a single writer, so concurrent mutations contend for the lock.
 * A request fails by returning `error` or by throwing; the rest still run.
 */
export async function runSequentially<T>(
  values: T[],
  fn: (value: T) => Promise<{ error?: unknown }>
): Promise<{ succeeded: number; failed: number }> {
  let failed = 0;
  for (const value of values) {
    try {
      if ((await fn(value)).error) failed++;
    } catch (err) {
      console.error(err);
      failed++;
    }
  }
  return { succeeded: values.length - failed, failed };
}

// An earlier deletion in the same batch may have disconnected this item.
export async function deleteWithCurrentLinks(
  initial: CableDeletion | undefined,
  refresh: () => Promise<{
    data?: { cables?: CableDeletion; cableEvidenceInUse?: boolean } | null;
    error?: unknown;
  }>,
  confirm: (connections: string[]) => Promise<boolean>,
  remove: (token?: string) => Promise<{ error?: unknown }>
) {
  if (!initial) return remove();
  const { data, error } = await refresh();
  if (error || !data || data.cableEvidenceInUse) return { error: true };
  const current = data.cables;
  if (current && current.confirmation !== initial.confirmation && !(await confirm(current.connections))) {
    return { error: true };
  }
  return remove(current?.confirmation);
}
