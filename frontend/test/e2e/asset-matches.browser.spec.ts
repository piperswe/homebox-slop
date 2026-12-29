import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

const left = "900-101";
const right = "900-102";
const itemName = "Multiple inventory matches";
const multiple = "This Asset Id is associated with multiple items";

async function login(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo" },
  });
  expect(response.ok()).toBeTruthy();
  await setSessionCookies(page, await response.json());
}

async function navigate(page: Page, path: string) {
  await page.waitForFunction(() =>
    Boolean((document.getElementById("__nuxt") as HTMLElement & { __vue_app__?: unknown })?.__vue_app__)
  );
  await page.evaluate(async target => {
    const root = document.getElementById("__nuxt") as HTMLElement & {
      __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<unknown> } } } };
    };
    await root.__vue_app__.config.globalProperties.$router.push(target);
  }, path);
}

function matches(amount: number, name = itemName) {
  return {
    total: amount,
    items: Array.from({ length: amount }, (_, i) => ({
      id: `a0000000-0000-0000-0000-${String(i + 1).padStart(12, "0")}`,
      name: `${name} ${i + 1}`,
      quantity: 1,
      assetId: left,
      entityType: { isLocation: false },
    })),
  };
}

test("assets opens a single location or item and lists every duplicate on reused routes", async ({ page }) => {
  await login(page);
  await page.route(`**/api/v1/assets/${left}?*`, route => {
    const search = new URL(route.request().url()).searchParams;
    expect(search.get("page")).toBe("-1");
    expect(search.get("pageSize")).toBe("-1");
    return route.fulfill({ json: matches(60) });
  });
  const types = (await (await page.request.get("/api/v1/entity-types")).json()) as {
    id: string;
    isLocation: boolean;
  }[];
  async function createLocationOrItem(isLocation: boolean) {
    const created = await page.request.post("/api/v1/entities", {
      data: {
        name: isLocation ? "Asset route location" : "Asset route item",
        quantity: 1,
        entityTypeId: types.find(type => type.isLocation === isLocation)!.id,
      },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    return { ...(await created.json()), entityType: { isLocation } };
  }
  const location = await createLocationOrItem(true);
  const item = await createLocationOrItem(false);
  let single = location;
  await page.route(`**/api/v1/assets/${right}?*`, route => route.fulfill({ json: { total: 1, items: [single] } }));
  await page.goto(`/assets/${left}`);
  await expect(page.getByText(multiple)).toBeVisible();
  await expect(page.getByRole("link", { name: new RegExp(itemName) })).toHaveCount(60);

  await navigate(page, `/assets/${right}`);
  await expect(page).toHaveURL(`/location/${location.id}`);
  single = item;
  await page.goto(`/assets/${right}`);
  await expect(page).toHaveURL(`/item/${item.id}`);
});

test("assets aborts pending fetches on same-page id changes and when leaving", async ({ page }) => {
  await page.addInitScript(() => {
    const fetchNative = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      try {
        return await fetchNative(input, init);
      } catch (error) {
        const asset = String(input).match(/\/api\/v1\/assets\/([^?]+)/)?.[1];
        if (asset && (error as Error).name === "AbortError" && init?.signal?.aborted) {
          const root = document.documentElement;
          root.dataset.nativeAbortedAssets = `${root.dataset.nativeAbortedAssets ?? ""} ${asset}`;
        }
        throw error;
      }
    };
  });
  await login(page);
  await page.goto("/home");
  await page.waitForFunction(() => !!sessionStorage.getItem("homebox/active-collection"));
  const release = Promise.withResolvers<void>();
  await page.route("**/api/v1/assets/*?*", async route => {
    await release.promise;
    await route.fulfill({ json: matches(0) }).catch(() => {});
  });
  const requestOf = (id: string) =>
    page.waitForRequest(request => new URL(request.url()).pathname.endsWith(`/assets/${id}`));
  try {
    const firstRequest = requestOf(left);
    await navigate(page, `/assets/${left}`);
    await firstRequest;
    const secondRequest = requestOf(right);
    await navigate(page, `/assets/${right}`);
    await secondRequest;
    const root = page.locator("html");
    await expect(root).toHaveAttribute("data-native-aborted-assets", /900-101/);
    await navigate(page, "/home");
    await expect(root).toHaveAttribute("data-native-aborted-assets", /900-101 900-102/);
    await expect(page).toHaveURL("/home");
    await expect(page.getByText("Asset not found", { exact: true })).toHaveCount(0);
  } finally {
    release.resolve();
  }
});

test("an obsolete asset response cannot replace current cards even when transport ignores the abort", async ({
  page,
}) => {
  await page.addInitScript(() => {
    const fetchNative = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      if (String(input).includes("/api/v1/assets/900-101?")) {
        const response = await fetchNative(input, { ...init, signal: undefined });
        document.documentElement.dataset.staleAssetResponse = "arrived";
        return response;
      }
      return fetchNative(input, init);
    };
  });
  await login(page);
  const release = Promise.withResolvers<void>();
  const started = Promise.withResolvers<void>();
  await page.route(`**/api/v1/assets/${left}?*`, async route => {
    started.resolve();
    await release.promise;
    await route.fulfill({ json: matches(0) });
  });
  await page.route(`**/api/v1/assets/${right}?*`, route => route.fulfill({ json: matches(2) }));
  try {
    await page.goto(`/assets/${left}`);
    await started.promise;
    await navigate(page, `/assets/${right}`);
    await expect(page.getByRole("link", { name: `${itemName} 2` })).toBeVisible();
    release.resolve();
    await expect(page.locator("html")).toHaveAttribute("data-stale-asset-response", "arrived");
    await expect(page).toHaveURL(`/assets/${right}`);
    await expect(page.getByText("Asset not found", { exact: true })).toHaveCount(0);
    await expect(page.getByRole("link", { name: `${itemName} 2` })).toBeVisible();
  } finally {
    release.resolve();
  }
});

test("only the current offline lookup retries when reachability is verified", async ({ page }) => {
  await login(page);
  let reachable = false;
  let retiredRequests = 0;
  const retired = Promise.withResolvers<void>();
  await page.route(`**/api/v1/assets/${left}?*`, async route => {
    retiredRequests++;
    await route.abort("failed");
    retired.resolve();
  });
  let failures = 0;
  page.on("requestfailed", request => {
    if (new URL(request.url()).pathname.endsWith(`/assets/${right}`)) failures++;
  });
  await page.route(`**/api/v1/assets/${right}?*`, route =>
    reachable ? route.fulfill({ json: matches(2) }) : route.abort("failed")
  );
  await page.goto(`/assets/${left}`);
  await retired.promise;
  await expect(page.getByText("This page isn't available offline.")).toBeVisible();
  await expect(page.getByRole("alert")).toContainText("Failed to load asset");
  await navigate(page, `/assets/${right}`);
  await expect(page.getByRole("alert")).toContainText("Failed to load asset");
  await expect(page.getByText(multiple)).toHaveCount(0);
  const before = retiredRequests;
  // The page tries again by itself as soon as the server answers a check. Coming back
  // online has to count after that, too.
  await expect.poll(() => failures).toBeGreaterThan(1);
  reachable = true;
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await expect(page.getByRole("link", { name: `${itemName} 2` })).toBeVisible();
  expect(retiredRequests).toBe(before);
});
