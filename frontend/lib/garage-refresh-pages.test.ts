import { expect, it, vi } from "vitest";
import type { IssuePage, IssueSummary } from "./api/types/data-contracts";
import { issueChoices, readIssuePages, refreshGaragePages } from "./garage-refresh-pages";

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

const issue = (id: string, severity: string, state = "monitoring") => ({ id, severity, state }) as IssueSummary;
const issuePage = (issues: IssueSummary[], openCount: number, nextCursor?: string) =>
  ({ issues, openCount, nextCursor }) as IssuePage;

it("reads issues from the first page, and one that moved between pages once", async () => {
  const read = vi.fn<(cursor?: string) => Promise<IssuePage | undefined>>(async after =>
    after ? issuePage([issue("a", "low")], 2) : issuePage([issue("b", "critical"), issue("a", "high")], 2, "a-cursor")
  );
  const page = await readIssuePages(read, 3);
  expect(page?.issues).toEqual([issue("b", "critical"), issue("a", "low")]);
  expect(page?.nextCursor).toBeUndefined();
  expect(read.mock.calls).toEqual([[], ["a-cursor"]]);
});

it("reads the issues again when one moved to a page that was read", async () => {
  const answers = [
    issuePage([issue("a", "high"), issue("b", "high")], 4, "b-cursor"),
    issuePage([issue("d", "low")], 4), // Issue c is critical by now, so it is before the cursor.
    issuePage([issue("c", "critical"), issue("a", "high")], 4, "a-cursor"),
    issuePage([issue("b", "high"), issue("d", "low")], 4),
  ];
  const read = vi.fn(async () => answers.shift());
  expect((await readIssuePages(read, 3))?.issues.map(row => row.id)).toEqual(["c", "a", "b", "d"]);
  expect(read).toHaveBeenCalledTimes(4);
});

it("does not go on for a count that never agrees, and counts no resolved issue", async () => {
  const read = vi.fn(async () => issuePage([issue("a", "high"), issue("b", "low", "resolved")], 2));
  expect((await readIssuePages(read))?.issues).toHaveLength(2);
  expect(read).toHaveBeenCalledTimes(3);
});

it("keeps the chosen issue among the choices", () => {
  const before = [issue("a", "critical"), issue("b", "high")];
  const page = issuePage([issue("b", "high"), issue("c", "high")], 3, "c-cursor");
  expect(issueChoices(before, page, "a").map(row => row.id)).toEqual(["b", "c", "a"]);
  expect(issueChoices(before, page, "b").map(row => row.id)).toEqual(["b", "c"]);
  expect(issueChoices(before, page).map(row => row.id)).toEqual(["b", "c"]);
});
