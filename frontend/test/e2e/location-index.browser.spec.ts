import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";
import type { TreeItem } from "../../lib/api/types/data-contracts";

test.use({ serviceWorkers: "block" });

async function signIn(page: Page) {
  const email = `tree-${crypto.randomUUID()}@example.test`;
  const password = "Location benchmark password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Tree Test", email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
}

const id = (n: number) => n.toString(16).padStart(8, "0") + "-0000-4000-8000-000000000000";
function fixture(items: boolean) {
  const rooms = Array.from({ length: 130 }, (_, i): TreeItem => ({
    id: id(i),
    type: "location",
    name: "Room " + i,
    children: [],
    containedItemCount: 0,
    hasListedItems: false,
  }));
  for (let i = 0; i < 2065; i++) {
    const room = rooms[i % 129]!;
    room.hasListedItems = true;
    if (i % 129 !== 128) room.containedItemCount!++;
    if (items) room.children.push({ id: id(1000 + i), name: "Object " + i, type: "item", children: [] });
  }
  for (let i = 10; i < rooms.length; i++) {
    const root = rooms[i % 10]!;
    root.children.push(rooms[i]!);
    root.containedItemCount! += rooms[i]!.containedItemCount!;
  }
  return rooms.slice(0, 10);
}

const endpoint = "**/api/v1/entities/tree?**";
const fullRequest = (url: string) => new URL(url).searchParams.get("withItems") === "true";
const payloads = [JSON.stringify(fixture(false)), JSON.stringify(fixture(true))];

test("profile direct and warm location navigation", async ({ page, browserName }) => {
  test.skip(!process.env.TREE_PROFILE || browserName !== "chromium", "Opt-in Chromium timing run");
  test.setTimeout(180000);
  await signIn(page);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: Number(process.env.TREE_PROFILE) });
  const requests: number[] = [];
  await cdp.send("Performance.enable");
  async function layout() {
    const { metrics } = await cdp.send("Performance.getMetrics");
    return metrics
      .filter(m => ["LayoutDuration", "RecalcStyleDuration"].includes(m.name))
      .reduce((n, m) => n + m.value, 0);
  }
  await page.route(endpoint, async route => {
    const full = fullRequest(route.request().url());
    requests.push(Number(full));
    await new Promise(resolve => setTimeout(resolve, full ? 268 : 123));
    await route.fulfill({ contentType: "application/json", body: payloads[Number(full)] });
  });
  await page.addInitScript(() => {
    performance.setResourceTimingBufferSize(3000);
    const json = Response.prototype.json;
    Response.prototype.json = async function () {
      if (!this.url.includes("/entities/tree")) return json.call(this);
      const start = performance.now();
      const result = await json.call(this);
      performance.measure("decode", { start });
      return result;
    };
    new PerformanceObserver(list => {
      for (const e of list.getEntries()) performance.measure("long", { start: e.startTime, duration: e.duration });
    }).observe({ type: "longtask" });
    new MutationObserver(() => {
      if (!document.querySelector("[data-rail-item]") || performance.getEntriesByName("tree").length) return;
      performance.mark("tree");
      requestAnimationFrame(() => requestAnimationFrame(() => performance.mark("painted")));
    }).observe(document, { subtree: true, childList: true });
  });
  for (const show of [false, true])
    for (const expanded of [false, true]) {
      const state = Object.fromEntries(Array.from({ length: 130 }, (_, i) => [id(i).slice(0, 8), expanded]));
      for (const warm of [false, true]) {
        requests.length = 0;
        const priorLayout = warm ? await layout() : 0;
        if (warm) {
          await page
            .locator('a[href="/locations"]:visible')
            .first()
            .evaluate(a => {
              performance.clearMarks();
              performance.clearMeasures();
              performance.clearResourceTimings();
              performance.mark("start");
              (a as HTMLElement).click();
            });
        } else {
          await page.goto(
            "/locations?showItems=" + show + "&locationTree=" + encodeURIComponent(JSON.stringify(state))
          );
        }
        await expect(page.locator("[data-rail-item]")).toHaveCount(expanded ? (show ? 2195 : 130) : 10, {
          timeout: 20000,
        });
        await page.waitForFunction(() => performance.getEntriesByName("painted").length);
        // Include background rendering and delivery of long task entries.
        await page.waitForTimeout(650);
        const metrics = await page.evaluate(() => {
          const start = performance.getEntriesByName("start")[0]?.startTime ?? 0;
          const mark = (name: string) => Math.round(performance.getEntriesByName(name)[0]!.startTime - start);
          const durations = (name: string) => performance.getEntriesByName(name).map(e => Math.round(e.duration));
          return {
            dom: mark("tree"),
            paint: mark("painted"),
            decode: durations("decode"),
            long: durations("long"),
            api: performance
              .getEntriesByType("resource")
              .filter(e => e.name.includes("/entities/tree"))
              .map(e => [Math.round(e.duration), (e as PerformanceResourceTiming).decodedBodySize]),
          };
        });
        const layoutMs = Math.round(1000 * ((await layout()) - priorLayout));
        console.log(JSON.stringify({ show, expanded, warm, requests, layoutMs, ...metrics }));
        if (!warm) {
          await page.locator('a[href="/home"]:visible').first().click();
          await expect(page.locator("[data-rail-item]")).toHaveCount(0);
        }
      }
    }
});

