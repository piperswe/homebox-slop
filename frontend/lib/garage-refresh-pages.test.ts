import { expect, it, vi } from "vitest";
import type { IssuePage } from "./api/types/data-contracts";
import { readIssuePages, refreshGaragePages } from "./garage-refresh-pages";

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

it("reads issues from the first page, and one that moved between pages once", async () => {
  const issue = (id: string, severity: string) => ({ id, severity }) as IssuePage["issues"][number];
  const pages: Record<string, IssuePage["issues"]> = {
    first: [issue("b", "critical"), issue("a", "high")],
    "a-cursor": [issue("a", "low")],
  };
  const read = vi.fn<(cursor?: string) => Promise<IssuePage | undefined>>(
    async after =>
      ({ issues: pages[after ?? "first"]!, nextCursor: after ? undefined : "a-cursor" }) as unknown as IssuePage
  );
  const page = await readIssuePages(read, 3);
  expect(page?.issues).toEqual([issue("b", "critical"), issue("a", "low")]);
  expect(page?.nextCursor).toBeUndefined();
  expect(read.mock.calls).toEqual([[], ["a-cursor"]]);
});
