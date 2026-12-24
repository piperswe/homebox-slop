import { describe, expect, it, vi } from "vitest";
import { createLiveTree } from "../../components/Location/Tree/live-tree";
import { createRefreshRegistry } from "./refresh";

describe("refresh registry", () => {
  it("reports a failed handler without stopping the others", async () => {
    const registry = createRefreshRegistry();
    const ok = vi.fn().mockResolvedValue(undefined);
    registry.register(() => {
      throw new Error("offline");
    });
    registry.register(ok);

    expect(await registry.run()).toBe(false);
    expect(ok).toHaveBeenCalledOnce();
  });

  it("forgets unregistered handlers", async () => {
    const registry = createRefreshRegistry();
    const handler = vi.fn().mockResolvedValue(undefined);
    registry.register(handler)();

    expect(await registry.run()).toBe(true);
    expect(handler).not.toHaveBeenCalled();
  });
});

describe("live tree refresh", () => {
  it("keeps the tree and reports the failure when a reload fails", async () => {
    const load = vi.fn().mockResolvedValueOnce([]).mockRejectedValueOnce(new Error("offline"));
    const { tree, refresh, failed } = createLiveTree(load, () => {});

    await refresh();
    expect(failed.value).toBe(false);
    const loaded = tree.value;
    await refresh();
    expect(failed.value).toBe(true);
    expect(tree.value).toBe(loaded);
  });
});
