import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { effectScope, type EffectScope } from "vue";
import { useUnavailableOffline } from "./use-unavailable-offline";

const listeners = new Set<() => void>();
vi.mock("./use-connectivity", () => ({
  onVerifiedReachability: (listener: () => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
}));
const { error } = vi.hoisted(() => ({ error: vi.fn() }));
vi.mock("@/components/ui/sonner", () => ({ toast: { error } }));

const reconnect = () => [...listeners].forEach(listener => listener());
let scope: EffectScope;

beforeEach(() => {
  vi.stubGlobal("useNuxtApp", () => ({ $i18nGlobal: { t: (key: string) => key } }));
  scope = effectScope();
});
afterEach(() => {
  scope.stop();
  listeners.clear();
  error.mockClear();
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
