import { describe, expect, test } from "vitest";
import { createScanGuard, FORGET_AFTER_MS, RETRY_AFTER_MS } from "./guard";

describe("scan guard", () => {
  test("the guard keeps multiple labels in view suppressed without evicting each other, and forgets once out of view", () => {
    let time = 1000;
    const guard = createScanGuard(() => time);
    guard.markMissed("A");
    guard.markMissed("B");
    // Both A and B stay in frame: neither evicts the other even past FORGET_AFTER_MS.
    for (let i = 0; i < 5; i++) {
      time += 500;
      guard.observe(["A", "B"]);
      expect(guard.shouldProcess("A")).toBe(false);
      expect(guard.shouldProcess("B")).toBe(false);
    }
    // Pan to B only across several frames: B stays refreshed while A expires after FORGET_AFTER_MS.
    for (let i = 0; i < 3; i++) {
      time += 500;
      guard.observe(["B"]);
    }
    expect(guard.shouldProcess("B")).toBe(false);
    expect(guard.shouldProcess("A")).toBe(true);

    // Moving to an empty scene (no observe calls) for >= FORGET_AFTER_MS expires B even when B returns first.
    time += FORGET_AFTER_MS;
    guard.observe(["B"]);
    expect(guard.shouldProcess("B")).toBe(true);
  });

  test("the guard asks again about a label whose lookup failed, after a while, per payload", () => {
    let time = 1000;
    const guard = createScanGuard(() => time);
    guard.markFailed("x");
    time += 1000;
    guard.markFailed("y");
    expect(guard.shouldProcess("x")).toBe(false);
    expect(guard.shouldProcess("y")).toBe(false);
    time += RETRY_AFTER_MS - 1000;
    expect(guard.shouldProcess("x")).toBe(true);
    expect(guard.shouldProcess("y")).toBe(false);
    time += 1000;
    expect(guard.shouldProcess("y")).toBe(true);
    guard.markFailed("x");
    guard.reset();
    expect(guard.shouldProcess("x")).toBe(true);
  });
});
