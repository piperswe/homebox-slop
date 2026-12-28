import { describe, expect, it, vi } from "vitest";
import { loadTagMembership, patchTagIds, tagChoices } from "./bulk-tags";

describe("live bulk tag membership", () => {
  it("uses current unique target sets for union and intersection, treating failed details as unknown", () => {
    const snapshots = new Map([
      ["a", ["both", "a-only", "both"]],
      ["b", ["both", "b-only"]],
    ]);
    expect(tagChoices(["a", "b"], snapshots)).toEqual({
      alreadyOnEveryItem: ["both"],
      presentOnAnyItem: ["both", "a-only", "b-only"],
      missing: 0,
    });
    expect(tagChoices(["a", "b", "failed"], snapshots)).toEqual({
      alreadyOnEveryItem: [],
      presentOnAnyItem: ["both", "a-only", "b-only"],
      missing: 1,
    });
    expect(tagChoices([], snapshots)).toEqual({ alreadyOnEveryItem: [], presentOnAnyItem: [], missing: 0 });
  });
  it("reads each target once, refuses cached results, bounds concurrency, retains successful reads", async () => {
    const signal = new AbortController().signal;
    let running = 0;
    let peak = 0;
    const get = vi.fn(async (id: string) => {
      running++;
      peak = Math.max(peak, running);
      await Promise.resolve();
      running--;
      return { error: id === "bad", fromCache: id === "cached", data: { tags: [{ id: `${id}-tag` }] } };
    });
    const result = await loadTagMembership(["a", "b", "bad", "cached", "a", "c"], get, signal, 2);
    expect(peak).toBe(2);
    expect(get).toHaveBeenCalledTimes(5);
    expect([...result.entries()]).toEqual([
      ["a", ["a-tag"]],
      ["b", ["b-tag"]],
      ["c", ["c-tag"]],
    ]);
  });
  it("does not apply or continue an aborted old dialog load", async () => {
    const controller = new AbortController();
    const get = vi.fn(async () => {
      controller.abort();
      return { error: false, data: { tags: [{ id: "old" }] } };
    });
    const result = await loadTagMembership(["a", "b"], get, controller.signal, 1);
    expect(get).toHaveBeenCalledTimes(1);
    expect(result.size).toBe(0);
  });
  it("preserves unrelated fresh server tags, deduplicates adds, and lets explicit removes win", () => {
    expect(patchTagIds(["old", "server", "remove"], ["old", "new", "remove"], ["remove"])).toEqual([
      "old",
      "server",
      "new",
    ]);
  });
});
