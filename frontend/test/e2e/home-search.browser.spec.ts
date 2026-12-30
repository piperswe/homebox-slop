import { readFile } from "node:fs/promises";
import type { Route } from "@playwright/test";
import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

// Home and Search in a small collection of their own.

const PIXEL = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64"
);

test.use({ serviceWorkers: "block" });

async function registerAndLogin(page: Page) {
  const email = `home-search-${crypto.randomUUID()}@example.test`;
  const password = "Synthetic home and search password";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Home and Search", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

async function post(page: Page, path: string, data: object): Promise<string> {
  const response = await page.request.post(`/api/v1${path}`, { data });
  expect(response.ok(), `${path}: ${await response.text()}`).toBe(true);
  return (await response.json()).id;
}

async function locationType(page: Page): Promise<string> {
  const types: { id: string; isLocation: boolean }[] = await (await page.request.get("/api/v1/entity-types")).json();
  return types.find(type => type.isLocation)!.id;
}

async function addPhoto(page: Page, item: string) {
  const response = await page.request.post(`/api/v1/entities/${item}/attachments`, {
    multipart: {
      file: { name: "photo.png", mimeType: "image/png", buffer: PIXEL },
      type: "photo",
      primary: "true",
    },
  });
  expect(response.ok()).toBe(true);
}

const main = (page: Page) => page.locator("#main-content");
const rows = (page: Page) => page.locator("[data-list-row]");
const count = (page: Page) => page.locator("[data-list-count]");
const bar = (page: Page) => page.getByRole("region", { name: "Selected items" });
const names = (page: Page) => rows(page).getByRole("heading", { level: 2 });

async function expectNoSidewaysScroll(page: Page) {
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth))
    .toBeLessThanOrEqual(0);
}

const api = (url: URL) => url.pathname.startsWith("/api/");

/** Firefox still reaches its own machine when it is offline, so the answers are cut off too. */
async function disconnect(page: Page) {
  await page.route(api, route => route.abort());
  await page.context().setOffline(true);
}

async function reconnect(page: Page) {
  await page.unroute(api);
  await page.context().setOffline(false);
}

