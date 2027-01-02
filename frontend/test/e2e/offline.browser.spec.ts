import { createServer, request as forward, type Server } from "node:http";
import type { AddressInfo, Socket } from "node:net";
import { expect, test, type APIRequestContext, type Page } from "../playwright";
import { setSessionCookies } from "./session";

/**
 * Read-only offline mode against the built app and its real service worker.
 *
 * The browser talks to HomeBox through a proxy that can be cut. Playwright's own
 * offline switch does not reach a service worker's requests in every browser, and
 * cutting the proxy is the case that matters: a phone with a network and no
 * server.
 */
function outage(upstream: string) {
  const target = new URL(upstream);
  const state = {
    cachedGroup: false,
    down: false,
    stalledItem: "",
    stalledReads: 0,
    stallSnapshot: false,
    stalledSnapshotReads: 0,
    writes: [] as string[],
  };
  const sockets = new Set<Socket>();

  const server: Server = createServer((req, res) => {
    if (state.stalledItem && req.url) {
      const { pathname } = new URL(req.url, target);
      const entityPath = `/api/v1/entities/${state.stalledItem}`;
      if (pathname === entityPath + "/detail-context") {
        state.stalledReads++;
        return;
      }
      if (state.stallSnapshot && pathname === entityPath) {
        state.stalledSnapshotReads++;
        return;
      }
      if (state.stallSnapshot && req.url === "/api/v1/groups?live=1") {
        res.writeHead(503).end();
        return;
      }
      if (!state.stallSnapshot && state.stalledReads && (pathname === "/api/v1/status" || pathname === entityPath)) {
        res.writeHead(504).end();
        return;
      }
    }
    if (state.down) {
      req.socket.destroy();
      return;
    }
    if (req.method !== "GET" && req.method !== "HEAD") state.writes.push(`${req.method} ${req.url}`);
    const proxied = forward(
      { host: target.hostname, port: target.port, path: req.url, method: req.method, headers: req.headers },
      answer => {
        if (state.cachedGroup && req.url === "/api/v1/groups") answer.headers["x-hb-cache"] = "hit";
        res.writeHead(answer.statusCode ?? 502, answer.headers);
        answer.pipe(res);
      }
    );
    proxied.on("error", () => res.destroy());
    req.pipe(proxied);
  });
  server.on("connection", socket => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
  });

  return {
    state,
    async start() {
      await new Promise<void>(resolve => server.listen(0, "127.0.0.1", resolve));
      return `http://localhost:${(server.address() as AddressInfo).port}`;
    },
    cut() {
      state.down = true;
      sockets.forEach(socket => socket.destroy());
    },
    async stop() {
      sockets.forEach(socket => socket.destroy());
      await new Promise(resolve => server.close(resolve));
    },
  };
}

