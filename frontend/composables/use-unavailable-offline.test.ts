import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { effectScope, type EffectScope } from "vue";
import { RETRY_PAUSE_MS, useUnavailableOffline } from "./use-unavailable-offline";

const listeners = new Set<(how: string) => void>();
vi.mock("./use-connectivity", () => ({
  onVerifiedReachability: (listener: (how: string) => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
  useConnectivity: () => ({ retry: probe }),
}));
const { error, probe } = vi.hoisted(() => ({ error: vi.fn(), probe: vi.fn(async () => {}) }));
vi.mock("@/components/ui/sonner", () => ({ toast: { error } }));

const reconnect = () => [...listeners].forEach(listener => listener("back"));
const answered = () => [...listeners].forEach(listener => listener("answered"));
const confirmOnline = () => [...listeners].forEach(listener => listener("checked"));
let scope: EffectScope;

beforeEach(() => {
  vi.stubGlobal("document", { visibilityState: "visible" });
  vi.stubGlobal("useNuxtApp", () => ({ $i18nGlobal: { t: (key: string) => key } }));
  scope = effectScope();
});
afterEach(() => {
  scope.stop();
  listeners.clear();
  error.mockClear();
  probe.mockReset();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("fetches again, once, when the server can be reached", () => {
  const refetch = vi.fn();
  const unavailable = scope.run(() => useUnavailableOffline(refetch))!;
  expect(unavailable({ networkError: true })).toBe(true);
  expect(unavailable({ networkError: true })).toBe(true);
  expect(error).toHaveBeenCalledWith("offline.not_cached", { id: "offline-not-cached" });
  reconnect();
  reconnect();
  expect(refetch).toHaveBeenCalledTimes(1);
});

test("a manual retry that is answered ends the wait, so a later probe cannot replace an edit", () => {
  const refetch = vi.fn();
  const unavailable = scope.run(() => useUnavailableOffline(refetch))!;
  unavailable({ networkError: true });
  expect(unavailable({})).toBe(false);
  reconnect();
  expect(refetch).not.toHaveBeenCalled();
});

test("a page that has been left neither reports nor fetches", () => {
  const refetch = vi.fn();
  const unavailable = scope.run(() => useUnavailableOffline(refetch))!;
  unavailable({ networkError: true });
  scope.stop();
  error.mockClear();
  expect(unavailable({ networkError: true })).toBe(false);
  reconnect();
  expect(refetch).not.toHaveBeenCalled();
  expect(error).not.toHaveBeenCalled();
});

describe("a load that keeps failing while the server is well", () => {
  /** As on a page: each failure starts a probe, which finds the server well. */
  function failing(fail = true) {
    vi.useFakeTimers();
    probe.mockImplementation(async () => confirmOnline());
    const times: number[] = [];
    const start = Date.now();
    const refetch = vi.fn(async () => {
      times.push(Date.now() - start);
      await Promise.resolve();
      report();
    });
    const page = { fail };
    const unavailable = scope.run(() => useUnavailableOffline(refetch))!;
    function report() {
      if (unavailable({ networkError: page.fail })) confirmOnline();
    }
    return { page, times, refetch, unavailable, report };
  }

  test("is repeated by itself, less and less often", async () => {
    const { times, report } = failing();
    report();
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    expect(times).toEqual([0, 2, 6, 14, 30, 62, 126, 190, 254].map(seconds => seconds * 1000));
    expect(error).toHaveBeenCalledTimes(1);
  });

  test("stops once it is answered", async () => {
    const { page, refetch, report } = failing();
    report();
    await vi.advanceTimersByTimeAsync(RETRY_PAUSE_MS - 1);
    expect(refetch).toHaveBeenCalledTimes(1);
    page.fail = false;
    await vi.advanceTimersByTimeAsync(1);
    expect(refetch).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    confirmOnline();
    reconnect();
    expect(refetch).toHaveBeenCalledTimes(2);
    expect(vi.getTimerCount()).toBe(0);
  });

  test("is repeated at once when the server or the network is back", async () => {
    const { refetch, report } = failing();
    report();
    await vi.advanceTimersByTimeAsync(RETRY_PAUSE_MS / 2);
    expect(refetch).toHaveBeenCalledTimes(1);
    confirmOnline();
    expect(refetch).toHaveBeenCalledTimes(1);
    reconnect();
    expect(refetch).toHaveBeenCalledTimes(2);
  });

  test("is repeated at once when the network came back during the attempt that failed", async () => {
    vi.useFakeTimers();
    const refetch = vi.fn();
    const unavailable = scope.run(() => useUnavailableOffline(refetch))!;
    unavailable({ networkError: true });
    confirmOnline();
    reconnect();
    expect(refetch).toHaveBeenCalledTimes(1);
    unavailable({ networkError: true });
    confirmOnline();
    expect(refetch).toHaveBeenCalledTimes(2);
  });

  test("is not repeated in the background, but as soon as the page is shown again", async () => {
    const { refetch, report } = failing();
    report();
    await vi.advanceTimersByTimeAsync(0);
    vi.stubGlobal("document", { visibilityState: "hidden" });
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    expect(refetch).toHaveBeenCalledTimes(1);
    expect(probe).not.toHaveBeenCalled();
    // The answer to a probe that was sent before the page was hidden.
    confirmOnline();
    reconnect();
    expect(refetch).toHaveBeenCalledTimes(1);
    // The monitor looks again when the page is shown.
    vi.stubGlobal("document", { visibilityState: "visible" });
    confirmOnline();
    expect(refetch).toHaveBeenCalledTimes(2);
  });

  test("is left alone once the page is gone", async () => {
    const { refetch, report } = failing();
    report();
    scope.stop();
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    expect(refetch).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
  });
});

test("only the server or the network coming back replaces a load under way", () => {
  vi.useFakeTimers();
  const refetch = vi.fn();
  let loading = false;
  const unavailable = scope.run(() =>
    useUnavailableOffline(
      () => refetch(),
      () => loading
    )
  )!;
  unavailable({ networkError: true });
  loading = true;
  confirmOnline();
  // Perhaps that very load, whose answer the page has yet to see.
  answered();
  expect(refetch).not.toHaveBeenCalled();
  // That load may fail without a word, so the server is asked again.
  vi.advanceTimersByTime(RETRY_PAUSE_MS);
  expect(probe).toHaveBeenCalledTimes(1);
  confirmOnline();
  vi.advanceTimersByTime(RETRY_PAUSE_MS);
  expect(probe).toHaveBeenCalledTimes(2);
  expect(refetch).not.toHaveBeenCalled();
  reconnect();
  expect(refetch).toHaveBeenCalledTimes(1);

  // An answer to something else is as good as a probe, and ends the pause.
  unavailable({ networkError: true });
  loading = false;
  confirmOnline();
  expect(refetch).toHaveBeenCalledTimes(1);
  answered();
  expect(refetch).toHaveBeenCalledTimes(2);
});

test("an answer ends the pause", () => {
  vi.useFakeTimers();
  const refetch = vi.fn();
  const unavailable = scope.run(() => useUnavailableOffline(refetch))!;
  unavailable({ networkError: true });
  confirmOnline();
  unavailable({});
  unavailable({ networkError: true });
  confirmOnline();
  expect(refetch).toHaveBeenCalledTimes(2);
});
