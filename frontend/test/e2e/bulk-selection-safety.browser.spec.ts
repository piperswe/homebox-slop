import { expect, test, type Page } from "../playwright";
import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
const total = 13;
async function fixture(page: Page) {
  const email = `selection-safety-${randomUUID()}@example.test`;
  const password = "Synthetic bulk selection test password";
  await expect(async () => {
    const registration = await page.request.post("/api/v1/users/register", {
      data: { name: "Selection fixture", email, password, token: "" },
    });
    expect(registration.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  const types = await page.request.get("/api/v1/entity-types");
  expect(types.ok()).toBeTruthy();
  const entityTypes = await types.json();
  const locationType = (entityTypes.items ?? entityTypes).find((type: { isLocation: boolean }) => type.isLocation).id;
  const location = await page.request.post("/api/v1/entities", {
    data: { name: "Synthetic garage", quantity: 1, entityTypeId: locationType },
  });
  expect(location.ok()).toBeTruthy();
  const parentId = (await location.json()).id as string;
  for (let i = 0; i < total; i++) {
    const created = await page.request.post("/api/v1/entities", {
      data: { name: `Selection fixture ${String(i).padStart(2, "0")}`, description: "", quantity: 1, parentId },
    });
    expect(created.ok()).toBeTruthy();
  }
  await page.goto("/search?q=Selection%20fixture");
  await page.getByRole("button", { name: "Card", exact: true }).click();
  await expect(page.getByRole("checkbox", { name: "Select card" })).toHaveCount(12);
  return parentId;
}

test("deselecting one item retains the other matches across unlisted pages", async ({ page }) => {
  await fixture(page);
  const bar = page.getByRole("region", { name: "Selected items" });
  const first = page.getByRole("checkbox", { name: "Select card" }).first();
  await first.click();
  await bar.getByRole("button", { name: `Select all ${total} matching` }).click();
  await expect(bar).toContainText(`${total} selected`);
  await first.click();
  await expect(bar).toContainText(`${total - 1} selected`);
  // Replacing the listing cannot silently keep only the visible page subset.
  const release = Promise.withResolvers<void>();
  const requested = Promise.withResolvers<void>();
  const replacement = (url: URL) =>
    url.searchParams.get("q") === "Selection fixture 12" && url.searchParams.has("pageSize");
  await page.route(replacement, async route => {
    requested.resolve();
    await release.promise;
    await route.continue();
  });
  try {
    await page.getByRole("searchbox", { name: "Search", exact: true }).fill("Selection fixture 12");
    await requested.promise;
    await expect(page.locator("#selectable-subtitle").getByRole("checkbox", { name: "Select all" })).toBeDisabled();
    release.resolve();
    await expect(page.getByRole("heading", { name: "Selection fixture 12", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "Selection fixture 00", exact: true })).toHaveCount(0);
    await expect(bar).toBeHidden();
  } finally {
    release.resolve();
  }
});

test("bulk controls fail closed while loading or empty, in card and table views", async ({ page }) => {
  await fixture(page);
  const bar = page.getByRole("region", { name: "Selected items" });
  const cardControls = page.locator("#selectable-subtitle");
  await expect(cardControls.getByRole("button", { name: "Open menu" })).toBeDisabled();
  const release = Promise.withResolvers<void>();
  const requested = Promise.withResolvers<void>();
  const unpaged = (url: URL) => url.searchParams.get("q") === "Selection fixture" && !url.searchParams.has("pageSize");
  await page.route(unpaged, async route => {
    requested.resolve();
    await release.promise;
    await route.continue();
  });
  try {
    await page.getByRole("checkbox", { name: "Select card" }).first().click();
    await bar.getByRole("button", { name: `Select all ${total} matching` }).click();
    await requested.promise;
    await expect(cardControls.getByRole("checkbox", { name: "Select all" })).toBeDisabled();
    await expect(cardControls.getByRole("button", { name: "Open menu" })).toBeDisabled();
    await expect(page.getByRole("checkbox", { name: "Select card" }).first()).toBeDisabled();
    await expect(bar.getByRole("button", { name: "Select page" })).toBeDisabled();
    await expect(bar.getByRole("button", { name: "Delete" })).toBeDisabled();
    await bar.getByRole("button", { name: "Clear selection" }).click();
    release.resolve();
    await expect(bar).toBeHidden();
    await expect(cardControls.getByRole("checkbox", { name: "Select all" })).toBeEnabled();
  } finally {
    release.resolve();
    await page.unroute(unpaged);
  }
  await page.getByRole("button", { name: "Table", exact: true }).click();
  const header = page.getByRole("table").getByRole("row").first();
  const headerCheckbox = header.getByRole("checkbox", { name: "Select all" });
  await expect(headerCheckbox).toBeEnabled();
  await expect(headerCheckbox).toHaveAttribute("aria-checked", "false");
  await expect(header.getByRole("button", { name: "Open menu" })).toBeDisabled();
  await page.getByRole("checkbox", { name: "Select row" }).first().click();
  await expect(headerCheckbox).toHaveAttribute("aria-checked", "mixed");
  await expect(header.getByRole("button", { name: "Open menu" })).toBeEnabled();
  await bar.getByRole("button", { name: "Clear selection" }).click();
  await expect(header.getByRole("button", { name: "Open menu" })).toBeDisabled();
});

test("synced table preferences update mounted rows, persist order, and drive export", async ({ page }) => {
  await fixture(page);
  await page.getByRole("button", { name: "Table", exact: true }).click();
  await page.evaluate(() => {
    const key = "homebox/preferences/location";
    const oldValue = localStorage.getItem(key);
    const next = JSON.parse(oldValue ?? "{}");
    next.itemsPerTablePage = 24;
    next.tableHeaders = [
      { value: "quantity", enabled: true },
      { value: "ghost", enabled: true },
      { value: "name", enabled: true },
      { value: "actions", enabled: false },
      { value: "location", enabled: true },
    ];
    const newValue = JSON.stringify(next);
    localStorage.setItem(key, newValue);
    window.dispatchEvent(new StorageEvent("storage", { key, oldValue, newValue, storageArea: localStorage }));
  });
  const rows = page.getByRole("checkbox", { name: "Select row" });
  await expect(rows).toHaveCount(total);
  const header = page.getByRole("table").getByRole("row").first();
  await expect(header.getByRole("columnheader").nth(1)).toContainText("Quantity");
  await expect(header.getByRole("columnheader").nth(2)).toContainText("Name");
  await expect(header.getByRole("button", { name: "Open menu" })).toBeVisible();
  await page.getByRole("button", { name: "Table settings" }).first().click();
  const settings = page.getByRole("dialog");
  await expect(settings.getByText("ghost", { exact: false })).toHaveCount(0);
  const nameHeader = settings.locator("label", { hasText: "Name" }).locator("..");
  await nameHeader.getByRole("button", { name: "Move up" }).click();
  await page.keyboard.press("Escape");
  await expect(header.getByRole("columnheader").nth(1)).toContainText("Name");
  await expect(header.getByRole("columnheader").nth(2)).toContainText("Quantity");
  await expect
    .poll(() =>
      page.evaluate(() => {
        const p = JSON.parse(localStorage.getItem("homebox/preferences/location") ?? "{}");
        return p.tableHeaders?.slice(0, 3).map((h: { value: string }) => h.value);
      })
    )
    .toEqual(["name", "quantity", "location"]);
  await rows.first().click();
  await header.getByRole("button", { name: "Open menu" }).click();
  const downloadJSON = page.waitForEvent("download");
  // Delete is the last entry, after the exports.
  await page.getByRole("menu").press("End");
  await expect(page.getByRole("menuitem", { name: "Delete selected items" })).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(page.getByRole("menuitem", { name: "Download table as JSON" })).toBeFocused();
  await page.keyboard.press("Enter");
  const json = JSON.parse(await readFile(await (await downloadJSON).path(), "utf8"));
  expect(json.headers.slice(0, 3)).toEqual(["name", "quantity", "location"]);
  expect(json.data).toHaveLength(1);
  expect(json.data[0].location.name).toBe("Synthetic garage");
  await header.getByRole("button", { name: "Open menu" }).click();
  const downloadCSV = page.waitForEvent("download");
  await page.getByRole("menu").press("End");
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("ArrowUp");
  await expect(page.getByRole("menuitem", { name: "Download table as CSV" })).toBeFocused();
  await page.keyboard.press("Enter");
  const csv = await readFile(await (await downloadCSV).path(), "utf8");
  expect(csv.split("\n")[0]).toMatch(/^"name","quantity","location"/);
  expect(csv).toContain('"Synthetic garage"');
});

test("detail paging retains manual selections and exports across pages", async ({ page }, info) => {
  const location = await fixture(page);
  const pages: string[] = [];
  page.on("request", request => {
    const query = new URL(request.url()).searchParams;
    if (query.get("parentIds") === location) pages.push(query.get("page") + ":" + query.get("pageSize"));
  });
  await page.goto(`/location/${location}`);
  await page.getByRole("button", { name: "Card", exact: true }).click();
  const cards = page.getByRole("checkbox", { name: "Select card" });
  const header = page.locator("#selectable-subtitle").getByRole("checkbox", { name: "Select all" });
  await expect(cards).toHaveCount(12);
  await cards.first().click();
  await expect(header).toHaveAttribute("aria-checked", "mixed");
  await page
    .getByRole("navigation", { name: /pagination/i })
    .first()
    .getByRole("button", { name: "Page 2", exact: true })
    .click();
  await expect(cards).toHaveCount(1);
  await expect(header).toHaveAttribute("aria-checked", "false");
  await expect(page.getByRole("region", { name: "Selected items" })).toContainText("1 selected");
  expect(pages).toEqual(["1:12", "2:12"]);
  await cards.first().click();
  await expect(page.getByRole("region", { name: "Selected items" })).toContainText("2 selected");
  await page.getByRole("button", { name: "Table", exact: true }).click();
  const table = page.getByRole("table");
  await expect(table.getByRole("checkbox", { name: "Select row" })).toHaveCount(1);
  await page.screenshot({ path: info.outputPath("detail-paging.png") });
  await table.getByRole("row").first().getByRole("button", { name: "Open menu" }).click();
  await page.context().setOffline(true);
  const download = page.waitForEvent("download", { timeout: 8000 });
  await page.getByRole("menuitem", { name: "Download table as JSON" }).click();
  const json = JSON.parse(await readFile(await (await download).path(), "utf8"));
  expect(json.data.map((row: { name: string }) => row.name).sort()).toEqual([
    "Selection fixture 00",
    "Selection fixture 12",
  ]);
  await page.context().setOffline(false);
  expect(pages).toEqual(["1:12", "2:12"]);
  const name = table.getByRole("button", { name: "Name", exact: true });
  await name.click();
  await expect(table.getByRole("checkbox", { name: "Select row" })).toHaveCount(12);
  await name.click();
  await expect(table.getByRole("row").nth(1)).toContainText("Selection fixture 12");
});