test("hidden items stay off the wire and global search waits for one full tree", async ({ page }) => {
  await signIn(page);
  const release = Promise.withResolvers<void>();
  let full = 0;
  let summaries = 0;
  const socket = Promise.withResolvers<import("@playwright/test").WebSocketRoute>();
  await page.routeWebSocket(
    url => url.pathname === "/api/v1/ws/events" && url.searchParams.has("tenant"),
    connection => socket.resolve(connection)
  );
  await page.route(endpoint, async route => {
    const items = fullRequest(route.request().url());
    if (items) {
      full++;
      await release.promise;
    } else summaries++;
    await route.fulfill({ json: fixture(items) });
  });
  await page.goto("/locations?showItems=false&keep=yes#here");
  const rows = page.locator("[data-rail-item]");
  await expect(rows).toHaveCount(10);
  const events = await socket.promise;
  const before = summaries;
  events.send(JSON.stringify({ event: "entity.mutation" }));
  await expect.poll(() => summaries).toBeGreaterThan(before);
  const search = page.getByRole("searchbox", { name: "Search locations" });
  await search.fill("Object 2064");
  await expect(page.getByText("No matching locations")).toBeVisible();
  expect(full).toBe(0);
  await search.clear();
  const toggle = page.getByRole("button", { name: "Show items" });
  await toggle.click();
  await expect.poll(() => full).toBe(1);
  await expect(rows).toHaveCount(10);
  await expect(page.getByText("Loading items…")).toBeVisible();
  if (process.env.TREE_SHOTS) await page.screenshot({ path: process.env.TREE_SHOTS + "/loading.png" });
  await search.fill("Object 2063");
  await expect(page.getByText("No matching locations")).toHaveCount(0);
  release.resolve();
  await expect(page.getByRole("link", { name: "Object 2063", exact: true })).toBeVisible();
  await search.clear();
  await page.getByRole("button", { name: "Expand tree" }).click();
  await expect(rows).toHaveCount(2195);
  await toggle.click();
  await expect(rows).toHaveCount(130);
  await expect(page).toHaveURL(/keep=yes.*#here/);
  expect(full).toBe(1);
});

test("failed item load keeps the summary and retry respects a collapse", async ({ page }) => {
  await signIn(page);
  const release = Promise.withResolvers<void>();
  let full = 0;
  await page.route(endpoint, async route => {
    const items = fullRequest(route.request().url());
    if (items && ++full === 1) {
      await release.promise;
      return route.fulfill({ status: 500, json: {} });
    }
    await route.fulfill({ json: fixture(items) });
  });
  await page.goto("/locations?showItems=false");
  await expect(page.locator("[data-rail-item]")).toHaveCount(10);
  await page.getByRole("button", { name: "Show items" }).click();
  const rows = page.locator("[data-rail-item]");
  await expect(rows).toHaveCount(10);
  await page.getByRole("button", { name: "Expand tree" }).click();
  await expect(rows).toHaveCount(130);
  release.resolve();
  await expect(page.getByRole("alert").filter({ hasText: "Could not load items" })).toBeVisible();
  await page.getByRole("button", { name: "Collapse tree" }).click();
  if (process.env.TREE_SHOTS) await page.screenshot({ path: process.env.TREE_SHOTS + "/error.png" });
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect.poll(() => full).toBe(2);
  await expect(page.getByText("Loading items…")).toHaveCount(0);
  await expect(rows).toHaveCount(10);
});

test("hidden tree keeps archived-only locations with zero owned items", async ({ page }) => {
  await signIn(page);
  const types: { id: string; isLocation: boolean }[] = await (await page.request.get("/api/v1/entity-types")).json();
  async function create(name: string, parentId?: string) {
    const response = await page.request.post("/api/v1/entities", {
      data: { name, quantity: 1, parentId, entityTypeId: types.find(t => t.isLocation === !parentId)!.id },
    });
    expect(response.status()).toBe(201);
    return (await response.json()).id as string;
  }
  const history = await create("Historical objects");
  await create("Empty storage");
  const item = await create("Retired watch", history);
  expect((await page.request.patch("/api/v1/entities/" + item, { data: { archived: true } })).ok()).toBeTruthy();
  await page.goto("/locations?showItems=false");
  await expect(page.getByText("Empty storage", { exact: true })).toBeVisible();
  await page.getByText("Hide empty locations").click();
  await expect(page.getByText("Empty storage", { exact: true })).toHaveCount(0);
  await expect(page.locator(`[data-rail-item="${history}"]`).getByTestId("location-count")).toHaveText("0");
});

test("hiding during a full request leaves the expanded summary intact", async ({ page }) => {
  await signIn(page);
  const release = Promise.withResolvers<void>();
  const finished = Promise.withResolvers<void>();
  let requests = 0;
  await page.route(endpoint, async route => {
    if (!fullRequest(route.request().url())) return route.fulfill({ json: fixture(false) });
    requests++;
    await release.promise;
    await route.fulfill({ json: fixture(true) });
    finished.resolve();
  });
  await page.goto("/locations?showItems=false");
  const rows = page.locator("[data-rail-item]");
  await expect(rows).toHaveCount(10);
  const toggle = page.getByRole("button", { name: "Show items" });
  await toggle.click();
  await expect.poll(() => requests).toBe(1);
  await page.getByRole("button", { name: "Expand tree" }).click();
  await toggle.click();
  release.resolve();
  await finished.promise;
  await expect(rows).toHaveCount(130);
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByText("Loading items…")).toHaveCount(0);
  expect(requests).toBe(1);
});
