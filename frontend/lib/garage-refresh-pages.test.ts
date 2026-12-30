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

const issue = (id: string, severity: string) => ({ id, severity }) as IssueSummary;
const issuePage = (issues: IssueSummary[], version: number, nextCursor?: string) =>
  ({ issues, version, nextCursor }) as IssuePage;

it("reads issues from the first page, and one that is on two pages once", async () => {
  const read = vi.fn<(cursor?: string) => Promise<IssuePage | undefined>>(async after =>
    after ? issuePage([issue("a", "low")], 2) : issuePage([issue("b", "critical"), issue("a", "high")], 2, "a-cursor")
  );
  const page = await readIssuePages(read, 3);
  expect(page?.issues).toEqual([issue("b", "critical"), issue("a", "low")]);
  expect(page?.nextCursor).toBeUndefined();
  expect(read.mock.calls).toEqual([
    [undefined, 30],
    ["a-cursor", 30],
  ]);
});

it("reads the issues again when one of them changed on the way, also if more follow", async () => {
  const answers = [
    issuePage([issue("a", "high"), issue("b", "high")], 5, "b-cursor"),
    issuePage([issue("d", "low"), issue("e", "low")], 6, "e-cursor"), // Issue c is critical by now.
    issuePage([issue("c", "critical"), issue("a", "high")], 6, "a-cursor"),
    issuePage([issue("b", "high"), issue("d", "low")], 6, "d-cursor"),
  ];
  const read = vi.fn(async () => answers.shift());
  expect((await readIssuePages(read, 3))?.issues.map(row => row.id)).toEqual(["c", "a", "b", "d"]);
  expect(read).toHaveBeenCalledTimes(4);
});

it("gives up on issues that change all the time", async () => {
  let version = 0;
  const read = vi.fn(async () => issuePage([issue(`${++version}`, "high")], version, version % 2 ? "next" : undefined));
  expect((await readIssuePages(read, 2))?.issues.map(row => row.id)).toEqual(["5", "6"]);
  expect(read).toHaveBeenCalledTimes(6);
});

it("asks for all issues at once as long as the server allows it", async () => {
  const read = vi.fn<(cursor: string | undefined, limit: number) => Promise<IssuePage | undefined>>(async () =>
    issuePage([issue("a", "high")], 1)
  );
  for (const [depth, limit] of [
    [0, 30],
    [30, 30],
    [31, 60],
    [91, 100],
    [400, 100],
  ] as const) {
    await readIssuePages(read, depth);
    expect(read).toHaveBeenLastCalledWith(undefined, limit);
  }
});

it("keeps the chosen issue among the choices", () => {
  const before = [issue("a", "critical"), issue("b", "high")];
  const page = issuePage([issue("b", "high"), issue("c", "high")], 3, "c-cursor");
  expect(issueChoices(before, page, "a").map(row => row.id)).toEqual(["b", "c", "a"]);
  expect(issueChoices(before, page, "b").map(row => row.id)).toEqual(["b", "c"]);
  expect(issueChoices(before, page).map(row => row.id)).toEqual(["b", "c"]);
});
