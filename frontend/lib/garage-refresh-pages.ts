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
