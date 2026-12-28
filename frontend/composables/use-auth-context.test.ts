import { expect, test, vi } from "vitest";
import { ref, watch } from "vue";
import type { PublicApi } from "~~/lib/api/public";
import { PUBLIC_AUTH_STATUS_KEY, useAuthContext } from "./use-auth-context";

const doubles = vi.hoisted(() => ({
  resetCollections: vi.fn(),
  resetCollectionCaches: vi.fn(),
  startOfflineSession: vi.fn(),
  endOfflineSession: vi.fn(async () => {}),
}));

vi.mock("./use-collections", () => ({ resetCollections: doubles.resetCollections }));
vi.mock("./use-collection-cache", () => ({ resetCollectionCaches: doubles.resetCollectionCaches }));
vi.mock("./use-connectivity", () => ({
  startOfflineSession: doubles.startOfflineSession,
  endOfflineSession: doubles.endOfflineSession,
}));
vi.mock("~~/lib/diagnostics/api-log", () => ({ apiLog: { clear: vi.fn() } }));

test("the original auth watcher sees replacement cookies after logout and login at a subpath", async () => {
  let token: string | null = null;
  let attachment: string | null = null;
  const readCookie = vi.fn((name: string, options: { path: string }) => {
    expect(options.path).toBe("/homebox/");
    return ref(name === "hb.auth.session" ? token : attachment);
  });
  vi.stubGlobal("useNuxtApp", () => ({ runWithContext: (callback: () => unknown) => callback() }));
  const clearNuxtData = vi.fn<(predicate: (key: string) => boolean) => void>();
  vi.stubGlobal("clearNuxtData", clearNuxtData);
  vi.stubGlobal("useAppBase", () => "/homebox/");
  vi.stubGlobal("useCookie", readCookie);
  const auth = useAuthContext();
  const observed: (boolean | null)[] = [];
  const stop = watch(
    () => auth.token,
    value => observed.push(value),
    { immediate: true, flush: "sync" }
  );
  const login = vi.fn(async () => {
    token = "true";
    attachment = "new-attachment";
    return { error: false };
  });
  const api = { login } as unknown as PublicApi;
  await auth.login(api, "first@example.test", "fixture-password", false);
  expect(auth.attachmentToken).toBe("new-attachment");
  expect(auth.sessionVersion).toBe(1);
  token = null;
  attachment = null;
  await auth.invalidateSession();
  expect(auth.sessionVersion).toBe(2);
  await auth.login(api, "second@example.test", "fixture-password", false);
  expect(auth.sessionVersion).toBe(3);
  expect(observed).toEqual([false, true, false, true]);
  expect(readCookie.mock.calls.every(call => call[1].path === "/homebox/")).toBe(true);
  expect(clearNuxtData).toHaveBeenCalledTimes(3);
  for (const [shouldClear] of clearNuxtData.mock.calls) {
    expect(shouldClear(PUBLIC_AUTH_STATUS_KEY)).toBe(false);
    expect(shouldClear("private-item")).toBe(true);
    expect(shouldClear("private-user-settings")).toBe(true);
    expect(shouldClear("public-auth-contact")).toBe(true);
  }
  expect(doubles.resetCollections).toHaveBeenCalledTimes(3);
  expect(doubles.startOfflineSession).toHaveBeenCalledTimes(2);
  expect(doubles.endOfflineSession).toHaveBeenCalledTimes(1);

  // A stopped Conditional UI ceremony must not reset the current account when
  // an already settled finish response arrives after its AbortSignal.
  const controller = new AbortController();
  const finish = vi.fn(async () => {
    controller.abort();
    return { error: false };
  });
  await auth.loginWithPasskey(
    { passkeyLoginFinish: finish } as unknown as PublicApi,
    "fixture-challenge",
    {} as Parameters<PublicApi["passkeyLoginFinish"]>[1],
    false,
    controller.signal
  );
  expect(auth.sessionVersion).toBe(3);
  expect(doubles.startOfflineSession).toHaveBeenCalledTimes(2);
  stop();
  vi.unstubAllGlobals();
});
