import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { setSessionCookies } from "./session";
import type { IndexCounts, SearchIndexProgress } from "../../lib/api/classes/stats";

test.use({ serviceWorkers: "block" });

test("shows sanitized independent worker failures, retry times, and recovery without writes", async ({ page }) => {
  const email = `index-progress-${randomUUID()}@example.test`;
  const password = "Synthetic index progress regression password";
  expect(
    (
      await page.request.post("/api/v1/users/register", { data: { name: "Index fixture", email, password, token: "" } })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  const counts: IndexCounts = { enabled: true, total: 1, indexed: 0, stale: 0, noSignal: 0, ready: false };
  const lastAttemptAt = "2026-12-27T18:00:00Z";
  const lastSuccessAt = "2026-12-27T17:00:00Z";
  const nextRetryAt = "2026-12-27T19:00:00Z";
  let data: SearchIndexProgress = {
    enabled: true,
    experimental: true,
    text: { ...counts, worker: { state: "blocked", failure: "provider_access", lastAttemptAt, nextRetryAt } },
    photos: {
      ...counts,
      worker: { state: "backing_off", failure: "rate_limited", lastAttemptAt, lastSuccessAt, nextRetryAt },
    },
  };
  const methods: string[] = [];
  await page.route(
    url => url.pathname === "/api/v1/groups/statistics/search-index",
    async route => {
      methods.push(route.request().method());
      await route.fulfill({ json: data });
    }
  );
  await page.goto("/reports/search-index");
  await expect(page.getByRole("heading", { name: "Vector embedding progress" })).toBeVisible();
  await expect(page.getByText("Blocked", { exact: true })).toBeVisible();
  await expect(page.getByText("Backing off", { exact: true })).toBeVisible();
  await expect(page.getByText(/Check its credentials, permissions, or budget/)).toBeVisible();
  await expect(page.getByText(/provider is rate limiting requests/)).toBeVisible();
  await expect(page.getByText("Last attempt:", { exact: false })).toHaveCount(2);
  await expect(page.getByText("Last successful pass:", { exact: false })).toHaveCount(1);
  await expect(page.getByText("Next retry:", { exact: false })).toHaveCount(2);
  await expect(page.getByText(/indexed continuously in the background/)).toBeVisible();
  const refresh = page.getByRole("button", { name: "Refresh", exact: true });
  data = {
    ...data,
    text: { ...counts, worker: { state: "queued" } },
    photos: { ...counts, worker: { state: "working", lastAttemptAt } },
  };
  await refresh.click();
  await expect(page.getByText("Queued", { exact: true })).toBeVisible();
  await expect(page.getByText("Working", { exact: true })).toBeVisible();
  await expect(page.getByText(/provider refused|provider is rate limiting/)).toHaveCount(0);
  data = {
    ...data,
    text: { ...counts, indexed: 1, ready: true, worker: { state: "idle", lastSuccessAt } },
    photos: { ...counts, indexed: 1, ready: true, worker: { state: "idle", lastSuccessAt } },
  };
  await refresh.click();
  await expect(page.getByText("Idle", { exact: true })).toHaveCount(2);
  await expect(page.getByText("Ready", { exact: true })).toHaveCount(2);
  await expect(page.getByText("Next retry:", { exact: false })).toHaveCount(0);
  await expect(page.getByText("Last successful pass:", { exact: false })).toHaveCount(2);
  expect(methods.length).toBeGreaterThanOrEqual(3);
  expect(methods.every(method => method === "GET")).toBeTruthy();
});

test("switching a mounted collection hides its previous failure and rejects a late previous-tenant response", async ({
  page,
}) => {
  const email = `index-progress-scope-${randomUUID()}@example.test`;
  const password = "Synthetic index progress scope password";
  expect(
    (
      await page.request.post("/api/v1/users/register", {
        data: { name: "Index scope fixture", email, password, token: "" },
      })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  const self = await page.request.get("/api/v1/users/self");
  expect(self.ok()).toBeTruthy();
  const tenantA = (await self.json()).item.defaultGroupId as string;
  const second = await page.request.post("/api/v1/groups", { data: { name: "Second synthetic index collection" } });
  expect(second.ok()).toBeTruthy();
  const tenantB = (await second.json()).id as string;
  expect(tenantB).not.toBe(tenantA);
  const incomplete: IndexCounts = { enabled: true, total: 11, indexed: 0, stale: 0, noSignal: 0, ready: false };
  const ready: IndexCounts = { enabled: true, total: 2, indexed: 2, stale: 0, noSignal: 0, ready: true };
  const first: SearchIndexProgress = {
    enabled: true,
    experimental: true,
    text: {
      ...incomplete,
      worker: {
        state: "blocked",
        failure: "provider_access",
        lastAttemptAt: "2026-12-27T18:00:00Z",
        nextRetryAt: "2026-12-27T19:00:00Z",
      },
    },
    photos: { ...incomplete, worker: { state: "blocked", failure: "provider_access" } },
  };
  const lateA: SearchIndexProgress = {
    ...first,
    text: { ...incomplete, worker: { state: "backing_off", failure: "provider_unavailable" } },
  };
  const currentB: SearchIndexProgress = {
    ...first,
    text: { ...ready, worker: { state: "idle", lastSuccessAt: "2026-12-27T18:30:00Z" } },
    photos: { ...ready, worker: { state: "idle" } },
  };
  const requestedA = Promise.withResolvers<void>();
  const requestedB = Promise.withResolvers<void>();
  const releaseA = Promise.withResolvers<void>();
  const releaseB = Promise.withResolvers<void>();
  let holdA = false;
  const tenants: Array<string | null> = [];
  await page.route(
    url => url.pathname === "/api/v1/groups/statistics/search-index",
    async route => {
      expect(route.request().method()).toBe("GET");
      const tenant = await route.request().headerValue("X-Tenant");
      tenants.push(tenant);
      if (tenant === tenantB) {
        requestedB.resolve();
        await releaseB.promise;
        return route.fulfill({ json: currentB });
      }
      if (holdA) {
        expect(tenant).toBe(tenantA);
        requestedA.resolve();
        await releaseA.promise;
        return route.fulfill({ json: lateA });
      }
      expect(tenant === null || tenant === tenantA).toBeTruthy();
      return route.fulfill({ json: first });
    }
  );
  try {
    await page.goto("/reports/search-index");
    await expect(page.getByText("Blocked", { exact: true })).toHaveCount(2);
    await expect(page.getByText(/Check its credentials, permissions, or budget/)).toHaveCount(2);
    await expect.poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBe(tenantA);
    holdA = true;
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await requestedA.promise;
    // Use the same-tab collection preference event as the app's selection sync;
    // keep the report mounted while both HTTP responses are explicitly held.
    await page.evaluate(collectionId => {
      const key = "homebox/active-collection";
      const oldValue = sessionStorage.getItem(key);
      sessionStorage.setItem(key, collectionId);
      window.dispatchEvent(
        new StorageEvent("storage", { key, oldValue, newValue: collectionId, storageArea: sessionStorage })
      );
    }, tenantB);
    await requestedB.promise;
    expect(tenants.at(-1)).toBe(tenantB);
    await expect(page.getByText("Blocked", { exact: true })).toHaveCount(0);
    await expect(page.getByText(/Check its credentials, permissions, or budget/)).toHaveCount(0);
    await expect(page.getByText("Next retry:", { exact: false })).toHaveCount(0);
    await expect(page.getByText("Loading index progress…")).toBeVisible();
    releaseB.resolve();
    await expect(page.getByText("Idle", { exact: true })).toHaveCount(2);
    await expect(page.getByText("2 / 2 processed", { exact: true })).toHaveCount(2);
    const staleResponse = page.waitForResponse(
      async response =>
        new URL(response.url()).pathname === "/api/v1/groups/statistics/search-index" &&
        (await response.request().headerValue("X-Tenant")) === tenantA
    );
    releaseA.resolve();
    await staleResponse;
    // Let the delayed network handler and Vue update flush before asserting.
    await page.evaluate(
      () => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
    );
    await expect(page.getByText("Idle", { exact: true })).toHaveCount(2);
    await expect(page.getByText("2 / 2 processed", { exact: true })).toHaveCount(2);
    await expect(page.getByText("Backing off", { exact: true })).toHaveCount(0);
    await expect(page.getByText(/provider is temporarily unavailable/)).toHaveCount(0);
  } finally {
    releaseA.resolve();
    releaseB.resolve();
  }
});
