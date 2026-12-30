import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block", viewport: { width: 1440, height: 900 } });

test.beforeEach(async ({ page }) => {
  const email = `inbox-${crypto.randomUUID()}@example.com`;
  const password = "Inbox test account password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { email, password, name: "Sam Taylor" },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
});

test("Inbox follows Home by keyboard, hides a zero count and fits a phone", async ({ page, browserName }, info) => {
  const counted = page.waitForResponse("**/api/v1/inbox/count");
  await page.goto("/home");
  expect(await (await counted).json()).toEqual({ count: 0 });
  const start = page.locator('[data-nav-group="start"]');
  await start.getByRole("link", { name: "Home", exact: true }).focus();
  await page.keyboard.press(browserName === "webkit" ? "Alt+Tab" : "Tab");
  const inbox = start.getByRole("link", { name: "Inbox" });
  await expect(inbox).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { name: "Inbox" })).toBeVisible();
  const empty = page.getByText("Nothing is waiting on you.");
  await expect(empty).toBeVisible();
  await expect(start.locator('[data-sidebar="menu-badge"]')).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("inbox-empty.png") });
  await page.setViewportSize({ width: 375, height: 812 });
  await expect(empty).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
});

test("projected questions and failures show evidence and shared actions", async ({ page }, info) => {
  const itemId = crypto.randomUUID();
  await page.route("**/api/v1/inbox/count", route => route.fulfill({ json: { count: 2 } }));
  await page.route("**/api/v1/inbox", route =>
    route.fulfill({
      json: [
        {
          id: "enrichment:" + crypto.randomUUID(),
          source: "enrichment",
          itemId,
          itemName: "Cordless drill",
          statement: "Rename this item?",
          detail: "Cordless drill → Makita 18V cordless drill",
          evidence: [{ label: "name" }, { label: "description" }],
          actions: ["apply", "keep"].map(id => ({
            id,
            kind: "answer",
            label: "inbox.actions." + id,
          })),
        },
        {
          id: "enrichment_failed:" + crypto.randomUUID(),
          source: "enrichment_failed",
          itemId: crypto.randomUUID(),
          itemName: "Workshop radio",
          statement: "Identify: The model could not settle the variant.",
          evidence: [],
          actions: ["rerun", "dismiss"].map(id => ({
            id,
            kind: id,
            label: "inbox.actions." + id,
          })),
        },
      ],
    })
  );
  await page.goto("/inbox");
  await expect(page.locator('[data-nav-group="start"] [data-sidebar="menu-badge"]')).toHaveText("2");
  await expect(page.getByRole("link", { name: "Cordless drill" })).toHaveAttribute("href", "/item/" + itemId);
  await expect(page.getByRole("button", { name: "Keep", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Dismiss", exact: true })).toBeVisible();
  await page.screenshot({ path: info.outputPath("inbox-entries.png") });
  await page.setViewportSize({ width: 375, height: 812 });
  await expect(page.getByRole("button", { name: "Keep", exact: true })).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
});

test("a withheld proposal asks for a note and reloads after a conflict", async ({ page }) => {
  const id = crypto.randomUUID();
  const question = {
    id: "enrichment:" + id,
    source: "enrichment",
    itemId: crypto.randomUUID(),
    itemName: "Drill",
    statement: "Replace the current value with the proposed value?",
    evidence: [],
    requiresNote: true,
    actions: [{ id: "apply", kind: "answer", label: "inbox.actions.apply" }],
  };
  let changed = false;
  let answered = false;
  await page.route("**/api/v1/inbox/count", route => route.fulfill({ json: { count: answered ? 0 : 1 } }));
  await page.route("**/api/v1/inbox", route =>
    route.fulfill({ json: [changed ? { ...question, requiresNote: false, detail: "Old → New" } : question] })
  );
  await page.route(`**/api/v1/enrichment/questions/${id}/answer`, route => {
    if (!changed) {
      expect(route.request().postDataJSON()).toEqual({ choice: "apply", note: "Checked the label" });
      changed = true;
      return route.fulfill({ status: 409, json: { code: "proposal_changed" } });
    }
    answered = true;
    return route.fulfill({ json: {} });
  });
  await page.goto("/inbox");
  await expect(page.getByText("Value withheld")).toBeVisible();
  const apply = page.getByRole("button", { name: "Apply", exact: true });
  await apply.click();
  await expect(apply).toBeDisabled();
  await page.getByRole("textbox", { name: /Explain your choice/ }).fill("Checked the label");
  await apply.click();
  await expect(page.getByText(/The proposal changed/)).toBeVisible();
  await expect(page.getByText("Old → New")).toBeVisible();
  await apply.click();
  await expect(page.getByText("Nothing is waiting on you.")).toBeVisible();
  await expect(page.locator('[data-nav-group="start"] [data-sidebar="menu-badge"]')).toHaveCount(0);
});
