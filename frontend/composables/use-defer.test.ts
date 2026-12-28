import { describe, expect, it, vi } from "vitest";
import { useDefer } from "./use-defer";

describe("useDefer", () => {
  it("runs completion with the original arguments after success", () => {
    const seen: string[] = [];
    const run = useDefer(
      (value: string) => {
        seen.push(value);
      },
      (value: string) => value.toUpperCase()
    );

    expect(run("input")).toBe("INPUT");
    expect(seen).toEqual(["input"]);
  });

  it("waits for asynchronous success and preserves the original promise", async () => {
    const onComplete = vi.fn();
    let finish!: (value: string) => void;
    const pending = new Promise<string>(resolve => {
      finish = resolve;
    });
    const run = useDefer(onComplete, () => pending);
    expect(run()).toBe(pending);
    expect(onComplete).not.toHaveBeenCalled();

    finish("result");
    await expect(pending).resolves.toBe("result");
    expect(onComplete).toHaveBeenCalledTimes(1);
  });

  it("skips completion after either a throw or a rejection", async () => {
    const onComplete = vi.fn();
    const failure = new Error("operation failed");
    const sync = useDefer(onComplete, () => {
      throw failure;
    });
    expect(sync).toThrow(failure);

    const asyncRun = useDefer(onComplete, () => Promise.reject(failure));
    await expect(asyncRun()).rejects.toBe(failure);
    expect(onComplete).not.toHaveBeenCalled();
  });

  it("keeps the result when completion fails", () => {
    const log = vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      const failure = new Error("completion failed");
      const run = useDefer(
        () => {
          throw failure;
        },
        () => 42
      );

      expect(run()).toBe(42);
      expect(log).toHaveBeenCalledWith(failure);
    } finally {
      log.mockRestore();
    }
  });
});
