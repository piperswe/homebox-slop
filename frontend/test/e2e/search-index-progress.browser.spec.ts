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
