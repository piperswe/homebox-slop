import { expect, test, type Page, type APIRequestContext } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function spaNavigate(page: Page, path: string) {
  await expect.poll(() => page.locator("#__nuxt").evaluate(root => "__vue_app__" in root)).toBe(true);
  await page.evaluate(async target => {
    const root = document.querySelector("#__nuxt") as Element & {
      __vue_app__: {
        config: {
          globalProperties: {
            $router: { push(path: string): Promise<unknown> };
          };
        };
      };
    };
    await root.__vue_app__.config.globalProperties.$router.push(target);
  }, path);
}

async function signedIn(page: Page, request: APIRequestContext) {
  const login = await request.post("/api/v1/users/login", {
    data: {
      username: "demo@example.com",
      password: process.env.E2E_PASSWORD || "demodemo",
      stayLoggedIn: false,
    },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
}

function meta(name: string, signedIn = true, nonce = "fixture-nonce") {
  return {
    clientName: name,
    redirectHost: "example.test",
    sessionEmail: signedIn ? "demo@example.com" : undefined,
    consentNonce: signedIn ? nonce : undefined,
    scopes: [{ name: "inventory:read", description: "Read inventory" }],
    availableScopes: [{ name: "inventory:read", description: "Read inventory" }],
    expiresAt: "2028-01-01T00:00:00Z",
  };
}

test("signed-in OAuth error remains until explicit dismissal", async ({ page, request }) => {
  await signedIn(page, request);
  await page.goto("/?oauth_error=invalid_request");
  await expect(page.getByRole("heading", { name: "Authorization link invalid" })).toBeVisible();
  await page.waitForLoadState("networkidle");
  await expect(page).toHaveURL(/oauth_error=invalid_request/);
  await page.getByRole("button", { name: "Back to HomeBox" }).click();
  await expect(page).toHaveURL(/\/home$/);
});

test("dismissing an OAuth error retrieves contact information for login", async ({ page }) => {
  let contactCalls = 0;
  await page.route("**/api/v1/public/contact*", route => {
    contactCalls++;
    return route.fulfill({
      json: {
        message: "Fixture contact message",
        details: "Synthetic contact",
      },
    });
  });
  await page.goto("/?oauth_error=invalid_request");
  await expect(page.getByRole("heading", { name: "Authorization link invalid" })).toBeVisible();
  expect(contactCalls).toBe(0);
  await page.getByRole("button", { name: "Back to HomeBox" }).click();
  await expect(page.getByTestId("found-item-card")).toContainText("Fixture contact message");
  expect(contactCalls).toBe(1);
});

test("invite registration has an escape even while status is loading or open registration is disabled", async ({
  page,
}) => {
  const release = Promise.withResolvers<void>();
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    const status = await response.json();
    await release.promise;
    await route.fulfill({
      response,
      json: { ...status, allowRegistration: false },
    });
  });
  try {
    await page.goto("/?token=fixture-invite");
    await expect(page.locator("#register-form")).toBeVisible();
    await expect(page.getByTestId("confirm-register-button")).toBeDisabled();
    await page.getByTestId("register-button").click();
    await expect(page.locator("#login-form")).toBeVisible();
    release.resolve();
    await expect(page.getByTestId("register-button")).toBeVisible();
    await page.getByTestId("register-button").click();
    await expect(page.locator("#register-form")).toBeVisible();
    await page.getByTestId("register-button").click();
    await expect(page.locator("#login-form")).toBeVisible();
  } finally {
    release.resolve();
  }
});

for (const action of ["approve", "deny"] as const) {
  test(`expired ${action} reloads the consent state instead of leaving a dead card`, async ({ page, request }) => {
    await signedIn(page, request);
    let reads = 0;
    await page.route("**/mcp/oauth/request?*", route => {
      reads++;
      return reads === 1
        ? route.fulfill({ json: meta("Expired fixture") })
        : route.fulfill({ status: 400, json: { error: "invalid_request" } });
    });
    await page.route(`**/mcp/oauth/${action === "approve" ? "consent" : "deny"}`, route =>
      route.fulfill({ status: 400, json: { error: "invalid_request" } })
    );
    await page.goto("/?oauth_request=expired-fixture");
    await expect(page.getByTestId("oauth-client-name")).toHaveText("Expired fixture");
    await page.getByTestId(action === "approve" ? "oauth-allow-button" : "oauth-cancel-button").click();
    await expect(page.getByRole("heading", { name: "Authorization link invalid" })).toBeVisible();
    expect(reads).toBe(2);
  });
}

