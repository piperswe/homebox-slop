import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

// Playwright cannot intercept a request a service worker makes, and the outage
// test has to.
test.use({ serviceWorkers: "block" });

// Signs in through the API and writes the session into the cookie jar. The login
// form's cookies carry Domain=localhost, which WebKit on Linux rejects
// (https://bugs.webkit.org/show_bug.cgi?id=160368), so the next full page load
// would land on the login screen. The form itself is covered by
// login.browser.spec.ts.
async function login(page: Page, email: string, password: string) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(response.ok()).toBeTruthy();
  const { token, attachmentToken } = await response.json();
  const origin = new URL(test.info().project.use.baseURL ?? "http://localhost:3000").origin;
  const cookie = (name: string, value: string, httpOnly: boolean) => ({
    name,
    value,
    url: origin,
    httpOnly,
    sameSite: "Lax" as const,
  });
  await page
    .context()
    .addCookies([
      cookie("hb.auth.token", String(token).replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true", false),
      cookie("hb.auth.attachment_token", attachmentToken, false),
    ]);
  await page.goto("/home");
  await expect(page).toHaveURL("/home");
  // WebKit re-renders the layout while the home page loads, which detaches the
  // sidebar links.
  await page.waitForLoadState("networkidle");
}

// A new user has a collection of its own, so parallel browser runs do not add to
// each other's totals. Sign-up is rate limited per address, so only the one test
// that writes registers, and it waits its turn.
async function registerAndLogin(page: Page) {
  const email = `value-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";

  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Value Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  await login(page, email, password);
}

async function createValuedItem(page: Page, name: string, value: number, tagIds: string[], parentId?: string) {
  const data = { name, description: "", quantity: 1, parentId, tagIds };
  const created = await page.request.post("/api/v1/entities", {
    data,
  });
  expect(created.ok()).toBeTruthy();
  const item = await created.json();

  const updated = await page.request.put(`/api/v1/entities/${item.id}`, {
    data: {
      id: item.id,
      ...data,
      entityTypeId: item.entityType.id,
      estimatedMarketValue: value,
      estimatedMarketValueDate: "2026-01-15",
    },
  });
  expect(updated.ok()).toBeTruthy();
  return item.id as string;
}

const card = (page: Page, title: string) => page.getByTestId(`value-card-${title}`);

test("the Value page shows sub-item totals and follows the vehicle checkbox", async ({ page }) => {
  test.slow();
  await registerAndLogin(page);

  await page.getByRole("link", { name: "Value", exact: true }).click();
  await expect(page).toHaveURL("/value");
  await expect(page.getByText("No items yet.")).toBeVisible();
  await expect(page.getByText("No matching items.")).toBeHidden();

  const unpriced = await page.request.post("/api/v1/entities", {
    data: { name: "Unpriced", description: "", quantity: 1 },
  });
  expect(unpriced.ok()).toBeTruthy();
  await page.reload();
  await expect(page.getByText("No market value estimates yet.")).toBeVisible();

  const tag = await page.request.post("/api/v1/tags", {
    data: { name: "Runabouts", description: "", color: "", icon: "" },
  });
  expect(tag.ok()).toBeTruthy();
  const tagId: string = (await tag.json()).id;
  const dinghy = await createValuedItem(page, "Old Dinghy", 4321, [tagId]);
  const motor = await createValuedItem(page, "Outboard motor", 200, [], dinghy);
  await createValuedItem(page, "Propeller", 30, [], motor);
  await page.reload();
  const itemOnly = page.getByRole("row", { name: /Old Dinghy.*Item only/ });
  const includingSubItems = page.getByRole("row", { name: /Old Dinghy.*Including sub-items/ });
  await expect(itemOnly).toContainText("4,321");
  await expect(includingSubItems).toContainText("4,551");
  await expect(itemOnly.locator("xpath=following-sibling::tr[1]")).toContainText("Including sub-items");
  await expect(page.getByRole("row", { name: /Outboard motor.*Including sub-items/ })).toContainText("230");
  await expect(page.getByRole("row", { name: /Propeller/ })).toHaveCount(1);
  await expect(card(page, "total")).toContainText("4,551");
  await expect(card(page, "household")).toContainText("4,551");
  await expect(card(page, "vehicles")).not.toContainText("4,551");

  await page.getByPlaceholder("Search items").fill("Old Dinghy");
  await expect(page.getByRole("row", { name: /Outboard motor|Propeller/ })).toHaveCount(0);
  await expect(includingSubItems).toContainText("4,551");
  await expect(page.getByText(/Filtered value:.*4,321.*1 record/)).toBeVisible();

  await page.goto(`/tag/${tagId}`);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("checkbox", { name: "Counts as a vehicle" }).click();
  await page.getByRole("button", { name: "Update", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeHidden();

  await page.goto("/value");
  await expect(card(page, "vehicles")).toContainText("4,321");
  await expect(card(page, "household")).toContainText("230");
});

// Read-only, so it shares the demo account.
test("the Value page recovers from an outage with a retry", async ({ page }) => {
  await login(page, "demo@example.com", process.env.E2E_PASSWORD || "demodemo");

  // A cold load with the server down: neither the report nor the currency arrives.
  await page.route("**/api/v1/{value,groups,groups/**,currency,currencies}", route => route.abort());
  await page.goto("/value");
  await expect(page.getByRole("alert")).toContainText("Could not load the value report.");

  await page.unrouteAll();
  await page.getByRole("button", { name: "Retry" }).click();
  await expect(card(page, "total")).toContainText("$");
});