test.describe("Home", () => {
  test("lists the newest items as short rows, and as a table where there is room", async ({ page }) => {
    await registerAndLogin(page);
    const shed = await post(page, "/entities", {
      name: "Test shed",
      quantity: 1,
      entityTypeId: await locationType(page),
    });
    await post(page, "/entities", {
      name: "Digital calliper with a very long name, stainless steel, 300 mm, with depth gauge",
      quantity: 12,
      parentId: shed,
    });
    const drill = await post(page, "/entities", { name: "Test drill", quantity: 1, parentId: shed });

    for (const width of [390, 820]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto("/home");
      const list = page.getByTestId("recent-items");
      await expect(list.getByRole("listitem")).toHaveCount(2);
      await expect(list.getByRole("listitem").filter({ hasText: "calliper" })).toContainText("Test shed · ×12");
      await expect(list.getByRole("listitem").filter({ hasText: "Test drill" })).not.toContainText("×");
      await expect(main(page).getByRole("table")).toHaveCount(0);
      // Five of them used to be as high as five photos.
      for (const row of await list.getByRole("listitem").all()) {
        expect((await row.boundingBox())!.height).toBeLessThan(110);
      }
      await expectNoSidewaysScroll(page);
    }
    await page.getByTestId("recent-items").getByRole("link", { name: "Test drill" }).click();
    await expect(page).toHaveURL(`/item/${drill}`);

    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto("/home");
    const table = main(page).getByRole("table");
    await expect(table.locator("[data-list-row]")).toHaveCount(2);
    await expect(page.getByTestId("recent-items")).toHaveCount(0);
    // Nothing to sort in a list of the newest five.
    await expect(table.getByRole("columnheader").getByRole("button")).toHaveCount(0);
    // "No" is a quiet dash, with its word for a screen reader. A heading stands where its cells do.
    const cells = table.getByRole("row").filter({ hasText: "Test drill" }).getByRole("cell");
    const heads = table.getByRole("columnheader");
    const labels = (await heads.allInnerTexts()).map(text => text.trim());
    await expect(cells.nth(labels.indexOf("Insured"))).toHaveText(/^—\s*No$/);
    for (const [label, edge] of [
      ["Name", "left"],
      ["Quantity", "right"],
      ["Insured", "center"],
      ["Purchase price", "right"],
    ] as const) {
      const at = labels.indexOf(label);
      expect(at, label).toBeGreaterThanOrEqual(0);
      const place = (cell: typeof heads) =>
        cell.evaluate((element, side) => {
          const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
          const boxes: DOMRect[] = [];
          while (walker.nextNode()) {
            // What is only for a screen reader takes no room in the line.
            if (walker.currentNode.parentElement!.closest(".sr-only")) continue;
            const range = document.createRange();
            range.selectNodeContents(walker.currentNode);
            boxes.push(...[...range.getClientRects()].filter(box => box.width > 0));
          }
          const left = Math.min(...boxes.map(box => box.left));
          const right = Math.max(...boxes.map(box => box.right));
          return side === "left" ? left : side === "right" ? right : (left + right) / 2;
        }, edge);
      expect(Math.abs((await place(heads.nth(at))) - (await place(cells.nth(at)))), label).toBeLessThanOrEqual(2);
    }
  });

  test("has no buttons that repeat the menu, and leaves the server to Diagnostics", async ({ page }) => {
    await registerAndLogin(page);
    await page.goto("/home");
    await expect(main(page).getByRole("heading", { name: "Quick statistics" })).toBeVisible();
    for (const name of ["Maintenance", "Warranties", "Insurance"]) {
      await expect(main(page).getByRole("link", { name })).toHaveCount(0);
      await expect(page.getByRole("link", { name, exact: true }).first()).toBeVisible();
    }
    await expect(page.getByTestId("server-status")).toHaveCount(0);

    // Someone without a connection still learns about it here.
    await disconnect(page);
    const banner = page.getByTestId("offline-banner");
    await expect(banner).toBeVisible();
    await expect(banner.getByRole("button", { name: "Retry connection" })).toBeVisible();
    await reconnect(page);
    await expect(banner).toBeHidden();
  });

  test("Diagnostics shows the server, also without a session", async ({ page }) => {
    let reachable = true;
    await page.route("**/api/v1/status*", route => (reachable ? route.continue() : route.abort()));
    await page.goto("/diagnostics");
    const card = page.getByTestId("server-status");
    await expect(card).toContainText(/Online · \d+ ms/);
    const { build } = await (await page.request.get("/api/v1/status")).json();
    await expect(page.getByText(build.version, { exact: true }).first()).toBeVisible();
    // The name on a screenshot can be another one, on this device.
    await card.getByRole("button", { name: "Server name settings" }).click();
    await card.getByRole("radio", { name: "Custom name" }).check();
    await card.getByRole("textbox").fill("Test server");
    await expect(card.getByRole("heading", { name: "Test server" })).toBeVisible();

    reachable = false;
    await card.getByRole("button", { name: "Check again" }).click();
    await expect(card).toContainText("Unreachable");
    reachable = true;
    await card.getByRole("button", { name: "Check again" }).click();
    await expect(card).toContainText(/Online · \d+ ms/);
    await page.reload();
    await expect(card.getByRole("heading", { name: "Test server" })).toBeVisible();
  });
});

