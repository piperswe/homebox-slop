// A newer request or host-pushed tool input invalidates old responses.
export function createRequestTracker() {
  let version = 0;
  return {
    start: () => ++version,
    isCurrent: (request: number) => request === version,
    invalidate: () => { version++; },
  };
}

export function inventoryInputDefaults(input: Record<string, unknown>) {
  return {
    query: typeof input.q === "string" ? input.q : "",
    page: typeof input.page === "number" && input.page > 0 ? input.page : 1,
    pageSize: typeof input.pageSize === "number" && input.pageSize > 0 ? input.pageSize : 50,
    includeArchived: input.includeArchived === true,
  };
}

export function spendInputDefaults(input: Record<string, unknown>) {
  return {
    startDate: typeof input.startDate === "string" ? input.startDate : "",
    endDate: typeof input.endDate === "string" ? input.endDate : "",
  };
}

// Block repeat writes on the same item while allowing independent item edits.
export async function withPendingItem(pending: Set<string>, id: string, write: () => Promise<void>) {
  if (pending.has(id)) return;
  pending.add(id);
  try {
    await write();
  } finally {
    pending.delete(id);
  }
}
