import { randomUUID } from "node:crypto";
import { expect, test, type APIRequestContext } from "../playwright";
import { setSessionCookies } from "./session";

async function account(request: APIRequestContext, tag: string, settings: Record<string, unknown>) {
  const email = `account-${randomUUID()}@example.test`;
  const password = "fixture account password";
  await expect(async () => {
    const registration = await request.post("/api/v1/users/register", {
      data: { name: tag, email, password, token: "" },
    });
    expect(registration.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const session = (await login.json()) as { token: string; attachmentToken: string };
  const headers = { Authorization: session.token };
  const created = await request.post("/api/v1/tags", {
    headers,
    data: { name: tag, description: "", color: "#777777" },
  });
  expect(created.ok()).toBeTruthy();
  const saved = await request.put("/api/v1/users/self/settings", { headers, data: settings });
  expect(saved.ok()).toBeTruthy();
  return { email, password, session };
}

test("switching accounts in the same app resets collection data and incomplete settings", async ({ page, request }) => {
  test.setTimeout(150_000);
  const first = await account(request, "Unique account A tag", { showEmptyItemFields: true });
  const second = await account(request, "Unique account B tag", {});
  await setSessionCookies(page, first.session);
  await page.goto("/tags");
  await expect(page.getByText("Unique account A tag", { exact: true })).toBeVisible();
  await expect
    .poll(() =>
      page.evaluate(() => JSON.parse(localStorage.getItem("homebox/preferences/location") ?? "{}").showEmptyItemFields)
    )
    .toBe(true);
  // Check document identity directly, not WebKit's rounded timeOrigin (which
  // can differ by a fraction of a millisecond within the same document).
  const documentMarker = randomUUID();
  await page.evaluate(marker => {
    document.documentElement.dataset.accountSwitchFixture = marker;
  }, documentMarker);
  await page.getByTestId("logout-button").click();
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", second.email);
  await page.fill("input[type='password']", second.password);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
  await page.getByRole("link", { name: "Tags", exact: true }).click();
  await expect(page.getByText("Unique account B tag", { exact: true })).toBeVisible();
  await expect(page.getByText("Unique account A tag", { exact: true })).toHaveCount(0);
  await expect
    .poll(() =>
      page.evaluate(() => JSON.parse(localStorage.getItem("homebox/preferences/location") ?? "{}").showEmptyItemFields)
    )
    .toBe(false);
  expect(await page.evaluate(() => document.documentElement.dataset.accountSwitchFixture)).toBe(documentMarker);
});

test.describe("authentication flow and settings races", () => {
  test.use({ serviceWorkers: "block" });

  for (const allowLocal of [true, false]) {
    test(`OAuth switch account keeps authentication options (${allowLocal ? "local and passkey" : "OIDC-only"})`, async ({
      page,
      request,
    }) => {
      // Model a browser supporting passkeys without making any credential ceremony.
      await page.addInitScript(() => {
        Object.defineProperty(window, "PublicKeyCredential", {
          configurable: true,
          value: { isConditionalMediationAvailable: async () => false },
        });
      });
      const login = await request.post("/api/v1/users/login", {
        data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
      });
      expect(login.ok()).toBeTruthy();
      await setSessionCookies(page, await login.json());
      await page.route("**/api/v1/status", async route => {
        const response = await route.fetch();
        const status = await response.json();
        await route.fulfill({
          response,
          json: {
            ...status,
            oidc: { enabled: true, initialized: true, autoRedirect: true, allowLocal, buttonText: "Fixture OIDC" },
            passkeys: { enabled: true, initialized: true },
          },
        });
      });
      let signedIn = true;
      let requests = 0;
      await page.route("**/mcp/oauth/request?*", route => {
        requests++;
        return route.fulfill({
          json: {
            clientName: "Switch-account fixture",
            redirectHost: "example.test",
            sessionEmail: signedIn ? "demo@example.com" : undefined,
            consentNonce: signedIn ? "fixture" : undefined,
            expiresAt: "2028-01-01T00:00:00Z",
            scopes: [],
            availableScopes: [],
          },
        });
      });
      await page.route("**/api/v1/users/logout", async route => {
        const response = await route.fetch();
        expect(response.ok()).toBeTruthy();
        signedIn = false;
        await route.fulfill({ response });
      });
      // Do not call any real identity provider if the bug regresses.
      let redirectAttempts = 0;
      await page.route("**/mcp/oauth/oidc?*", route => {
        redirectAttempts++;
        return route.fulfill({ status: 400, body: "Unexpected auto redirect" });
      });
      const statusLoaded = page.waitForResponse(response => response.url().endsWith("/api/v1/status"));
      await page.goto("/?oauth_request=switch-account-fixture");
      await statusLoaded;
      await expect(page.getByTestId("oauth-consent-card")).toBeVisible();
      await page.getByTestId("oauth-switch-account-button").click();
      await expect(page.getByTestId("oauth-login-banner")).toBeVisible();
      await expect(page.getByRole("button", { name: "Fixture OIDC" })).toBeVisible();
      if (allowLocal) {
        await expect(page.locator("#login-username")).toBeVisible();
        await expect(page.getByTestId("passkey-login-button")).toBeVisible();
      } else {
        await expect(page.locator("#login-username")).toBeHidden();
        await expect(page.getByTestId("passkey-login-button")).toBeHidden();
      }
      await page.waitForLoadState("networkidle");
      await expect(page).toHaveURL(/\?oauth_request=switch-account-fixture$/);
      expect(redirectAttempts).toBe(0);
      expect(requests).toBe(2);
    });
  }

  test("a delayed SSO settings response keeps the new account's already validated tenant", async ({
    page,
    request,
  }) => {
    const current = await account(request, "SSO race fixture tag", {});
    const self = await request.get("/api/v1/users/self", { headers: { Authorization: current.session.token } });
    expect(self.ok()).toBeTruthy();
    const user = (await self.json()).item as { id: string; defaultGroupId: string };
    await setSessionCookies(page, current.session);
    await page.addInitScript(
      old => {
        localStorage.setItem("homebox/preferences/owner", old.owner);
        localStorage.setItem(
          "homebox/preferences/location",
          JSON.stringify({ collectionId: old.collectionId, showEmptyItemFields: true })
        );
        sessionStorage.setItem("homebox/active-collection", old.collectionId);
      },
      { owner: randomUUID(), collectionId: randomUUID() }
    );

    const releaseSettings = Promise.withResolvers<void>();
    await page.route("**/api/v1/users/self/settings", async route => {
      if (route.request().method() !== "GET") return route.continue();
      const response = await route.fetch();
      await releaseSettings.promise;
      await route.fulfill({ response });
    });
    try {
      await page.goto("/home");
      await expect
        .poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection")))
        .toBe(user.defaultGroupId);
      // At this point membership loading has won the race; release settings.
      releaseSettings.resolve();
      await expect.poll(() => page.evaluate(() => localStorage.getItem("homebox/preferences/owner"))).toBe(user.id);
      expect(await page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBe(user.defaultGroupId);
      await expect
        .poll(() =>
          page.evaluate(
            () => JSON.parse(localStorage.getItem("homebox/preferences/location") ?? "{}").showEmptyItemFields
          )
        )
        .toBe(false);
      // The new account's collection state is still available in the global create dialog.
      await page.getByRole("button", { name: "Add", exact: true }).first().click();
      await page.getByRole("menuitem", { name: "Item", exact: true }).click();
      await expect(page.getByRole("dialog").getByRole("combobox", { name: "Item type" })).toContainText("Item");
    } finally {
      releaseSettings.resolve();
    }
  });

  for (const used of [false, true]) {
    test(`a setting changed before the account is loaded is ${used ? "dropped in a browser someone else used" : "kept in a new browser"}`, async ({
      page,
      request,
    }) => {
      const current = await account(request, "New browser fixture tag", {
        displayLegacyHeader: false,
        legacyImageFit: false,
        itemsPerTablePage: 48,
      });
      const headers = { Authorization: current.session.token };
      await setSessionCookies(page, current.session);
      if (used) {
        await page.addInitScript(owner => {
          if (localStorage.getItem("homebox/preferences/owner")) return;
          localStorage.setItem("homebox/preferences/owner", owner);
          localStorage.setItem("homebox/preferences/location", JSON.stringify({ legacyImageFit: true }));
          localStorage.setItem("homebox/preferences/unsynced", JSON.stringify({ legacyImageFit: true }));
        }, randomUUID());
      }

      const releaseSettings = Promise.withResolvers<void>();
      await page.route("**/api/v1/users/self/settings", async route => {
        if (route.request().method() !== "GET") return route.continue();
        const response = await route.fetch();
        await releaseSettings.promise;
        await route.fulfill({ response });
      });
      const saved = async () => {
        const { item } = await (await request.get("/api/v1/users/self/settings", { headers })).json();
        return [item.displayLegacyHeader, item.legacyImageFit, item.itemsPerTablePage];
      };
      try {
        await page.goto("/profile?tab=display");
        const header = page.getByRole("switch", { name: "Old header", exact: true });
        const crop = page.getByRole("switch", { name: "Crop photos to fill their frame", exact: true });
        await expect(crop).toBeChecked({ checked: used });
        await header.click();
        await expect(header).toBeChecked();
        releaseSettings.resolve();
        await expect.poll(() => page.evaluate(() => localStorage.getItem("homebox/preferences/unsynced"))).toBeNull();
        await expect(header).toBeChecked({ checked: !used });
        await expect(crop).not.toBeChecked();
        await expect.poll(saved).toEqual([!used, false, 48]);
      } finally {
        releaseSettings.resolve();
      }
    });
  }

  test("a search saved before the account is loaded does not delete the saved ones", async ({ page, request }) => {
    const savedSearches = [{ id: "one", name: "Fixture search", query: "q=one" }];
    const current = await account(request, "Saved search fixture tag", { savedSearches });
    await setSessionCookies(page, current.session);
    const releaseSettings = Promise.withResolvers<void>();
    await page.route("**/api/v1/users/self/settings", async route => {
      if (route.request().method() !== "GET") return route.continue();
      const response = await route.fetch();
      await releaseSettings.promise;
      await route.fulfill({ response });
    });
    const stored = (key: string) =>
      page.evaluate(k => JSON.parse(localStorage.getItem("homebox/preferences/location") ?? "{}")[k], key);
    try {
      await page.goto("/search?q=early");
      await page.locator("#main-content").getByRole("button", { name: "Saved searches" }).click();
      const name = page.getByRole("textbox", { name: "Save search as…" });
      await name.fill("Early search");
      await name.press("Enter");
      await expect.poll(() => stored("savedSearches")).toHaveLength(1);
    } finally {
      releaseSettings.resolve();
    }
    await expect.poll(() => stored("savedSearches")).toEqual(savedSearches);
    const answer = await request.get("/api/v1/users/self/settings", {
      headers: { Authorization: current.session.token },
    });
    expect((await answer.json()).item.savedSearches).toEqual(savedSearches);
  });

  test("what another tab wrote before the account is loaded is not saved to it", async ({ page, request }) => {
    const current = await account(request, "Other tab fixture tag", { legacyImageFit: false });
    await setSessionCookies(page, current.session);
    const releaseSettings = Promise.withResolvers<void>();
    await page.route("**/api/v1/users/self/settings", async route => {
      if (route.request().method() !== "GET") return route.continue();
      const response = await route.fetch();
      await releaseSettings.promise;
      await route.fulfill({ response });
    });
    try {
      await page.goto("/profile?tab=display");
      const crop = page.getByRole("switch", { name: "Crop photos to fill their frame", exact: true });
      await expect(crop).not.toBeChecked();
      // A page without the app, so that only the browser announces the write.
      const other = await page.context().newPage();
      await other.goto("/api/v1/status");
      await other.evaluate(() => {
        const key = "homebox/preferences/location";
        const value = JSON.parse(localStorage.getItem(key) ?? "{}");
        localStorage.setItem(key, JSON.stringify({ ...value, legacyImageFit: true }));
      });
      await expect(crop).toBeChecked();
      releaseSettings.resolve();
      await expect(crop).not.toBeChecked();
    } finally {
      releaseSettings.resolve();
    }
    const answer = await request.get("/api/v1/users/self/settings", {
      headers: { Authorization: current.session.token },
    });
    expect((await answer.json()).item.legacyImageFit).toBe(false);
  });
});
