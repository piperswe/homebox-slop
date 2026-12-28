import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { claimInUse, exclusively, inTurn, strictSessionWrite } from "./lock";

let data: Map<string, string>;
/** The next reads miss what was written, like a tab that has not heard of it yet. */
let blind = 0;

beforeEach(() => {
  data = new Map();
  blind = 0;
  vi.stubGlobal("navigator", {});
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => (blind-- > 0 ? null : (data.get(key) ?? null)),
    setItem: (key: string, value: string) => void data.set(key, value),
    removeItem: (key: string) => void data.delete(key),
  });
});
afterEach(() => vi.unstubAllGlobals());

const turn = () => exclusively("x", async granted => granted);

describe("exclusively without Web Locks", () => {
  it("gives the turn to one of two tabs that both found it free", async () => {
    blind = 2;
    expect(await Promise.all([turn(), turn()])).toEqual([false, true]);
  });

  it("turns others away until the holder is done", async () => {
    let done!: () => void;
    const holding = exclusively("x", () => new Promise<void>(resolve => (done = resolve)));
    await vi.waitFor(() => expect(done).toBeDefined());
    expect(await turn()).toBe(false);
    done();
    await holding;
    expect(await turn()).toBe(true);
  });

  it("lets a waiting tab go after the holder, or give up", async () => {
    const order: string[] = [];
    let done!: () => void;
    const holding = exclusively("x", () => new Promise<void>(resolve => (done = resolve)));
    await vi.waitFor(() => expect(done).toBeDefined());

    await expect(inTurn("x", async () => order.push("never"), 1)).rejects.toThrow("timed out");
    const waiting = inTurn("x", async () => order.push("waiter"), 5_000);
    order.push("holder");
    done();
    await Promise.all([holding, waiting]);
    expect(order).toEqual(["holder", "waiter"]);
  });

  it("ignores the claim of a tab that is long gone", async () => {
    data.set("x/claim", JSON.stringify({ id: "gone", until: Date.now() - 1 }));
    expect(await turn()).toBe(true);
  });
});

it("does not run a task after its wait deadline", async () => {
  vi.useFakeTimers();
  try {
    data.set("x/claim", JSON.stringify({ id: "other", until: Date.now() + 60 }));
    const task = vi.fn(async () => "ran");
    const rejection = expect(inTurn("x", task, 50)).rejects.toThrow("timed out");
    await vi.advanceTimersByTimeAsync(500);
    await rejection;
    expect(task).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it("denies destructive fallback claims when storage refuses the proof", async () => {
  vi.spyOn(localStorage, "setItem").mockImplementation(() => {
    throw new Error("read-only storage");
  });
  const checked = vi.fn(async (granted: boolean) => granted);
  await expect(exclusively("pending-upload", checked, undefined, { strict: true })).resolves.toBe(false);
  expect(checked).toHaveBeenCalledWith(false);
  expect(data.size).toBe(0);
});

it("does not run a strict session write after the other writer's lease outlasts its wait", async () => {
  vi.useFakeTimers();
  try {
    data.set("session/write/claim", JSON.stringify({ id: "other", until: Date.now() + 30_000 }));
    const write = vi.fn(() => data.clear());
    const rejected = expect(strictSessionWrite("session/write", write)).rejects.toThrow("timed out");
    await vi.advanceTimersByTimeAsync(15_001);
    await rejected;
    expect(write).not.toHaveBeenCalled();
    expect(data.has("session/write/claim")).toBe(true);
  } finally {
    vi.useRealTimers();
  }
});

it("renews a live upload lease and releases it without a session write", async () => {
  vi.useFakeTimers();
  try {
    const finish = Promise.withResolvers<void>();
    const upload = exclusively(
      "upload",
      async granted => {
        expect(granted).toBe(true);
        await finish.promise;
      },
      1_000,
      { renew: true }
    );
    await vi.advanceTimersByTimeAsync(3_000);
    await expect(claimInUse("upload")).resolves.toBe(true);
    finish.resolve();
    await upload;
    await expect(claimInUse("upload")).resolves.toBe(false);
  } finally {
    vi.useRealTimers();
  }
});
