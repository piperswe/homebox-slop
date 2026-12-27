import { describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import { createRefreshGate } from "./refresh-gate";

describe("backup refresh polling", () => {
  it("accepts a terminal response despite multiple intervening poll ticks", async () => {
    const gate = createRefreshGate();
    const status = ref("running");
    const deferred = Promise.withResolvers<string>();
    const refresh = vi.fn(async (isCurrent: () => boolean) => {
      const result = await deferred.promise;
      if (isCurrent()) status.value = result;
    });

    const first = gate.run(refresh, true);
    await gate.run(refresh, true);
    await gate.run(refresh, true);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(status.value).toBe("running");

    deferred.resolve("completed");
    await first;
    expect(status.value).toBe("completed");
    await gate.run(refresh, true);
    expect(refresh).toHaveBeenCalledTimes(2);
  });

  it("allows explicit refreshes to supersede slow polls without reopening the poll gate early", async () => {
    const gate = createRefreshGate();
    const old = Promise.withResolvers<void>();
    const next = Promise.withResolvers<void>();
    const results: string[] = [];
    const first = gate.run(async current => {
      await old.promise;
      if (current()) results.push("old");
    }, true);
    const manual = gate.run(async current => {
      await next.promise;
      if (current()) results.push("manual");
    });
    old.resolve();
    await first;
    const poll = vi.fn(async () => {});
    await gate.run(poll, true);
    expect(poll).not.toHaveBeenCalled();
    next.resolve();
    await manual;
    expect(results).toEqual(["manual"]);
    await gate.run(poll, true);
    expect(poll).toHaveBeenCalledTimes(1);
  });

  it("invalidates the old collection without blocking the new scope or allowing its response to land", async () => {
    const gate = createRefreshGate();
    const old = Promise.withResolvers<void>();
    const next = Promise.withResolvers<void>();
    const results: string[] = [];
    const first = gate.run(async current => {
      await old.promise;
      if (current()) results.push("old collection");
    });
    gate.invalidate();
    const second = gate.run(async current => {
      await next.promise;
      if (current()) results.push("new collection");
    });
    old.resolve();
    await first;
    const poll = vi.fn(async () => {});
    await gate.run(poll, true);
    expect(poll).not.toHaveBeenCalled();
    next.resolve();
    await second;
    expect(results).toEqual(["new collection"]);
  });

  it("releases the poll gate even on errors", async () => {
    const gate = createRefreshGate();
    await expect(
      gate.run(async () => {
        throw new Error("network");
      }, true)
    ).rejects.toThrow("network");
    const refresh = vi.fn(async () => {});
    await gate.run(refresh, true);
    expect(refresh).toHaveBeenCalledOnce();
  });
});