test("signed-in metadata missing a consent nonce cannot offer a dead approval button", async ({ page, request }) => {
  await signedIn(page, request);
  await page.route("**/mcp/oauth/request?*", route => route.fulfill({ json: meta("Missing nonce", true, "") }));
  await page.goto("/?oauth_request=missing-nonce");
  await expect(page.getByRole("heading", { name: "Authorization link invalid" })).toBeVisible();
  await expect(page.getByTestId("oauth-allow-button")).toHaveCount(0);
});

test("retrying a failed grant save keeps the selected consent scopes", async ({ page, request }) => {
  await signedIn(page, request);
  const initial = meta("Consent retry fixture");
  let reads = 0;
  await page.route("**/mcp/oauth/request?*", route => {
    reads++;
    return route.fulfill({
      json: {
        ...initial,
        availableScopes: [...initial.availableScopes, { name: "inventory:write", description: "Write inventory" }],
      },
    });
  });
  const submitted: string[][] = [];
  await page.route("**/mcp/oauth/consent", route => {
    submitted.push(route.request().postDataJSON().scopes);
    return submitted.length === 1
      ? route.fulfill({ status: 500, json: { error: "server_error" } })
      : route.fulfill({ json: { redirectUrl: "http://127.0.0.1:19876/consent-retry" } });
  });
  await page.route("http://127.0.0.1:19876/consent-retry", route => route.fulfill({ body: "Consent saved" }));
  await page.goto("/?oauth_request=retry-fixture");
  await expect.poll(() => page.locator("#__nuxt").evaluate(root => "__vue_app__" in root)).toBe(true);
  const write = page.getByTestId("oauth-scope-checkbox-inventory:write");
  const allow = page.getByTestId("oauth-allow-button");
  await write.click();
  await expect(write).toHaveAttribute("aria-checked", "true");
  await allow.click();
  await expect.poll(() => submitted.length).toBe(1);
  await expect(allow).toBeEnabled();
  await expect(write).toHaveAttribute("aria-checked", "true");
  await allow.click();
  await expect(page.getByText("Consent saved")).toBeVisible();
  expect(reads).toBe(1);
  expect(submitted).toEqual([
    ["inventory:read", "inventory:write"],
    ["inventory:read", "inventory:write"],
  ]);
});

test.describe("with a finger", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  test("a tap at the edge of a scope selects that scope, not the next one", async ({ page, request }) => {
    await signedIn(page, request);
    const initial = meta("Touch fixture");
    const scopes = ["read", "write", "delete"].map(name => ({
      name: `inventory:${name}`,
      description: `Allows ${name}`,
    }));
    await page.route("**/mcp/oauth/request?*", route =>
      route.fulfill({ json: { ...initial, scopes: [], availableScopes: scopes } })
    );
    await page.goto("/?oauth_request=touch-fixture");
    const boxes = scopes.map(scope => page.getByTestId(`oauth-scope-checkbox-${scope.name}`));
    const first = page.locator("label").filter({ has: boxes[0]! });
    const second = page.locator("label").filter({ has: boxes[1]! });
    await first.scrollIntoViewIfNeeded();
    const above = (await first.boundingBox())!;
    await page.touchscreen.tap(above.x + 6, above.y + above.height - 2);
    await expect(boxes[0]!).toBeChecked();
    await expect(boxes[1]!).not.toBeChecked();
    const below = (await second.boundingBox())!;
    await page.touchscreen.tap(below.x + 6, below.y + below.height - 2);
    await expect(boxes[1]!).toBeChecked();
    await expect(boxes[2]!).not.toBeChecked();
  });
});