test.describe("Search", () => {
  test("names the results once, and sorts numbers in names by their value", async ({ page }) => {
    await registerAndLogin(page);
    for (const n of [10, 2, 1, 14, 3, 12, 4, 13, 5, 11, 6, 9, 7, 8]) {
      await post(page, "/entities", { name: `Test box ${n}`, quantity: 1 });
    }
    await page.goto("/search?orderBy=name&q=Test%20box");
    await expect(count(page)).toHaveText("14 items · Page 1 of 2");
    await expect(names(page)).toHaveText(Array.from({ length: 12 }, (_, i) => `Test box ${i + 1}`));
    await main(page).getByRole("button", { name: "Page 2", exact: true }).first().click();
    await expect(count(page)).toHaveText("14 items · Page 2 of 2");
    await expect(names(page)).toHaveText(["Test box 13", "Test box 14"]);
    const pages = main(page)
      .getByRole("navigation", { name: /pagination/i })
      .first();
    await expect(pages.getByRole("button", { name: "Last page" })).toBeDisabled();
    await pages.getByRole("button", { name: "First page" }).click();
    await expect(count(page)).toHaveText("14 items · Page 1 of 2");
    await expect(pages.getByRole("button", { name: "First page" })).toBeDisabled();
    await pages.getByRole("button", { name: "Last page" }).click();
    await expect(count(page)).toHaveText("14 items · Page 2 of 2");

    // Page numbers only where there is another page, and no second count below.
    await page.goto("/search?orderBy=name&q=Test%20box%2014");
    await expect(count(page)).toHaveText("1 item");
    await expect(main(page).getByRole("navigation", { name: /pagination/i })).toHaveCount(0);
    await expect(main(page).getByText(/selected/)).toHaveCount(0);
    await expect(main(page).getByRole("button", { name: "List settings" })).toHaveCount(1);

    // Locations are no items.
    await post(page, "/entities", {
      name: "Test box 14 shelf",
      quantity: 1,
      entityTypeId: await locationType(page),
    });
    await main(page).getByRole("button", { name: "Search locations" }).click();
    await expect(count(page)).toHaveText("1 result");

    // The order has its place above the results.
    await page.goto("/search?q=Test%20box&orderBy=name");
    await main(page).getByRole("button", { name: "Order direction: Ascending" }).click();
    await expect(page).toHaveURL(/orderDirection=desc/);
    await expect(names(page).first()).toHaveText("Test box 14");
    await main(page).getByRole("combobox", { name: "Order by" }).click();
    await page.getByRole("option", { name: "Created" }).click();
    await expect(page).toHaveURL(/orderBy=createdAt/);
    await expect(names(page).first()).toHaveText("Test box 8");
  });

  test("the bar holds every action for several items, in both views", async ({ page }) => {
    await registerAndLogin(page);
    for (const n of [1, 2, 10]) await post(page, "/entities", { name: `Test box ${n}`, quantity: 1 });
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto("/search?orderBy=name&q=Test%20box");
    const extras = async () => {
      await bar(page).getByRole("button", { name: "More" }).click();
      const entries = await page.getByRole("menu").getByRole("menuitem").allInnerTexts();
      await page.keyboard.press("Escape");
      await expect(page.getByRole("menu")).toHaveCount(0);
      return entries.map(entry => entry.trim());
    };
    const shared = ["Open in new tabs", "Add maintenance entry", "Duplicate", "Print labels"];

    await main(page).getByRole("button", { name: "Card", exact: true }).click();
    await main(page).getByRole("checkbox", { name: "Select all on this page" }).click();
    await expect(bar(page)).toContainText("3 selected");
    for (const name of ["Move", "Change tags", "Archive", "Delete"]) {
      await expect(bar(page).getByRole("button", { name, exact: true })).toBeVisible();
    }
    expect(await extras()).toEqual(shared);

    await main(page).getByRole("button", { name: "Table", exact: true }).click();
    await expect(bar(page)).toContainText("3 selected");
    expect(await extras()).toEqual([
      shared[0],
      "Expand or collapse",
      ...shared.slice(1),
      "Download as CSV",
      "Download as JSON",
    ]);

    // One line on a wide screen, beside the sidebar and not over it.
    const box = (await bar(page).boundingBox())!;
    expect(box.height).toBeLessThan(70);
    const list = (await main(page).getByRole("table").boundingBox())!;
    expect(Math.abs(box.x - list.x)).toBeLessThanOrEqual(2);
    expect(Math.abs(box.width - list.width)).toBeLessThanOrEqual(4);

    // The menu of one row uses the same words.
    await rows(page).first().getByRole("button", { name: "Open menu" }).click();
    for (const name of ["Move", "Change tags", "Archive", "Duplicate", "Delete"]) {
      await expect(page.getByRole("menuitem", { name, exact: true })).toBeVisible();
    }
    await page.keyboard.press("Escape");
    await expect(page.getByRole("menu")).toHaveCount(0);

    // Without a connection the bar stands above the notice, and its export still works.
    await disconnect(page);
    const banner = page.getByTestId("offline-banner");
    await expect(banner).toBeVisible();
    await expect
      .poll(async () => {
        const [own, notice] = [(await bar(page).boundingBox())!, (await banner.boundingBox())!];
        return own.y + own.height <= notice.y;
      })
      .toBe(true);
    await expect(bar(page).getByRole("button", { name: "Delete" })).toBeDisabled();
    await bar(page).getByRole("button", { name: "More" }).click();
    const download = page.waitForEvent("download");
    await page.getByRole("menuitem", { name: "Download as JSON" }).click();
    const json = JSON.parse(await readFile(await (await download).path(), "utf8"));
    expect(json.data.map((row: { name: string }) => row.name)).toEqual(["Test box 1", "Test box 2", "Test box 10"]);
    await reconnect(page);
  });

  test("the bar keeps its close button and whole words on a phone", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await registerAndLogin(page);
    for (let n = 1; n <= 13; n++) await post(page, "/entities", { name: `Test box ${n}`, quantity: 1 });
    await page.goto("/search?orderBy=name&q=Test%20box");
    for (const view of ["Card", "Table"]) {
      await main(page).getByRole("button", { name: view, exact: true }).click();
      await rows(page).first().getByRole("checkbox").click();
      await expect(bar(page)).toBeVisible();
      await expect(bar(page).getByRole("button", { name: "Select all 13 matching" })).toBeVisible();
      // It takes its place from the list.
      await expect.poll(async () => (await bar(page).boundingBox())!.width).toBeGreaterThan(300);
      const own = (await bar(page).boundingBox())!;
      expect(own.x).toBeGreaterThanOrEqual(0);
      expect(own.x + own.width).toBeLessThanOrEqual(390);
      const close = (await bar(page).getByRole("button", { name: "Clear selection" }).boundingBox())!;
      expect(close.x).toBeGreaterThan(300);
      expect(close.y - own.y).toBeLessThan(20);
      // All actions in one line, none cut off.
      const actions = bar(page).locator("[data-bulk-actions] button");
      const tops = await actions.evaluateAll(buttons => buttons.map(b => Math.round(b.getBoundingClientRect().top)));
      expect(new Set(tops).size).toBe(1);
      expect(await actions.evaluateAll(buttons => buttons.filter(b => b.scrollWidth > b.clientWidth).length)).toBe(0);
      // The end of the list can be reached above the bar.
      await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
      await expect
        .poll(async () => {
          const last = (await rows(page).last().boundingBox())!;
          return last.y + last.height <= (await bar(page).boundingBox())!.y;
        })
        .toBe(true);
      await expectNoSidewaysScroll(page);
      await bar(page).getByRole("button", { name: "Clear selection" }).click();
      await expect(bar(page)).toBeHidden();
    }
  });

  test("the filters say what they do, and old addresses keep their meaning", async ({ page }) => {
    await registerAndLogin(page);
    const pictured = await post(page, "/entities", { name: "Test lamp", quantity: 1 });
    await addPhoto(page, pictured);
    await post(page, "/entities", { name: "Test drill", quantity: 1 });
    await page.goto("/search?orderBy=name&q=Test");
    await expect(names(page)).toHaveText(["Test drill", "Test lamp"]);

    await main(page).getByRole("button", { name: "More filters", exact: true }).click();
    const panel = page.getByRole("dialog").filter({ has: page.getByRole("button", { name: "Reset search" }) });
    for (const name of [
      "Include archived items",
      "Exclude the selected tags",
      "Require all selected tags",
      "Filter by custom fields",
    ]) {
      const control = (await panel.getByRole("switch", { name, exact: true }).boundingBox())!;
      // The switch stands before its name, not at the far side.
      expect(control.x - (await panel.boundingBox())!.x).toBeLessThan(40);
    }
    // The sort order has moved to the results.
    await expect(panel.getByRole("combobox")).toHaveCount(2);
    await panel.getByRole("combobox", { name: "Photo" }).click();
    await expect(page.getByRole("option")).toHaveText(["All", "With photo", "Without photo"]);
    await page.getByRole("option", { name: "With photo", exact: true }).click();
    await expect(names(page)).toHaveText(["Test lamp"]);
    await expect(page).toHaveURL(/[?&]onlyWithPhoto=true/);
    await panel.getByRole("combobox", { name: "Photo" }).click();
    await page.getByRole("option", { name: "Without photo", exact: true }).click();
    await expect(names(page)).toHaveText(["Test drill"]);
    await expect(page).toHaveURL(/[?&]onlyWithoutPhoto=true/);
    await expect(page).not.toHaveURL(/onlyWithPhoto=/);
    await page.keyboard.press("Escape");
    await main(page).getByRole("button", { name: "Remove filter Without photo" }).click();
    await expect(names(page)).toHaveCount(2);
    await expect(page).not.toHaveURL(/onlyWith/);

    // Both used to be possible; the first one won.
    for (const [flags, expected] of [
      ["onlyWithPhoto=true", ["Test lamp"]],
      ["onlyWithoutPhoto=true", ["Test drill"]],
      ["onlyWithPhoto=true&onlyWithoutPhoto=true", ["Test lamp"]],
    ] as const) {
      // The former address of the page, too.
      await page.goto(`/items?orderBy=name&q=Test&${flags}`);
      await expect(page).toHaveURL(/\/search\?/);
      await expect(names(page)).toHaveText([...expected]);
      await expect(main(page).getByRole("button", { name: /^Remove filter With(out)? photo$/ })).toHaveCount(1);
    }

    // So could a saved search.
    await main(page).getByRole("button", { name: "Saved searches" }).click();
    await page.getByRole("textbox", { name: "Save search as…" }).fill("Old search");
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");
    await main(page).getByRole("button", { name: "Clear all", exact: true }).click();
    await expect(names(page)).toHaveCount(2);
    await main(page).getByRole("button", { name: "Saved searches" }).click();
    await page.getByRole("button", { name: "Old search", exact: true }).click();
    await expect(names(page)).toHaveText(["Test lamp"]);
    await expect(page).toHaveURL(/onlyWithPhoto=true&onlyWithoutPhoto=true/);
    await expect(main(page).getByRole("button", { name: "Remove filter With photo" })).toBeVisible();
  });

  test("places and tags with the same name show their path", async ({ page }) => {
    await registerAndLogin(page);
    const entityTypeId = await locationType(page);
    const places: Record<string, string> = {};
    for (const room of ["Test loft", "Test workshop"]) {
      const parentId = await post(page, "/entities", { name: room, quantity: 1, entityTypeId });
      places[room] = await post(page, "/entities", { name: "Test shelf", quantity: 1, entityTypeId, parentId });
    }
    const tags: Record<string, string> = {};
    for (const parent of ["Test cables", "Test tools"]) {
      const parentId = await post(page, "/tags", { name: parent, description: "", color: "" });
      tags[parent] = await post(page, "/tags", { name: "Test spare", description: "", color: "", parentId });
    }
    const lamp = await post(page, "/entities", { name: "Test lamp", quantity: 1, parentId: places["Test loft"] });
    const tagged = await page.request.patch(`/api/v1/entities/${lamp}`, {
      data: { id: lamp, tagIds: [tags["Test tools"]] },
    });
    expect(tagged.ok(), await tagged.text()).toBe(true);

    await page.goto(`/search?loc=${places["Test loft"]}&tag=${tags["Test tools"]}`);
    await expect(names(page)).toHaveText(["Test lamp"]);
    // Which of the two, in the chips and in the lists behind them.
    await expect(
      main(page).getByRole("button", { name: "Remove filter Location: Test loft > Test shelf" })
    ).toBeVisible();
    await expect(main(page).getByRole("button", { name: "Remove filter Tag: Test tools > Test spare" })).toBeVisible();
    for (const [filter, word, chosen, other] of [
      ["Locations", "shelf", "Test loft > Test shelf", "Test workshop > Test shelf"],
      ["Tags", "spare", "Test tools > Test spare", "Test cables > Test spare"],
    ] as const) {
      await main(page)
        .getByRole("button", { name: `${filter} (1)`, exact: true })
        .click();
      const search = page.getByRole("textbox", { name: `Search in ${filter}` });
      await search.fill(word);
      const list = page.getByRole("dialog").filter({ has: search });
      await expect(list.locator("label")).toHaveCount(2);
      await expect(list.locator("label").filter({ hasText: chosen }).getByRole("checkbox")).toBeChecked();
      await expect(list.locator("label").filter({ hasText: other }).getByRole("checkbox")).not.toBeChecked();
      // The path can be searched for, too.
      await search.fill(other.split(" > ")[0]!);
      await expect(list.locator("label").filter({ hasText: other })).toHaveCount(1);
      await expect(list.locator("label").filter({ hasText: chosen })).toHaveCount(0);
      await page.keyboard.press("Escape");
      await expect(search).toBeHidden();
    }

    // An archived place in an address is still that filter, not none.
    expect(
      (
        await page.request.patch(`/api/v1/entities/${places["Test loft"]}`, {
          data: { id: places["Test loft"], archived: true },
        })
      ).ok()
    ).toBe(true);
    await post(page, "/entities", { name: "Test elsewhere", quantity: 1 });
    await page.goto(`/search?loc=${places["Test loft"]}`);
    await expect(names(page)).toHaveText(["Test lamp"]);
    await expect(main(page).getByRole("button", { name: /^Remove filter Location: .*Test shelf/ })).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`loc=${places["Test loft"]}`));
  });

  test("one box filters by attachment, and one button asks whether you own it", async ({ page }) => {
    await registerAndLogin(page);
    await page.goto("/search");
    const box = main(page).locator("summary", { hasText: "Filter by attachment" });
    await expect(box).toBeVisible();
    await expect(main(page).locator("summary")).toHaveCount(1);
    await expect(main(page).getByRole("link", { name: "Browse attachments" })).toBeHidden();
    await box.click();
    await expect(main(page).getByRole("button", { name: "Apply filter" })).toBeVisible();
    await expect(main(page).getByRole("link", { name: "Browse attachments" })).toHaveAttribute(
      "href",
      "/attachment-search"
    );
    await expect(page.getByText("Product UPC")).toHaveCount(0);
    await main(page).getByRole("button", { name: "Do I already own this?" }).click();
    await expect(page.getByRole("dialog", { name: "Do I already own this?" })).toBeVisible();
  });

  test("a copy that is ready after the selection was cleared still shows", async ({ page }) => {
    await registerAndLogin(page);
    for (const n of [1, 2]) await post(page, "/entities", { name: `Test box ${n}`, quantity: 1 });
    await page.goto("/search?orderBy=name&q=Test%20box");
    await rows(page).first().getByRole("checkbox").click();
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    const requested = page.waitForRequest(/\/duplicate$/);
    await page.route(/\/duplicate$/, async route => {
      await held;
      await route.continue();
    });
    await bar(page).getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Duplicate" }).click();
    await requested;
    await bar(page).getByRole("button", { name: "Clear selection" }).click();
    await expect(bar(page)).toBeHidden();
    release();
    await expect(count(page)).toHaveText("3 items");
    await expect(rows(page)).toHaveCount(3);
  });

  test("a choice made while the filters of an address are still loading ends up in the address", async ({ page }) => {
    await registerAndLogin(page);
    for (let n = 1; n <= 13; n++) await post(page, "/entities", { name: `Test box ${n}`, quantity: 1 });
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    await page.route("**/api/v1/tags", async route => {
      await held;
      await route.continue();
    });
    const asked = page.waitForRequest("**/api/v1/tags");
    await page.goto("/search?q=Test&orderBy=name&page=2");
    await asked;
    // What the address is about to fill waits. A word or an order does not have to.
    for (const name of ["Locations", "Tags", "Item types", "More filters", "Saved searches"]) {
      await expect(main(page).getByRole("button", { name, exact: true })).toBeDisabled();
    }
    await main(page).locator("summary", { hasText: "Filter by attachment" }).click();
    await expect(main(page).getByRole("button", { name: "Apply filter" })).toBeDisabled();
    await main(page).getByRole("searchbox", { name: "Search" }).fill("Test box 1");
    await main(page).getByRole("button", { name: "Order direction: Ascending" }).click();
    await expect(main(page).getByRole("button", { name: "Order direction: Descending" })).toBeVisible();
    release();
    await expect(names(page).first()).toHaveText("Test box 13");
    await expect(page).toHaveURL(/orderDirection=desc/);
    await expect(page).toHaveURL(/[?&]q=Test(\+|%20)box(\+|%20)1(&|$)/);
    await expect(page).not.toHaveURL(/[?&]page=/);
    await expect(rows(page)).toHaveCount(5);
    await expect(main(page).getByRole("button", { name: "Saved searches" })).toBeEnabled();
  });

  test("going back closes an open filter menu, which would show the filters of the page before", async ({ page }) => {
    await registerAndLogin(page);
    const tag = await post(page, "/tags", { name: "Test tag", description: "", color: "" });
    const lamp = await post(page, "/entities", { name: "Test lamp", quantity: 1 });
    expect((await page.request.patch(`/api/v1/entities/${lamp}`, { data: { id: lamp, tagIds: [tag] } })).ok()).toBe(
      true
    );
    await post(page, "/entities", { name: "Test drill", quantity: 1 });
    await page.goto(`/search?orderBy=name&tag=${tag}`);
    await expect(names(page)).toHaveText(["Test lamp"]);
    await main(page).getByRole("button", { name: "Clear all", exact: true }).click();
    await expect(names(page)).toHaveText(["Test drill", "Test lamp"]);
    for (const [button, inside] of [
      ["Tags", page.getByRole("textbox", { name: "Search in Tags" })],
      ["More filters", page.getByRole("switch", { name: "Filter by custom fields" })],
    ] as const) {
      await main(page).getByRole("button", { name: button, exact: true }).click();
      await expect(inside).toBeVisible();
      await page.evaluate(() => history.back());
      await expect(names(page)).toHaveText(["Test lamp"]);
      await expect(inside).toHaveCount(0);
      await expect(main(page).getByRole("button", { name: "Tags (1)", exact: true })).toBeEnabled();
      await page.evaluate(() => history.forward());
      await expect(names(page)).toHaveText(["Test drill", "Test lamp"]);
    }
  });

  test("a filtered address opened first in a visit waits for the collection", async ({ page }) => {
    await registerAndLogin(page);
    const tag = await post(page, "/tags", { name: "Test tag", description: "", color: "" });
    const lamp = await post(page, "/entities", { name: "Test lamp", quantity: 1, tagIds: [tag] });
    await post(page, "/entities", { name: "Test drill", quantity: 1 });
    expect((await page.request.patch(`/api/v1/entities/${lamp}`, { data: { id: lamp, tagIds: [tag] } })).ok()).toBe(
      true
    );
    // Which collection is open is known only after the filters were asked for, and here
    // it is not the default one that answered them. That empties the lists, and the first
    // answer comes when they are asked for again.
    await page.route("**/api/v1/users/self", async route => {
      const response = await route.fetch();
      const body = await response.json();
      body.item.defaultGroupId = "00000000-0000-4000-8000-000000000000";
      await route.fulfill({ response, json: body }).catch(() => undefined);
    });
    let asked = 0;
    let first = () => {};
    let again = () => {};
    const askedFirst = new Promise<void>(resolve => (first = resolve));
    const askedAgain = new Promise<void>(resolve => (again = resolve));
    const confirm = async (route: Route) => {
      await askedFirst;
      await route.continue().catch(() => undefined);
    };
    await page.route("**/api/v1/groups", confirm);
    await page.route("**/api/v1/groups/all", confirm);
    await page.route("**/api/v1/tags", async route => {
      if (++asked === 1) {
        first();
        await askedAgain;
      } else {
        again();
        // The answer to the first request is in, and of no use, before the next one.
        await new Promise(resolve => setTimeout(resolve, 500));
      }
      await route.continue().catch(() => undefined);
    });
    await page.goto(`/search?tag=${tag}`);
    await expect(names(page)).toHaveText(["Test lamp"], { timeout: 10_000 });
    await expect(main(page).getByRole("button", { name: "Remove filter Tag: Test tag" })).toBeVisible();
  });

  test("Back twice in a row ends at the results of that address", async ({ page }) => {
    await registerAndLogin(page);
    for (const name of ["Test drill", "Test lamp", "Test cable"]) {
      await post(page, "/entities", { name, quantity: 1 });
    }
    await page.goto("/search?q=drill");
    await expect(names(page)).toHaveText(["Test drill"]);
    const box = main(page).getByRole("searchbox", { name: "Search" });
    for (const word of ["lamp", "cable"]) {
      await box.fill(word);
      await expect(page).toHaveURL(new RegExp(`q=${word}`));
      await expect(names(page)).toHaveText([`Test ${word}`]);
    }
    // The answer for the address in between comes last.
    await page.route(
      url => url.pathname === "/api/v1/entities" && url.searchParams.get("q") === "lamp",
      async route => {
        await new Promise(resolve => setTimeout(resolve, 1_000));
        await route.continue().catch(() => undefined);
      }
    );
    await page.evaluate(async () => {
      history.back();
      await new Promise(resolve => setTimeout(resolve, 60));
      history.back();
    });
    await expect(page).toHaveURL(/q=drill/);
    await expect(names(page)).toHaveText(["Test drill"]);
    await page.waitForTimeout(1_800);
    await expect(names(page)).toHaveText(["Test drill"]);
    await expect(box).toHaveValue("drill");
    await expect(page).toHaveURL(/q=drill/);
  });

  test("everything fits at the widths of a phone, a tablet and a desktop", async ({ page }) => {
    await registerAndLogin(page);
    for (let n = 1; n <= 13; n++) await post(page, "/entities", { name: `Test box ${n}`, quantity: 1 });
    for (const width of [390, 820, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto("/search?q=Test");
      await expect(names(page).first()).toBeVisible();
      for (const name of ["Locations", "Tags", "Item types", "More filters", "Saved searches", "Tips"]) {
        const { x, width: own } = (await main(page).getByRole("button", { name, exact: true }).boundingBox())!;
        expect(x, `${name} at ${width}`).toBeGreaterThanOrEqual(0);
        expect(x + own, `${name} at ${width}`).toBeLessThanOrEqual(width);
      }
      // The actions for a selection stay in one line, too.
      await rows(page).first().getByRole("checkbox").click();
      const actions = bar(page).locator("[data-bulk-actions] button");
      await expect
        .poll(async () => {
          const tops = await actions.evaluateAll(all => all.map(b => Math.round(b.getBoundingClientRect().top)));
          return new Set(tops).size;
        }, `actions at ${width}`)
        .toBe(1);
      await expectNoSidewaysScroll(page);
    }
  });
});
