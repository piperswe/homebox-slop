import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { effectScope, type EffectScope } from "vue";
import { RETRY_PAUSE_MS, useUnavailableOffline } from "./use-unavailable-offline";

const listeners = new Set<(reconnected: boolean) => void>();
vi.mock("./use-connectivity", () => ({
  onVerifiedReachability: (listener: (reconnected: boolean) => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
}));
const { error } = vi.hoisted(() => ({ error: vi.fn() }));
vi.mock("@/components/ui/sonner", () => ({ toast: { error } }));

const reconnect = () => [...listeners].forEach(listener => listener(true));
const confirmOnline = () => [...listeners].forEach(listener => listener(false));
let scope: EffectScope;

beforeEach(() => {
  vi.stubGlobal("useNuxtApp", () => ({ $i18nGlobal: { t: (key: string) => key } }));
  scope = effectScope();
});
afterEach(() => {
  scope.stop();
  listeners.clear();
  error.mockClear();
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

test("a load that keeps failing while the server is well is not repeated at once", () => {
  vi.useFakeTimers();
  // As on a page: each failure starts a probe, which finds the server well.
  const refetch = vi.fn(() => {
    unavailable({ networkError: true });
  });
  const unavailable = scope.run(() => useUnavailableOffline(refetch))!;
  unavailable({ networkError: true });
  for (let probes = 0; probes < 5; probes++) confirmOnline();
  expect(refetch).toHaveBeenCalledTimes(1);

  vi.advanceTimersByTime(RETRY_PAUSE_MS);
  for (let probes = 0; probes < 5; probes++) confirmOnline();
  expect(refetch).toHaveBeenCalledTimes(2);

  // A server that was gone and came back is worth asking immediately.
  reconnect();
  expect(refetch).toHaveBeenCalledTimes(3);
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