test("a stale approval redirect cannot navigate away from a newer request", async ({ page, request }) => {
  await signedIn(page, request);
  await page.route("**/mcp/oauth/request?*", route =>
    route.fulfill({
      json: meta(new URL(route.request().url()).searchParams.get("request") || ""),
    })
  );
  const received = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route("**/mcp/oauth/consent", async route => {
    received.resolve();
    await release.promise;
    await route.fulfill({
      json: { redirectUrl: "http://127.0.0.1:19876/stale-callback" },
    });
  });
  let redirects = 0;
  await page.route("http://127.0.0.1:19876/**", route => {
    redirects++;
    return route.fulfill({ body: "Unexpected stale redirect" });
  });
  try {
    await page.goto("/?oauth_request=first-fixture");
    await page.getByTestId("oauth-allow-button").click();
    await received.promise;
    await spaNavigate(page, "/?oauth_request=second-fixture");
    await expect(page.getByTestId("oauth-client-name")).toHaveText("second-fixture");
    const response = page.waitForResponse(r => r.url().endsWith("/mcp/oauth/consent"));
    release.resolve();
    await response;
    await page.waitForLoadState("networkidle");
    await expect(page).toHaveURL(/oauth_request=second-fixture/);
    expect(redirects).toBe(0);
  } finally {
    release.resolve();
  }
});

test("switch-account logout clears prior diagnostics and persists OIDC suppression only for that request", async ({
  page,
  request,
}) => {
  await signedIn(page, request);
  await page.addInitScript(() => localStorage.setItem("homebox/diagnostics/api-log-enabled", "true"));
  let loggedIn = true;
  let redirects = 0;
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    const status = await response.json();
    await route.fulfill({
      response,
      json: {
        ...status,
        oidc: {
          enabled: true,
          initialized: true,
          autoRedirect: true,
          allowLocal: true,
          buttonText: "Fixture OIDC",
        },
      },
    });
  });
  await page.route("**/mcp/oauth/request?*", route => route.fulfill({ json: meta("Switch fixture", loggedIn) }));
  await page.route("**/api/v1/users/logout", async route => {
    const response = await route.fetch();
    expect(response.ok()).toBeTruthy();
    loggedIn = false;
    await route.fulfill({ response });
  });
  await page.route("**/mcp/oauth/oidc?*", route => {
    redirects++;
    return route.fulfill({ status: 400, body: "Fixture OIDC redirect" });
  });
  await page.goto("/tags");
  await expect(page.getByRole("heading", { name: "Tags" })).toBeVisible();
  await spaNavigate(page, "/diagnostics");
  await expect(page.getByText(/GET \/api\/v1\/tags/).first()).toBeVisible();
  await spaNavigate(page, "/?oauth_request=switch-fixture");
  await page.getByTestId("oauth-switch-account-button").click();
  await expect(page.getByRole("button", { name: "Fixture OIDC" })).toBeVisible();
  await spaNavigate(page, "/diagnostics");
  await expect(page.getByText(/GET \/api\/v1\/tags/)).toHaveCount(0);
  await spaNavigate(page, "/?oauth_request=switch-fixture");
  await expect(page.getByRole("button", { name: "Fixture OIDC" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("button", { name: "Fixture OIDC" })).toBeVisible();
  await page.waitForLoadState("networkidle");
  expect(redirects).toBe(0);
  await page.goto("/?oauth_request=another-fixture");
  await expect.poll(() => redirects).toBe(1);
});

test("conditional passkey begin retries transient failures, but only within a bounded budget", async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(window, "PublicKeyCredential", {
      configurable: true,
      value: { isConditionalMediationAvailable: async () => true },
    });
  });
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({
      response,
      json: {
        ...(await response.json()),
        passkeys: { enabled: true, initialized: true },
      },
    });
  });
  let begins = 0;
  await page.route("**/api/v1/users/login/passkey/begin", route => {
    begins++;
    return route.fulfill({
      status: 500,
      json: { error: "Synthetic transient failure" },
    });
  });
  await page.goto("/");
  await expect(page.getByTestId("passkey-login-button")).toBeVisible();
  await expect.poll(() => begins, { timeout: 7_000 }).toBe(3);
  // The next retry would be scheduled within two seconds if the budget reset.
  await page.waitForTimeout(2_200);
  expect(begins).toBe(3);
});

