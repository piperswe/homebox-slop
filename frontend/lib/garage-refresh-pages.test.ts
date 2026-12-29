import { expect, it, vi } from "vitest";
import { refreshGaragePages } from "./garage-refresh-pages";

type Page = { rows: string[]; next?: string };
const cursor = (page: Page) => page.next;
const count = (page: Page) => page.rows.length;
const merge = (previous: Page, next: Page): Page => ({ ...next, rows: [...previous.rows, ...next.rows] });

it("rebuilds the visible depth using the replacement cursors", async () => {
  const read = vi.fn<(cursor?: string) => Promise<Page | undefined>>(async after =>
    after === undefined ? { rows: ["new"], next: "new-cursor" } : { rows: ["second page"], next: "last" }
  );
  expect(await refreshGaragePages(read, cursor, count, merge, 2)).toEqual({
    rows: ["new", "second page"],
    next: "last",
  });
  expect(read.mock.calls).toEqual([[], ["new-cursor"]]);
});

it("does not return a partially refreshed snapshot if a continuation fails", async () => {
  const read = async (after?: string) => (after === undefined ? { rows: ["first"], next: "second" } : undefined);
  expect(await refreshGaragePages(read, cursor, count, merge, 2)).toBeUndefined();
});
