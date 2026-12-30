import type { Page, WebSocketRoute } from "@playwright/test";
import { expect, test } from "../playwright";
import type { ValueItem, ValueReport } from "../../lib/api/types/data-contracts";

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

const valued = (name: string, value: number, more: Partial<ValueItem> = {}): ValueItem => ({
  id: name,
  name,
  value,
  valueSource: "estimate",
  isVehicle: false,
  asOf: "",
  tagIds: [],
  quantity: 1,
  ...more,
});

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
  await expect(page.getByText("No items have a market value estimate or a purchase price yet.")).toBeVisible();

  const tag = await page.request.post("/api/v1/tags", {
    data: { name: "Runabouts", description: "", color: "", icon: "" },
  });
  expect(tag.ok()).toBeTruthy();
  const tagId: string = (await tag.json()).id;
  const dinghy = await createValuedItem(page, "Old Dinghy", 4321, [tagId]);
  const motor = await createValuedItem(page, "Outboard motor", 200, [], dinghy);
  await createValuedItem(page, "Propeller", 30, [], motor);
  await createValuedItem(page, "Sailboat", 4400, []);
  await page.reload();
  const itemOnly = page.getByRole("row", { name: /Old Dinghy.*Item only/ });
  const includingSubItems = page.getByRole("row", { name: /Old Dinghy.*Including sub-items/ });
  await expect(itemOnly).toContainText("4,321");
  await expect(includingSubItems).toContainText("4,551");
  const ranked = page
    .getByRole("table")
    .filter({ has: itemOnly })
    .locator("tbody tr")
    .filter({ hasText: /Old Dinghy|Sailboat/ });
  await expect(ranked).toHaveText([/Old Dinghy.*Including sub-items/, /Sailboat/, /Old Dinghy.*Item only/]);
  await expect(page.getByRole("row", { name: /Outboard motor.*Including sub-items/ })).toContainText("230");
  await expect(page.getByRole("row", { name: /Propeller/ })).toHaveCount(1);
  await expect(card(page, "total")).toContainText("8,951");
  await expect(card(page, "household")).toContainText("8,951");
  await expect(card(page, "vehicles")).not.toContainText("8,951");

  await page.getByRole("combobox", { name: "Sort" }).click();
  await page.getByRole("option", { name: "Value: low to high" }).click();
  await expect(ranked).toHaveText([/Old Dinghy.*Item only/, /Sailboat/, /Old Dinghy.*Including sub-items/]);

  await page.getByPlaceholder("Search items").fill("Old Dinghy");
  await expect(page.getByRole("row", { name: /Outboard motor|Propeller/ })).toHaveCount(0);
  await expect(includingSubItems).toContainText("4,551");
  await expect(page.getByText(/Filtered value:.*4,321.*1 item/)).toBeVisible();

  await page.goto(`/tag/${tagId}`);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("checkbox", { name: "Counts as a vehicle" }).click();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeHidden();

  await page.goto("/value");
  await expect(card(page, "vehicles")).toContainText("4,321");
  await expect(card(page, "household")).toContainText("4,630");
});