async function mockConditionalCeremony(page: Page) {
  await page.addInitScript(() => {
    class FixtureCredential {
      static async isConditionalMediationAvailable() {
        return true;
      }
      id = "synthetic-credential";
      rawId = new Uint8Array([1]).buffer;
      type = "public-key";
      response = {
        clientDataJSON: this.rawId,
        authenticatorData: this.rawId,
        signature: this.rawId,
        userHandle: null,
      };
      getClientExtensionResults() {
        return {};
      }
    }
    Object.defineProperty(window, "PublicKeyCredential", {
      configurable: true,
      value: FixtureCredential,
    });
    // WebKit can omit navigator.credentials in a headless environment.
    // Install the fixture interface itself, rather than modifying a native
    // object that may not exist or may return a fresh wrapper.
    Object.defineProperty(navigator, "credentials", {
      configurable: true,
      value: { get: async () => new FixtureCredential() },
    });
  });
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({
      response,
      json: {
        ...(await response.json()),
        passkeys: { enabled: true, initialized: true },
      },
    });
  });
  await page.route("**/api/v1/users/login/passkey/begin", route =>
    route.fulfill({
      json: { challengeId: "fixture-challenge", options: { challenge: "YQ" } },
    })
  );
}

test("conditional passkey finish failures share the same bounded retry budget", async ({ page }) => {
  await mockConditionalCeremony(page);
  let finishes = 0;
  await page.route("**/api/v1/users/login/passkey/finish", route => {
    finishes++;
    return route.fulfill({
      status: 400,
      json: { error: "Synthetic assertion failure" },
    });
  });
  await page.goto("/");
  await expect.poll(() => finishes, { timeout: 7_000 }).toBe(3);
  await page.waitForTimeout(2_200);
  expect(finishes).toBe(3);
});

test("a conditional finish stopped by navigation cannot apply stale login state", async ({ page }) => {
  await mockConditionalCeremony(page);
  const received = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  let finishes = 0;
  await page.route("**/api/v1/users/login/passkey/finish", async route => {
    finishes++;
    received.resolve();
    await release.promise;
    // Navigation aborts the pending synthetic fetch. A browser may reject the
    // delayed fulfillment, which is fine; there must be no stale UI completion.
    await route.fulfill({ json: { token: "synthetic-not-a-real-token" } }).catch(() => {});
  });
  try {
    await page.goto("/");
    await expect.poll(() => finishes).toBe(1);
    await received.promise;
    await spaNavigate(page, "/diagnostics");
    await expect(page.getByRole("heading", { name: "Connection diagnostics" })).toBeVisible();
    release.resolve();
    await page.waitForLoadState("networkidle");
    await expect(page).toHaveURL(/\/diagnostics$/);
    await expect(page.getByText("Login successful")).toHaveCount(0);
    expect(finishes).toBe(1);
  } finally {
    release.resolve();
  }
});

test("failed logout keeps consent and remembers switch-account intent across reload", async ({ page, request }) => {
  await signedIn(page, request);
  let signedInMeta = true;
  let redirects = 0;
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({
      response,
      json: {
        ...(await response.json()),
        oidc: { enabled: true, initialized: true, autoRedirect: true, allowLocal: false, buttonText: "Fixture OIDC" },
      },
    });
  });
  await page.route("**/mcp/oauth/request?*", route => route.fulfill({ json: meta("Retry logout", signedInMeta) }));
  await page.route("**/api/v1/users/logout", route =>
    route.fulfill({ status: 500, json: { error: "Synthetic logout failure" } })
  );
  await page.route("**/mcp/oauth/oidc?*", route => {
    redirects++;
    return route.fulfill({ status: 400, body: "Unexpected redirect" });
  });
  await page.goto("/?oauth_request=failed-logout-fixture");
  await page.getByTestId("oauth-switch-account-button").click();
  await expect(page.getByText("Could not sign out. Please try again.")).toBeVisible();
  await expect(page.getByTestId("oauth-client-name")).toHaveText("Retry logout");
  // The browser may learn the prior session expired on the next request.
  // It still must not automatically return to the IdP after deliberate switching.
  signedInMeta = false;
  await page.reload();
  await expect(page.getByRole("button", { name: "Fixture OIDC" })).toBeVisible();
  await page.waitForLoadState("networkidle");
  expect(redirects).toBe(0);
});

