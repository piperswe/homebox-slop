import { expect, it } from "vitest";
import { IntlMessageFormat } from "intl-messageformat";
import en from "../../locales/en.json";
import { progressed, stageFiles } from "./shared";

const run = (State: string, ...stages: string[]) => ({ ID: "run", State, Stages: stages.map(State => ({ State })) });

it("reports a polled run whose stage or state moved on, so the item is read again", () => {
  expect(progressed(run("running", "running", "queued"), run("running", "verified", "running"))).toBe(true);
  expect(progressed(run("running", "verified"), run("done", "verified"))).toBe(true);
});

it("stays quiet when nothing moved, on first load, and when another run is shown", () => {
  expect(progressed(run("running", "running"), run("running", "running"))).toBe(false);
  expect(progressed(undefined, run("done", "verified"))).toBe(false);
  expect(progressed(run("running", "running"), { ...run("done", "verified"), ID: "other" })).toBe(false);
});

it("counts only added files and links and keeps the reason with each link", () => {
  const link = { link: true, url: "https://files.example.org/manual.pdf", blocker: "Untrusted site" };
  const files = [{ link: false }, link, { ...link, skipped: "Already attached" }, { link: false, skipped: "Invalid" }];
  const platforms = [{ platform: "linux", architecture: "any", status: "built_in" }];
  const Decision = { files, platforms };
  expect(stageFiles({ Stage: "documents", Decision })).toEqual({
    counts: { files: 1, links: 1 },
    links: [link],
    platforms: [],
  });
  expect(stageFiles({ Stage: "drivers", Decision })?.platforms).toEqual(platforms);
  expect(stageFiles({ Stage: "record", Decision })).toBeUndefined();
  expect(stageFiles({ Stage: "drivers", Decision: null })).toBeUndefined();
  expect(stageFiles({ Stage: "documents", Decision: { files: null } })?.counts).toEqual({ files: 0, links: 0 });
});

it.each([
  [0, 1, "0 files archived, 1 link"],
  [1, 0, "1 file archived, 0 links"],
  [2, 3, "2 files archived, 3 links"],
] as const)("pluralizes %i files and %i links independently", (files, links, expected) => {
  expect(new IntlMessageFormat(en.enrich.file_counts, "en").format({ files, links })).toBe(expected);
});

it.each(["purchase", "warranty"])("shows archived evidence for %s", Stage => {
  expect(stageFiles({ Stage, Decision: { files: [{ link: false }] } })?.counts.files).toBe(1);
});
