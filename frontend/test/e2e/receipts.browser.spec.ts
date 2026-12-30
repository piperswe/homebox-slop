import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { choose } from "./form-controls";
import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block", viewport: { width: 1440, height: 900 } });

test.beforeEach(async ({ page }) => {
  const email = `receipts-${crypto.randomUUID()}@example.com`;
  const password = "Receipt test account password";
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

test("upload, check originals, download, search and delete", async ({ page }, info) => {
  await page.goto("/home");
  await page.getByRole("link", { name: "Receipts", exact: true }).click();
  await expect(page.getByText("No model is assigned to read receipts.")).toBeVisible();
  await expect(page.getByRole("link", { name: "AI settings" })).toBeVisible();
  const file = page.locator('input[type="file"][accept*=".eml"]');
  const buffer = await readFile("test/fixtures/attachment-previews/document.pdf");
  const pdf = { name: "Meadow supply.pdf", mimeType: "application/pdf", buffer };
  const check = page.waitForRequest("**/receipts/contains?*");
  await file.setInputFiles(pdf);
  expect(new URL((await check).url()).searchParams.get("sha256")).toBe(
    createHash("sha256").update(buffer).digest("hex")
  );
  const entry = page.getByRole("link", { name: /Meadow supply/ });
  await expect(entry).toContainText("Waiting to be read");
  await file.setInputFiles(pdf);
  await expect(page.getByText("Already in the directory")).toBeVisible();
  await file.setInputFiles({
    name: "Orchard tools.eml",
    mimeType: "message/rfc822",
    buffer: Buffer.from(
      "Date: Fri, 11 Dec 2026 00:00:00 +0000\r\nFrom: sales@example.test\r\nSubject: Orchard tools\r\nContent-Type: text/plain\r\n\r\nGarden spade 12.00\r\n"
    ),
  });
  await expect(page.getByRole("link", { name: /Orchard tools/ })).toBeVisible();
  await page.screenshot({ path: info.outputPath("receipts.png") });
  await page.getByRole("searchbox", { name: /Search by merchant/ }).fill("Meadow");
  await expect(page.getByRole("link", { name: /Orchard tools/ })).toHaveCount(0);
  await entry.click();
  const download = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download original" }).click();
  expect(await readFile(await (await download).path())).toEqual(buffer);
  await page.route(
    "**/api/v1/receipts/*",
    route =>
      route.request().method() === "DELETE"
        ? route.fulfill({ status: 409, json: { code: "receipt_attached" } })
        : route.continue(),
    { times: 1 }
  );
  const remove = page.getByRole("button", { name: "Delete receipt", exact: true });
  await remove.click();
  await page.getByRole("button", { name: "Confirm deletion" }).click();
  await expect(page.getByText("Still attached to an item")).toBeVisible();
  await remove.click();
  await page.getByRole("button", { name: "Confirm deletion" }).click();
  await expect(entry).toHaveCount(0);
  await expect(page.getByRole("link", { name: /Orchard tools/ })).toBeVisible();
});

test("members see parsed lines and claims without owner controls", async ({ page }, info) => {
  const id = crypto.randomUUID();
  const receipt = {
    id,
    filename: "Meadow supply.pdf",
    state: "parsed",
    kind: "paid_receipt",
    merchant: "Meadow supply",
    currency: "USD",
    orderNumber: "MS-125",
    orderDate: "2026-05-16",
    subtotal: 50,
    tax: 4,
    total: 54,
    shipping: 0,
    discount: 0,
    claimedLines: 1,
    notes: "Paid in store",
    lines: [
      {
        id: crypto.randomUUID(),
        description: "Garden spade",
        quantity: 1,
        net: 32,
        sku: "G-120",
        claims: [{ entityId: crypto.randomUUID(), entityName: "Garden spade", quantity: 1 }],
      },
      { id: crypto.randomUUID(), description: "Pruning shears", quantity: 1, net: 18, sku: "G-250", claims: [] },
    ],
  };
  await page.route("**/groups/members", route => route.fulfill({ json: [] }));
  await page.route("**/receipts?*page=*", route =>
    route.fulfill({ json: { items: [receipt], page: 1, pageSize: 20, total: 1 } })
  );
  await page.route("**/receipts/" + id, route => route.fulfill({ json: receipt }));
  await page.goto("/receipts");
  await page.getByRole("link", { name: /Meadow supply/ }).click();
  await expect(page.getByRole("link", { name: /Garden spade/ })).toBeVisible();
  await expect(page.getByText(/32\.00/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Read again" })).toBeDisabled();
  await expect(page.getByRole("button", { name: "Delete receipt" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "AI settings" })).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("receipt-detail.png") });
  await page.setViewportSize({ width: 375, height: 812 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
});

test("pending details refresh, show the parser error and allow another read", async ({ page }) => {
  const id = crypto.randomUUID();
  let state = "parsing";
  await page.route("**/receipts/status", route => route.fulfill({ json: { parserAssigned: true } }));
  await page.route("**/receipts/" + id, route =>
    route.fulfill({
      json: {
        id,
        state,
        filename: "Garden tools.png",
        claimedLines: 0,
        parseError: state === "failed" ? "The document could not be read." : "",
      },
    })
  );
  await page.route("**/receipts/" + id + "/reparse", route => {
    expect(route.request().method()).toBe("POST");
    state = "uploaded";
    return route.fulfill({ status: 204 });
  });
  await page.goto("/receipts?id=" + id);
  const again = page.getByRole("button", { name: "Read again" });
  await expect(again).toBeDisabled();
  await expect(page.getByText("Reading", { exact: true })).toBeVisible();
  state = "failed";
  await expect(page.getByText("The document could not be read.")).toBeVisible({ timeout: 10000 });
  await again.click();
  await expect(page.getByText("Waiting to be read")).toBeVisible();
  await expect(page.getByText("The document could not be read.")).toHaveCount(0);
});

test("owners can review separate receipt grants without a model", async ({ page }, info) => {
  await page.goto("/collection/ai");
  await page.getByRole("button", { name: "Assignments", exact: true }).click();
  for (const [feature, rule] of [
    ["receipts", "Needs receipt text and documents"],
    ["receipts.index", "Needs receipt text and search queries"],
  ] as const) {
    const card = page.locator(`[id="ai-assignment-${feature}"]`);
    await choose(card.getByRole("combobox", { name: "This feature is" }), "assigned");
    await expect(card.locator("[data-ai-data-rule]")).toContainText(rule);
    await card.screenshot({ path: info.outputPath(feature + "-settings.png") });
  }
});

test("switching collections drops the search and data from the previous collection", async ({ page }) => {
  const second = await page.request.post("/api/v1/groups", { data: { name: "Second collection" } });
  expect(second.ok()).toBeTruthy();
  const { id } = await second.json();
  const queries: string[] = [];
  await page.route("**/receipts?*page=*", async route => {
    const request = route.request();
    const other = request.headers()["x-tenant"] === id;
    if (other) queries.push(new URL(request.url()).searchParams.get("q") ?? "");
    const items = other ? [] : [{ id: crypto.randomUUID(), filename: "Private purchase.pdf", state: "uploaded" }];
    await route.fulfill({ json: { items, page: 1, pageSize: 20, total: items.length } });
  });
  await page.goto("/receipts");
  const row = page.getByRole("link", { name: /Private purchase/ });
  await expect(row).toBeVisible();
  const search = page.getByRole("searchbox", { name: /Search by merchant/ });
  await search.fill("Private purchase");
  await expect(row).toBeVisible();
  await page.getByRole("combobox", { name: "Select collection" }).click();
  const picker = page.getByPlaceholder(/Search collections/i);
  await picker.fill("Second collection");
  await picker.press("Enter");
  await expect(page.getByText("No receipts yet")).toBeVisible();
  await expect(row).toHaveCount(0);
  await expect(search).toHaveValue("");
  expect(queries.length).toBeGreaterThan(0);
  expect(queries.every(query => query === "")).toBe(true);
});