async function signUp(request: APIRequestContext) {
  const email = `offline-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";
  // Sign-up is rate limited per address.
  await expect(async () => {
    const registered = await request.post("/api/v1/users/register", {
      data: { name: "Offline Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  return (await login.json()) as { token: string; attachmentToken: string };
}

/** The app also notices on its own, which takes the banner and its button away mid-click. */
async function reconnect(page: Page) {
  const banner = page.getByTestId("offline-banner");
  await banner
    .getByRole("button", { name: "Retry connection" })
    .click({ timeout: 5_000 })
    .catch(() => undefined);
  await expect(banner).toHaveCount(0, { timeout: 30_000 });
}

/** Waits until the service worker is serving the page, then loads it through the worker. */
async function throughWorker(page: Page, url: string) {
  await page.goto(url);
  await page.waitForFunction(() => !!navigator.serviceWorker.controller, undefined, { timeout: 30_000 });
  await page.reload();
  await page.waitForLoadState("networkidle");
}

test("offline data follows the worker controller and recovers from a failed refresh", async ({ page, request }) => {
  const session = await signUp(request);
  await setSessionCookies(page, session);
  await page.addInitScript(() => {
    Object.defineProperty(navigator.serviceWorker, "controller", { configurable: true, value: null });
    navigator.serviceWorker.addEventListener("controllerchange", event => {
      if (event.isTrusted) event.stopImmediatePropagation();
    });
  });
  await page.goto("/profile?tab=device");
  const panel = page.getByTestId("offline-data");
  const refresh = panel.getByRole("button", { name: "Refresh cached data" });
  await expect(panel.getByText("Starts after the next reload")).toBeVisible();
  await expect(refresh).toBeDisabled();

  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
    Reflect.deleteProperty(navigator.serviceWorker, "controller");
  });
  await page.waitForFunction(() => Boolean(navigator.serviceWorker.controller));
  await page.evaluate(() => navigator.serviceWorker.dispatchEvent(new Event("controllerchange")));
  await expect(panel.getByText("Active", { exact: true })).toBeVisible();
  await expect(refresh).toBeEnabled();
  await page.waitForLoadState("networkidle");

  await page.evaluate(() => {
    const open = CacheStorage.prototype.open;
    let reject = true;
    CacheStorage.prototype.open = function (name) {
      if (reject && name === "hb-api-v1") {
        reject = false;
        return Promise.reject(new Error("fixture cache failure"));
      }
      return open.call(this, name);
    };
  });
  await refresh.click();
  await expect(page.getByText("Couldn't refresh the cached data.")).toBeVisible();
  await expect(refresh).toBeEnabled();
});

test("first sign-in downloads core data under the selected tenant", async ({ page, request, baseURL }) => {
  const session = await signUp(request);
  const self = await request.get("/api/v1/users/self", { headers: { Authorization: session.token } });
  expect(self.ok()).toBeTruthy();
  const { item: user } = (await self.json()) as { item: { id: string; defaultGroupId: string } };
  await throughWorker(page, new URL("/", baseURL).href);
  await setSessionCookies(page, session);
  await page.goto("/tags");
  await expect
    .poll(
      () =>
        page.evaluate(
          async ({ owner, tenant }) => {
            const cache = await caches.open("hb-api-v1");
            const keys = (await cache.keys()).map(key => new URL(key.url));
            const urls = keys
              .filter(url => url.searchParams.get("__owner") === owner && url.searchParams.get("__tenant") === tenant)
              .map(url => {
                url.searchParams.delete("__owner");
                url.searchParams.delete("__tenant");
                return url.pathname + url.search;
              });
            return [
              "/api/v1/entities/tree?withItems=false",
              "/api/v1/entities?filterChildren=true&isLocation=true&page=1&pageSize=500",
              "/api/v1/entities?filterChildren=false&includeArchived=true&isLocation=true&page=1&pageSize=500",
            ].every(path => urls.includes(path));
          },
          { owner: user.id, tenant: user.defaultGroupId }
        ),
      { timeout: 30_000 }
    )
    .toBe(true);
});

test("browses cached data read-only while the server is out of reach", async ({ page, request, baseURL }) => {
  test.setTimeout(150_000);
  const session = await signUp(request);
  const created = await request.post("/api/v1/entities", {
    headers: { Authorization: session.token },
    data: { name: "Offline lantern", description: "", quantity: 3, tagIds: [] },
  });
  expect(created.ok()).toBeTruthy();
  const itemId = ((await created.json()) as { id: string }).id;

  const child = await request.post("/api/v1/entities", {
    headers: { Authorization: session.token },
    data: { name: "Lantern bulb", quantity: 1, parentId: itemId },
  });
  expect(child.ok()).toBeTruthy();
  const childId = (await child.json()).id;
  // The app under test is only there when the built frontend is served.
  const worker = await request.get("/sw.js");
  test.skip(!worker.headers()["content-type"]?.includes("javascript"), "needs the built app");

  const proxy = outage(baseURL!);
  const origin = await proxy.start();
  try {
    await setSessionCookies(page, session);
    // The same session, for the proxy's port.
    const cookies = await page.context().cookies();
    await page.context().addCookies(cookies.map(c => ({ ...c, domain: "localhost" })));

    proxy.state.cachedGroup = true;
    await throughWorker(page, `${origin}/item/${childId}`);
    await page.goto(`${origin}/item/${itemId}`);
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("heading", { name: "Offline lantern" })).toBeVisible();
    await expect(page.getByTestId("offline-banner")).toHaveCount(0);

    await expect(page.getByRole("link", { name: "Edit", exact: true })).toBeVisible();
    proxy.state.cachedGroup = false;

    proxy.state.stalledItem = itemId;
    proxy.state.cachedGroup = true;
    await page.reload({ waitUntil: "domcontentloaded" });
    await expect.poll(() => proxy.state.stalledReads, { timeout: 15_000 }).toBeGreaterThan(0);
    await expect(page.getByRole("heading", { name: "Offline lantern" })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("link", { name: "Edit", exact: true })).toHaveCount(0);
    proxy.state.stalledItem = "";
    proxy.state.cachedGroup = false;
    await page.evaluate(() => window.dispatchEvent(new Event("online")));
    await reconnect(page);
    await expect(page.getByRole("link", { name: "Edit", exact: true })).toBeVisible();

    async function createUncachedItem(name: string): Promise<string> {
      const response = await request.post("/api/v1/entities", {
        headers: { Authorization: session.token },
        data: { name, quantity: 1 },
      });
      expect(response.ok()).toBeTruthy();
      return (await response.json()).id;
    }
    const stalledId = await createUncachedItem("Stalled lantern");
    proxy.state.stalledItem = stalledId;
    proxy.state.stallSnapshot = true;
    proxy.state.cachedGroup = true;
    await page.goto(`${origin}/item/${stalledId}`);
    await expect.poll(() => proxy.state.stalledSnapshotReads, { timeout: 20_000 }).toBeGreaterThan(0);
    await expect(page.getByText("This page isn't available offline.")).toBeVisible({ timeout: 15_000 });
    proxy.state.stalledItem = "";
    proxy.state.stallSnapshot = false;
    proxy.state.cachedGroup = false;
    await page.evaluate(() => window.dispatchEvent(new Event("online")));
    await expect(page.getByRole("heading", { name: "Stalled lantern" })).toBeVisible();
    await expect(page.getByRole("link", { name: "Edit", exact: true })).toBeVisible();
    await page.goto(`${origin}/item/${itemId}`);
    await expect(page.getByRole("heading", { name: "Offline lantern", exact: true })).toBeVisible();

    const uncachedId = await createUncachedItem("Uncached lantern");
    // Old workers shared a cache key for full and redacted entity responses.
    const seeded = await page.evaluate(async id => {
      const cache = await caches.open("hb-api-v1");
      const key = (await cache.keys()).find(req => {
        const url = new URL(req.url);
        return (
          url.pathname === "/api/v1/entities/" + id &&
          url.searchParams.has("__owner") &&
          url.searchParams.has("__tenant")
        );
      });
      if (!key) return false;
      const original = await cache.match(key);
      const data = await original!.json();
      await cache.put(key, Response.json({ ...data, serialNumber: "PRE-UPGRADE-SECRET" }));
      return true;
    }, itemId);
    expect(seeded).toBe(true);
    proxy.cut();
    proxy.state.writes.length = 0;
    await page.context().setOffline(true);
    await expect(page.getByTestId("offline-banner")).toBeVisible({ timeout: 15000 });
    await page.getByRole("tab", { name: "Contents", exact: true }).click();
    await page
      .getByRole("link", { name: /Lantern bulb/ })
      .first()
      .click();
    await expect(page.getByRole("heading", { name: "Lantern bulb", exact: true })).toBeVisible();
    await page.goBack();
    await expect(page.getByRole("heading", { name: "Offline lantern", exact: true })).toBeVisible();
    await page.context().setOffline(false);
    await page.reload();

    // The app shell and the item both come from the cache.
    await expect(page.getByRole("heading", { name: "Offline lantern" })).toBeVisible({ timeout: 30_000 });
    const banner = page.getByTestId("offline-banner");
    await expect(banner).toContainText("viewing cached data (read-only)", { timeout: 30_000 });
    await expect(banner).toContainText("cannot be reached");
    await expect(page.locator("body")).not.toContainText("PRE-UPGRADE-SECRET");
    await expect(page.getByRole("link", { name: "Edit", exact: true })).toHaveCount(0);

    for (const suffix of ["?tab=service", "?tab=maintenance", "/maintenance", "/edit"]) {
      await page.goto(`${origin}/item/${itemId}${suffix}`);
      await expect(page.getByText("This section or record is unavailable.")).toBeVisible();
      if (suffix.startsWith("?"))
        await expect(page.getByRole("tab", { name: "Overview", selected: true })).toBeVisible();
      await expect(page.locator("body")).not.toContainText("PRE-UPGRADE-SECRET");
    }
    await page.goto(`${origin}/item/${itemId}`);
    await expect(banner).toBeVisible();
    const create = page.getByRole("button", { name: "Add", exact: true });
    await expect(create).toHaveAttribute("aria-disabled", "true");
    await create.click({ force: true });
    await expect(page.getByText("HomeBox is read-only while offline").first()).toBeVisible();
    await expect(page.getByRole("menuitem")).toHaveCount(0);

    await page.goto(`${origin}/item/${uncachedId}`);
    await expect(page.getByText("This page isn't available offline.")).toBeVisible();
    proxy.state.down = false;
    await reconnect(page);
    await expect(page.getByRole("heading", { name: "Uncached lantern" })).toBeVisible();
    await expect(page.getByRole("link", { name: "Edit", exact: true })).toBeVisible();
    await expect(create).not.toHaveAttribute("aria-disabled", "true");
    // Nothing tried while offline is sent afterwards.
    expect(proxy.state.writes.filter(write => write.includes("/entities"))).toEqual([]);
  } finally {
    await proxy.stop();
  }
});

test("syncs a preference changed offline without undoing its sibling changed elsewhere", async ({
  page,
  request,
  baseURL,
}) => {
  test.setTimeout(150_000);
  const session = await signUp(request);
  const headers = { Authorization: session.token };
  const duplicate = { copyMaintenance: false, copyAttachments: true, copyCustomFields: true, copyPrefixOverride: null };
  const save = async (duplicateSettings: typeof duplicate) => {
    const saved = await request.put("/api/v1/users/self/settings", { headers, data: { duplicateSettings } });
    expect(saved.ok()).toBeTruthy();
  };
  const onServer = async () => {
    const response = await request.get("/api/v1/users/self/settings", { headers });
    return ((await response.json()) as { item: { duplicateSettings: typeof duplicate } }).item.duplicateSettings;
  };
  await save(duplicate);

  const worker = await request.get("/sw.js");
  test.skip(!worker.headers()["content-type"]?.includes("javascript"), "needs the built app");

  const proxy = outage(baseURL!);
  const origin = await proxy.start();
  try {
    await setSessionCookies(page, session);
    const cookies = await page.context().cookies();
    await page.context().addCookies(cookies.map(c => ({ ...c, domain: "localhost" })));
    await throughWorker(page, `${origin}/profile`);

    proxy.cut();
    await page.reload();
    await expect(page.getByTestId("offline-banner")).toBeVisible({ timeout: 30_000 });

    // As another tab would, which is one way a preference changes.
    await page.evaluate(() => {
      const key = "homebox/preferences/location";
      const preferences = JSON.parse(localStorage.getItem(key)!);
      preferences.duplicateSettings.copyMaintenance = true;
      const newValue = JSON.stringify(preferences);
      localStorage.setItem(key, newValue);
      window.dispatchEvent(new StorageEvent("storage", { key, newValue, storageArea: localStorage }));
    });
    await expect
      .poll(() => page.evaluate(() => localStorage.getItem("homebox/preferences/unsynced")))
      .toBe(JSON.stringify({ duplicateSettings: { copyMaintenance: true } }));

    // Another device changes the sibling while this one is still away.
    await save({ ...duplicate, copyAttachments: false });

    proxy.state.down = false;
    await reconnect(page);
    await expect.poll(onServer).toMatchObject({ copyMaintenance: true, copyAttachments: false });
    await expect.poll(() => page.evaluate(() => localStorage.getItem("homebox/preferences/unsynced"))).toBeNull();
  } finally {
    await proxy.stop();
  }
});

test("Garage private reads are purged on worker upgrade and bypass offline caches", async ({
  page,
  request,
  baseURL,
}) => {
  test.setTimeout(150_000);
  const session = await signUp(request);
  const headers = { Authorization: session.token };
  const groupResponse = await request.get("/api/v1/groups", { headers });
  expect(groupResponse.ok()).toBeTruthy();
  const group = await groupResponse.json();
  const enabled = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(enabled.ok()).toBeTruthy();
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Offline parts fixture", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const inventoryPath = `/api/v1/entities/${id}`;
  const uploaded = await request.post(`${inventoryPath}/attachments`, {
    headers,
    multipart: {
      name: "ownership-fixture.txt",
      file: { name: "ownership-fixture.txt", mimeType: "text/plain", buffer: Buffer.from("Ownership evidence") },
    },
  });
  expect(uploaded.ok()).toBeTruthy();
  const attachmentPath = `${inventoryPath}/attachments/${(await uploaded.json()).attachments[0].id}`;
  const paths = [
    `${inventoryPath}/detail-context`,
    `${inventoryPath}/installations`,
    `${inventoryPath}/installations/usage?dimension=distance&unit=mi`,
    `${inventoryPath}/components`,
    `${inventoryPath}/components/work`,
    `${inventoryPath}/components/compatibility`,
    `${inventoryPath}/appointments`,
    `${inventoryPath}/tire-sets`,
    `${inventoryPath}/wheel-item`,
    `${inventoryPath}/wheel-measurements`,
    `${inventoryPath}/connectors`,
    `${inventoryPath}/garage-ownership`,
    `${inventoryPath}/garage-ownership/documents?category=title`,
    `${inventoryPath}/issues`,
    `${inventoryPath}/inspections`,
    `${inventoryPath}/restoration-projects`,
    `${attachmentPath}?garageEvidence=true`,
    "/api/v1/garage/warranties",
  ];
  const projections = ["detail-context/activity", "detail-context/work"].map(path => inventoryPath + "/" + path);
  const ordinary = [`${inventoryPath}?legacy-inventory-fixture`, attachmentPath];
  const proxy = outage(baseURL!);
  const host = await proxy.start();
  const seed = (legacy: string[]) =>
    page.evaluate(async paths => {
      const old = await caches.open("hb-api-v1");
      await Promise.all(paths.map(path => old.put(path, new Response('{"legacy":true}'))));
    }, legacy);
  const cached = (candidates: string[]) =>
    page.evaluate(async paths => (await Promise.all(paths.map(path => caches.match(path)))).map(Boolean), candidates);
  const fetchStatuses = () =>
    page.evaluate(
      ({ paths, headers }) =>
        Promise.all(
          paths.map(path =>
            fetch(path, { headers }).then(
              r => r.status,
              () => 0
            )
          )
        ),
      { paths, headers }
    );
  try {
    await page.goto(host + "/api/v1/status");
    await seed([...paths, ...ordinary, ...projections]);
    // Totals from before Home, Value and Insurance shared one definition.
    const totals = ["/api/v1/value", "/api/v1/groups/statistics", "/api/v1/groups/statistics/tags"];
    const listing = "/api/v1/entities?totals-fixture";
    await seed(totals);
    await page.evaluate(async path => {
      const cache = await caches.open("hb-api-v1");
      await cache.put(path, Response.json({ items: [], total: 0, totalPrice: 1100 }));
    }, listing);
    // Register from a plain API document so account initialization cannot clear the fixture cache.
    await page.evaluate(() => navigator.serviceWorker.register("/sw.js", { scope: "/" }));
    await expect
      .poll(() =>
        page.evaluate(async () => {
          const registration = await navigator.serviceWorker.getRegistration("/");
          const worker = registration?.active;
          return (
            worker?.scriptURL === new URL("/sw.js", location.href).href &&
            worker.state === "activated" &&
            navigator.serviceWorker.controller === worker
          );
        })
      )
      .toBe(true);
    expect(await cached(paths)).toEqual(paths.map(() => false));
    expect(await cached(ordinary)).toEqual([true, true]);
    expect(await cached(projections)).toEqual(projections.map(() => false));
    expect(await cached(totals)).toEqual(totals.map(() => false));
    expect(await page.evaluate(async path => (await caches.match(path))!.json(), listing)).toEqual({
      items: [],
      total: 0,
    });
    expect(await fetchStatuses()).toEqual(paths.map(() => 200));
    expect(await cached(paths)).toEqual(paths.map(() => false));

    await seed([...paths, ...projections]);
    proxy.cut();
    const readOffline = await page.evaluate(async urls => {
      return Promise.all(
        urls.map(url =>
          fetch(url).then(
            response => response.ok,
            () => false
          )
        )
      );
    }, projections);
    expect(readOffline).toEqual(projections.map(() => false));
    expect(await fetchStatuses()).toEqual(paths.map(() => 0));
  } finally {
    await proxy.stop();
  }
});

test("Garage private reads bypass cached responses after an account change", async ({ page, request, baseURL }) => {
  test.setTimeout(150_000);
  const first = await signUp(request);
  const headers = { Authorization: first.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: group.name, currency: group.currency, garage: { enabled: true } },
      })
    ).ok()
  ).toBeTruthy();
  const item = await (
    await request.post("/api/v1/entities", {
      headers,
      data: { name: "Private offline vehicle", quantity: 1 },
    })
  ).json();
  const vin = "1M8GDM9AXKP042788";
  expect(
    (
      await request.put(`/api/v1/entities/${item.id}/vehicle`, {
        headers,
        data: { kind: "automobile", requestKey: "offline-check", vin },
      })
    ).ok()
  ).toBeTruthy();

  const metersPath = `/api/v1/entities/${item.id}/meters`;
  const meterResponse = await request.post(metersPath, {
    headers,
    data: {
      name: "Private usage fixture",
      dimension: "duration",
      mode: "counter",
      displayUnit: "h",
      requestKey: "offline-meter",
    },
  });
  expect(meterResponse.ok()).toBeTruthy();
  const meter = await meterResponse.json();
  const historyPath = `${metersPath}/${meter.id}`;
  const observation = await request.post(`${historyPath}/readings`, {
    headers,
    data: { at: { date: "2025-04-01", order: 1 }, rawValue: "123456.75", unit: "h", requestKey: "offline-reading" },
  });
  expect(observation.ok()).toBeTruthy();

  const second = await signUp(request);

  const proxy = outage(baseURL!);
  const host = await proxy.start();
  const detailPath = `/api/v1/entities/${item.id}/vehicle?identifiers=true`;
  const appointmentsPath = `/api/v1/entities/${item.id}/appointments`;
  const oldAppointmentDetail = `${appointmentsPath}/${crypto.randomUUID()}`;
  const connectorsPath = `/api/v1/entities/${item.id}/connectors`;
  const oldDraftPath = `/api/v1/entities/${item.id}/connector-drafts/${crypto.randomUUID()}`;
  const capturePath = `/api/v1/entities/${item.id}/capture`;
  const oldCaptureDetail = `${capturePath}/${crypto.randomUUID()}`;
  const costsPath = `/api/v1/entities/${item.id}/ownership-costs`;
  const energyPath = `/api/v1/entities/${item.id}/energy?includeStations=true`;
  const energySourcesPath = `/api/v1/entities/${item.id}/energy/sources?stream=fuel&at=2025-04-01T12:00:00Z`;
  const privatePaths = [
    detailPath,
    historyPath,
    appointmentsPath,
    oldAppointmentDetail,
    connectorsPath,
    oldDraftPath,
    capturePath,
    oldCaptureDetail,
    costsPath,
    energyPath,
    energySourcesPath,
    ...[
      "installations",
      "components",
      "tire-sets",
      "wheel-item",
      "wheel-measurements",
      "issues",
      "inspections",
      "restoration-projects",
      "buyer-history/preview",
    ].map(route => `/api/v1/entities/${item.id}/${route}`),
  ];
  const cached = () =>
    page.evaluate(async paths => (await Promise.all(paths.map(path => caches.match(path)))).map(Boolean), privatePaths);
  try {
    await page.goto(host + "/api/v1/status");
    await page.evaluate(async paths => {
      const old = await caches.open("hb-api-v1");
      await Promise.all(paths.map(path => old.put(path, new Response('{"legacy":"garage data"}'))));
    }, privatePaths);
    await setSessionCookies(page, first, host);
    await throughWorker(page, host + `/garage/${item.id}`);
    expect(await cached()).toEqual(privatePaths.map(() => false));

    await expect(page.getByRole("heading", { name: "Private offline vehicle" })).toBeVisible();
    await page.getByRole("button", { name: "Show identifiers" }).click();
    await expect(page.getByText(vin, { exact: true })).toBeVisible();
    await page.getByRole("tab", { name: "Usage", exact: true }).click();
    await expect(page.getByText("123,456.75 h", { exact: true }).first()).toBeVisible();
    for (const path of [appointmentsPath, connectorsPath, capturePath, costsPath, energyPath, energySourcesPath]) {
      expect(await page.evaluate(async url => (await fetch(url)).ok, path)).toBe(true);
    }
    expect(await cached()).toEqual(privatePaths.map(() => false));

    await setSessionCookies(page, second, host);
    await page.reload();
    const otherAccountRead = await page.request.get(host + detailPath);
    expect(otherAccountRead.status()).toBe(404);
    const otherUsage = await page.request.get(host + historyPath);
    expect(otherUsage.status()).toBe(404);
    expect((await page.request.get(host + appointmentsPath)).status()).toBe(404);
    expect((await page.request.get(host + connectorsPath)).status()).toBe(404);
    expect((await page.request.get(host + capturePath)).status()).toBe(404);
    expect((await page.request.get(host + costsPath)).status()).toBe(404);
    expect((await page.request.get(host + energyPath)).status()).toBe(404);
    expect((await page.request.get(host + energySourcesPath)).status()).toBe(404);
    await expect(page.getByText(vin, { exact: true })).toHaveCount(0);
    await expect(page.getByText("123,456.75 h", { exact: true })).toHaveCount(0);
    await page.waitForFunction(() => !!navigator.serviceWorker.controller);
    proxy.cut();
    const offlinePrivateReads = await page.evaluate(
      paths =>
        Promise.all(
          paths.map(path =>
            fetch(path).then(
              response => response.ok,
              () => false
            )
          )
        ),
      privatePaths
    );
    expect(offlinePrivateReads).toEqual(privatePaths.map(() => false));
    await expect(page.getByText(vin, { exact: true })).toHaveCount(0);
  } finally {
    await proxy.stop();
  }
});

test("a deleted item stays unavailable after going offline", async ({ page, request, baseURL }) => {
  test.setTimeout(150_000);
  const worker = await request.get("/sw.js");
  test.skip(!worker.headers()["content-type"]?.includes("javascript"), "needs the built app");
  const session = await signUp(request);
  const headers = { Authorization: session.token };
  const created = await request.post("/api/v1/entities", {
    headers,
    data: {
      name: "Retired lantern",
      description: "Private lantern notes",
      quantity: 1,
      tagIds: [],
    },
  });
  expect(created.ok()).toBeTruthy();
  const path = "/api/v1/entities/" + (await created.json()).id;
  const proxy = outage(baseURL!);
  const origin = await proxy.start();
  try {
    await setSessionCookies(page, session, origin);
    await throughWorker(page, origin + path.replace("/api/v1/entities/", "/item/"));
    const heading = page.getByRole("heading", { name: "Retired lantern" });
    await expect(heading).toBeVisible();
    const saved = () =>
      page.evaluate(async prefix => {
        const keys = await (await caches.open("hb-api-v1")).keys();
        return keys.map(key => new URL(key.url).pathname).filter(path => path.startsWith(prefix));
      }, path);
    await expect.poll(saved).toContain(path);
    expect((await request.delete(path, { headers })).ok()).toBeTruthy();
    await page.reload({ waitUntil: "networkidle" });
    await expect.poll(saved).toEqual([]);
    proxy.cut();
    await page.reload({ waitUntil: "networkidle" });
    await expect(page.getByTestId("offline-banner")).toBeVisible();
    await expect(heading).toHaveCount(0);
    await expect(page.getByText("Private lantern notes")).toHaveCount(0);
  } finally {
    await proxy.stop();
  }
});