test("inventory rows are ranked before pagination", async ({ page }) => {
  await login(page, "demo@example.com", process.env.E2E_PASSWORD || "demodemo");
  const socket = Promise.withResolvers<WebSocketRoute>();
  await page.routeWebSocket(
    url => url.pathname === "/api/v1/ws/events",
    connection => {
      connection.connectToServer();
      socket.resolve(connection);
    }
  );
  const report: ValueReport = {
    history: [],
    locations: [],
    tags: [],
    items: [
      valued("Carry case", 50, { withSubItems: { value: 75, includesPurchasePrices: false } }),
      valued("Toolbox", 60, {
        withSubItems: { value: 60, includesPurchasePrices: false },
        asOf: "2026-01-15",
        quantity: 3,
      }),
      ...Array.from({ length: 23 }, (_, i) => valued(`Item ${i}`, 60)),
    ],
  };
  let items = report.items;
  await page.route("**/api/v1/value", route => route.fulfill({ json: { ...report, items } }));
  await page.goto("/value");

  const own = page.getByRole("row", { name: /Carry case.*Item only/ });
  const inclusive = page.getByRole("row", { name: /Carry case.*Including sub-items/ });
  const toolbox = page.getByRole("row", { name: /Toolbox/ });
  const hint = page.getByText(/Including sub-items adds the values/);
  const current = page.locator("[aria-current=page]").filter({ hasText: /^\d+$/ });
  await expect(current).toHaveText("1");
  await expect(inclusive).toBeVisible();
  await expect(own).toHaveCount(0);
  await expect(toolbox).toHaveCount(1);
  await expect(toolbox.getByRole("cell").nth(3)).toHaveText("3");
  await expect(toolbox).toContainText("Jan 15, 2026");
  await expect(toolbox).not.toContainText(/Item only|Including sub-items/);
  await expect(page.getByText(/Filtered value:.*1,490.*25 items/)).toBeVisible();

  await page.getByRole("button", { name: "Page 2", exact: true }).click();
  await expect(current).toHaveText("2");
  await expect(own).toBeVisible();
  await expect(inclusive).toHaveCount(0);
  await expect(own.locator("..").getByRole("row")).toHaveCount(1);
  await expect(hint).toBeVisible();

  const events = await socket.promise;
  items = report.items.slice(1, 2);
  events.send(JSON.stringify({ event: "entity.mutation" }));
  await expect(inclusive).toHaveCount(0);
  await expect(own).toHaveCount(0, { timeout: 10_000 });
  await expect(toolbox).toBeVisible();
  items = report.items;
  events.send(JSON.stringify({ event: "entity.mutation" }));
  // A reload of the data does not turn the page that the address names.
  await expect(current).toHaveText("2", { timeout: 10_000 });
  await expect(own).toBeVisible();

  await page.getByPlaceholder("Search items").fill("Toolbox");
  await expect(toolbox).toBeVisible();
  await expect(hint).toBeHidden();

  const started = page.waitForRequest(request => new URL(request.url()).pathname === "/api/v1/value");
  let aborted = false;
  page.on("requestfailed", request => {
    if (new URL(request.url()).pathname === "/api/v1/value") aborted = true;
  });
  await page.route("**/api/v1/value", () => {
    // Keep the live reload pending until navigation cancels it.
  });
  events.send(JSON.stringify({ event: "entity.mutation" }));
  await started;
  const received = page.waitForEvent("console", {
    predicate: async message => {
      const [label, payload] = message.args();
      return (
        !!payload &&
        (await label?.jsonValue()) === "received event" &&
        (await payload.jsonValue())?.event === "tag.mutation"
      );
    },
  });
  events.send(JSON.stringify({ event: "tag.mutation" }));
  await received;
  await page.getByRole("link", { name: "Search", exact: true }).click();
  await expect(page).toHaveURL("/search");
  await expect.poll(() => aborted).toBe(true);
});

test("inventory tag chips stay compact and filter from the keyboard", async ({ page }) => {
  await login(page, "demo@example.com", process.env.E2E_PASSWORD || "demodemo");
  const names = ["Gaming", "Computing and Peripherals with a deliberately very long tag name"];
  const report: ValueReport = {
    history: [],
    locations: [],
    tags: names.map((name, i) => ({ id: String(i), name, icon: "mdi-camera", color: "#23395b", isVehicle: false })),
    items: [valued("Tagged item", 60, { tagIds: ["0", "1"] }), valued("Other item", 50)],
  };
  await page.route("**/api/v1/value", route => route.fulfill({ json: report }));
  await page.goto("/value");
  const short = page.getByRole("button", { name: names[0], exact: true });
  const long = page.getByRole("button", { name: names[1], exact: true });
  for (const [width, colorScheme] of [
    [1200, "light"],
    [390, "dark"],
  ] as const) {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme });
    await expect(long).toBeVisible();
    await expect(long).toHaveCSS("white-space", "nowrap");
    await expect(long.locator("span.truncate")).toHaveCSS("text-overflow", "ellipsis");
    expect((await long.boundingBox())?.height).toBe((await short.boundingBox())?.height);
  }
  await long.focus();
  await long.press("Enter");
  await expect(page.getByRole("row", { name: /Other item/ })).toHaveCount(0);
  await expect(page.getByRole("row", { name: /Tagged item/ })).toHaveCount(1);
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