for (const failure of [400, 403, 500, "network"] as const) {
  test(`password reset reports ${failure} once and stays on the reset page`, async ({ page }) => {
    let calls = 0;
    await page.route("**/api/v1/users/reset-password", route => {
      calls++;
      return failure === "network"
        ? route.abort("failed")
        : route.fulfill({ status: failure, json: { error: "fixture" } });
    });
    await page.goto("/reset-password?token=synthetic-reset-token");
    await page.locator("#reset-password-new").fill("Rose-Mirror_7!Sparrow");
    const submit = page.getByRole("button", { name: "Set new password" });
    await submit.click();
    const expected =
      failure === 400
        ? "This reset link is invalid or has expired. Request a new one."
        : failure === 403
          ? "Password reset is unavailable on this server."
          : "Could not reset your password. Try again.";
    await expect(page.getByText(expected, { exact: true })).toHaveCount(1);
    await expect(page).toHaveURL(/\/reset-password\?token=synthetic-reset-token$/);
    await expect(submit).toBeEnabled();
    expect(calls).toBe(1);
  });
}

test("successful password reset is single-flight and navigates to sign-in with the old session cleared", async ({
  page,
  request,
}) => {
  await signedIn(page, request);
  const hold = Promise.withResolvers<void>();
  const started = Promise.withResolvers<void>();
  let calls = 0;
  await page.route("**/api/v1/users/reset-password", async route => {
    calls++;
    started.resolve();
    await hold.promise;
    await route.fulfill({ status: 204 });
  });
  try {
    await page.goto("/reset-password?token=synthetic-reset-token");
    await page.locator("#reset-password-new").fill("Rose-Mirror_7!Sparrow");
    const submit = page.getByRole("button", { name: "Set new password" });
    await submit.click();
    await started.promise;
    await expect(submit).toBeDisabled();
    await page
      .locator("#reset-password-form")
      .evaluate(form => form.dispatchEvent(new SubmitEvent("submit", { bubbles: true, cancelable: true })));
    expect(calls).toBe(1);
    hold.resolve();
    await expect(page.locator("#login-form")).toBeVisible();
    await expect(page).toHaveURL(/\/$/);
    expect(calls).toBe(1);
  } finally {
    hold.resolve();
  }
});

test("ordinary OIDC restores the protected link once after a full-page return", async ({ page, request }) => {
  const target = "/locations?fixture=oidc-deep-link#return-here";
  const statusResponse = await request.get("/api/v1/status");
  expect(statusResponse.ok()).toBeTruthy();
  const status = await statusResponse.json();
  await page.route("**/api/v1/status", route =>
    route.fulfill({
      json: {
        ...status,
        oidc: { enabled: true, initialized: true, autoRedirect: false, allowLocal: true, buttonText: "Fixture OIDC" },
      },
    })
  );
  let attempts = 0;
  await page.route("**/api/v1/users/login/oidc", async route => {
    attempts++;
    await signedIn(page, request);
    await route.fulfill({
      contentType: "text/html",
      body: '<!doctype html><meta http-equiv="refresh" content="0;url=/home?oidc_return=1">',
    });
  });
  await page.goto(target);
  await expect(page).toHaveURL(/\/$/);
  await page.getByRole("button", { name: "Fixture OIDC", exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname + url.search + url.hash === target);
  await page.reload();
  await expect(page).toHaveURL(url => url.pathname + url.search + url.hash === target);
  await spaNavigate(page, "/home?oidc_return=1");
  await expect(page).toHaveURL(/\/home$/);
  expect(attempts).toBe(1);
});

test("an expired OIDC return is ignored and an OIDC error clears the pending target", async ({ page, request }) => {
  await signedIn(page, request);
  await page.goto("/home");
  const pending = "homebox/oidc-return:/";
  const store = (expires: number) =>
    page.evaluate(
      ([key, deadline]) => sessionStorage.setItem(key, JSON.stringify({ path: "/locations", expires: deadline })),
      [pending, expires] as const
    );
  await expect(page).toHaveURL(/\/home$/);
  await store(Date.now() - 1);
  await spaNavigate(page, "/home?oidc_return=1");
  await expect(page).toHaveURL(/\/home$/);
  await store(Date.now() + 60_000);
  await spaNavigate(page, "/?oidc_error=oidc_auth_failed");
  await expect(page).toHaveURL(/\/home$/);
  await expect.poll(() => page.evaluate(key => sessionStorage.getItem(key), pending)).toBeNull();
});
