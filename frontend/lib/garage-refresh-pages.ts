import type { IssuePage } from "~/lib/api/types/data-contracts";

/** Replays the visible depth from fresh cursors and returns a complete snapshot or nothing. */
export async function refreshGaragePages<Page, Cursor>(
  load: (cursor?: Cursor) => Promise<Page | undefined>,
  nextCursor: (page: Page) => Cursor | null | undefined,
  count: (page: Page) => number,
  combine: (previous: Page, next: Page) => Page,
  depth: number,
  cursorKey: (cursor: Cursor) => string = String
): Promise<Page | undefined> {
  let page: Page | undefined = await load();
  if (page === undefined) return;
  let cursor = nextCursor(page);
  const seen = new Set<string>();
  while (cursor != null && count(page) < depth) {
    const key = cursorKey(cursor);
    if (seen.has(key)) break;
    seen.add(key);
    const next = await load(cursor);
    if (next === undefined) return;
    page = combine(page, next);
    cursor = nextCursor(next);
  }
  return page;
}

/**
 * Reads at least `depth` issues, always from the first. An issue can have moved to a page
 * that was read already, because its severity or state was changed elsewhere. One that
 * changed between two pages is on both, and the later one is right.
 */
export function readIssuePages(load: (cursor?: string) => Promise<IssuePage | undefined>, depth = 0) {
  return refreshGaragePages<IssuePage, string>(
    load,
    page => page.nextCursor,
    page => page.issues.length,
    (previous, next) => {
      const later = new Set(next.issues.map(issue => issue.id));
      return { ...next, issues: [...previous.issues.filter(issue => !later.has(issue.id)), ...next.issues] };
    },
    depth
  );
}
