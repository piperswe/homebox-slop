import { expect, it } from "vitest";
import { progressed } from "./shared";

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
