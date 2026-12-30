import type { IssuePage, IssueSummary } from "~/lib/api/types/data-contracts";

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

/** How many issues are shown at first, and how many the server sends in one answer at most. */
const issueStep = 30;
const issueLimit = 100;

/**
 * Reads at least `depth` issues, always from the first and in one request if possible. An
 * issue can move to another page when its severity or state is changed elsewhere, so that it
 * is on two pages, where the later one is right, or on none. The issues are read again if any
 * of them changed between two pages.
 */
export async function readIssuePages(
  load: (cursor: string | undefined, limit: number) => Promise<IssuePage | undefined>,
  depth = 0
) {
  const limit = Math.min(Math.max(Math.ceil(depth / issueStep), 1) * issueStep, issueLimit);
  const versions = new Set<number>();
  const read = () => {
    versions.clear();
    return refreshGaragePages<IssuePage, string>(
      async cursor => {
        const page = await load(cursor, limit);
        if (page) versions.add(page.version);
        return page;
      },
      page => page.nextCursor,
      page => page.issues.length,
      (previous, next) => {
        const later = new Set(next.issues.map(issue => issue.id));
        return { ...next, issues: [...previous.issues.filter(issue => !later.has(issue.id)), ...next.issues] };
      },
      depth
    );
  };
  let page = await read();
  for (let retry = 0; retry < 2 && page && versions.size > 1; retry++) page = await read();
  return page;
}

/** The issues to choose from. The chosen one stays, although it can be on a later page by now. */
export function issueChoices(before: IssueSummary[], page: IssuePage, chosen?: string) {
  const missing = page.issues.some(issue => issue.id === chosen) ? [] : before.filter(issue => issue.id === chosen);
  return [...page.issues, ...missing];
}
