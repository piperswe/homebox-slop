import { expect, test, type Locator, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({
  serviceWorkers: "block",
  viewport: { width: 390, height: 844 },
  hasTouch: true,
});

// A collection of its own, so other specs' items don't move the letters around.
async function registerAndLogin(page: Page) {
  const email = `search-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";

  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Search Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

// Thirty names over three letters: enough for the jump rail and three pages.
async function createItems(page: Page) {
  for (const letter of ["a", "m", "z"]) {
    for (let i = 10; i < 20; i++) {
      const data = {
        name: `${letter}-thing ${i}`,
        description: "",
        quantity: 1,
      };
      const created = await page.request.post("/api/v1/entities", { data });
      expect(created.ok()).toBe(true);
      if (letter === "m" && i === 10) {
        const item = await created.json();
        const updated = await page.request.put(`/api/v1/entities/${item.id}`, {
          data: {
            ...data,
            id: item.id,
            entityTypeId: item.entityType.id,
            tagIds: [],
            fields: [{ type: "text", name: "Shelf", textValue: "top" }],
          },
        });
        expect(updated.ok()).toBe(true);
      }
    }
  }
}

const names = (page: Page) => page.locator("[data-list-row] h2");

/** Opens the letters of the A–Z button. */
async function letters(page: Page) {
  await page.getByRole("button", { name: "Jump by letter, A–Z" }).tap();
  const dialog = page.getByRole("dialog", { name: "Jump by letter" });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function jumpTo(page: Page, letter: string) {
  await (await letters(page)).getByRole("button", { name: `Jump to ${letter}`, exact: true }).tap();
}

/** The Search page has its own box, so the header offers one only from the other pages. */
async function searchFromHome(page: Page, query: string) {
  const header = page.locator("header");
  await expect(header.getByRole("button", { name: "Search", exact: true })).toHaveCount(0);
  const tabs = page.getByRole("navigation", { name: "Quick navigation" });
  await tabs.getByRole("link", { name: "Home", exact: true }).tap();
  await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
  await header.getByRole("button", { name: "Search", exact: true }).tap();
  const box = header.getByRole("searchbox", { name: "Search" });
  await box.fill(query);
  await box.press("Enter");
}

test.describe("search filters and jumping to a letter", () => {
  test.describe.configure({ timeout: 90_000 });

  test.beforeEach(async ({ page }) => {
    await registerAndLogin(page);
    await createItems(page);
  });

  test("an out-of-range search page recovers to the final available page", async ({ page }) => {
    await page.goto("/search?orderBy=name&q=thing&page=9");
    await expect(page).toHaveURL(/[?&]page=3(&|$)/);
    await expect(names(page).first()).toHaveText("z-thing 14");
  });

  test("a second letter wins over one still loading", async ({ page }) => {
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    await page.route(
      url => url.pathname.endsWith("/api/v1/entities") && url.searchParams.get("page") === "2",
      async route => {
        // Only the results of the page holding Z are held back.
        if (route.request().url().includes("pageSize=12")) await held;
        await route.continue();
      }
    );

    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    const pageTwo = page.waitForRequest(
      request => request.url().includes("page=2") && request.url().includes("pageSize=12")
    );
    await jumpTo(page, "Z");
    await pageTwo;
    await jumpTo(page, "A");

    await expect(names(page).first()).toHaveText("a-thing 10");
    release();
    await expect(page).not.toHaveURL(/[?&]page=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
  });

  test("the A–Z button does not cover the controls above the results", async ({ page }) => {
    for (const height of [844, 600]) {
      await page.setViewportSize({ width: 390, height });
      await page.goto("/search?orderBy=name");
      await expect(names(page).first()).toHaveText("a-thing 10");
      const button = page.getByRole("button", { name: "Jump by letter, A–Z" });
      const top = async (target: Locator) => (await target.boundingBox())!.y;
      const first = page.locator("[data-list-row]").first();
      const tabBar = page.getByRole("navigation", { name: "Quick navigation" });
      // At the first result, or above the tab bar where that is further down.
      await expect
        .poll(async () => (await top(button)) - Math.min(await top(first), (await top(tabBar)) - 92))
        .toBeGreaterThanOrEqual(0);
      // Half way up once the results fill the screen.
      await first.evaluate(element => window.scrollTo(0, element.getBoundingClientRect().bottom + scrollY));
      await expect.poll(async () => Math.round((await top(button)) + 22 - height / 2)).toBe(0);
    }
  });

  test("the A–Z button gives way to the bar for selected items, and to a tap elsewhere", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    const button = page.getByRole("button", { name: "Jump by letter, A–Z" });
    await letters(page);
    const query = page.getByRole("searchbox", { name: "Search" });
    await query.tap();
    await expect(page.getByRole("dialog", { name: "Jump by letter" })).toHaveCount(0);
    await expect(query).toBeFocused();
    await letters(page);
    await page.keyboard.press("Escape");
    await expect(button).toBeFocused();

    // Room for both on a tall screen, not on a short one.
    await page.getByRole("checkbox", { name: "Select card" }).first().tap();
    const bar = page.getByRole("region", { name: "Selected items" });
    await expect(bar).toBeVisible();
    await page.locator("[data-list-row]").nth(3).scrollIntoViewIfNeeded();
    await expect(button).toBeVisible();
    await page.setViewportSize({ width: 568, height: 320 });
    await expect(button).toBeHidden();
    await bar.getByRole("button", { name: "Clear selection", exact: true }).tap();
    await expect(button).toBeVisible();
  });

  test("a letter wins over a page just chosen", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    await letters(page);
    // Both in one task: the page's own search is still waiting out its debounce.
    await page.evaluate(() => {
      const button = [...document.querySelectorAll("button")].find(b => b.textContent?.trim() === "2");
      button!.click();
      document.querySelector<HTMLButtonElement>('[aria-label="Jump to #"]')!.click();
    });

    // Past the debounce and the loading indicator.
    await page.waitForTimeout(1_500);
    await expect(page).not.toHaveURL(/[?&]page=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
  });

  test("a jump goes by the current total, not the one on screen", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    // More names ahead of Z than the results on screen know about.
    for (let i = 10; i < 38; i++) {
      const data = { name: `b-thing ${i}`, description: "", quantity: 1 };
      expect((await page.request.post("/api/v1/entities", { data })).ok()).toBe(true);
    }
    const nameCounts = page.waitForResponse(response =>
      new URL(response.url()).pathname.endsWith("/entities/name-counts")
    );
    await jumpTo(page, "Z");
    expect(await (await nameCounts).json()).toEqual({ total: 58, before: 48 });

    // The 48 names ahead of Z put it at the top of the fifth page.
    // The new account's locations are excluded.
    await expect(page).toHaveURL(/[?&]page=5(&|$)/);
    await expect(names(page).first()).toHaveText("z-thing 10");
  });

  test("a jump within the page on screen reloads it", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    const data = { name: "0-thing", description: "", quantity: 1 };
    expect((await page.request.post("/api/v1/entities", { data })).ok()).toBe(true);
    await jumpTo(page, "#");

    await expect(names(page).first()).toHaveText("0-thing");
  });

  test("a dropped connection does not leave the results loading", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    // Unrouting needs the same matcher, not one that looks alike.
    const results = (url: URL) => url.pathname.endsWith("/api/v1/entities");
    await page.route(results, route => route.abort());
    await page.getByRole("button", { name: "Search", exact: true }).last().tap();
    await expect(page.getByText("Failed to search items").first()).toBeVisible();
    await expect(page.locator("main [role=status] .animate-spin")).toHaveCount(0);

    await page.unroute(results);
    await page.getByRole("button", { name: "Search", exact: true }).last().tap();
    await expect(names(page).first()).toBeVisible();
  });

  test("a failed field lookup does not leave search locked", async ({ page }) => {
    await page.route(
      url => url.pathname.endsWith("/api/v1/entities/fields/values"),
      route => route.abort()
    );
    await page.goto("/search?orderBy=name&fieldSelector=true&fields=Shelf%3Dtop");
    await expect(names(page)).toHaveText(["m-thing 10"]);
  });

  test("clearing while the URL's filters are restored is not undone", async ({ page }) => {
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    await page.route(
      url => url.pathname.endsWith("/api/v1/tags"),
      async route => {
        await held;
        await route.continue();
      }
    );
    const created = await page.request.post("/api/v1/tags", {
      data: { name: "spare", description: "", color: "" },
    });
    expect(created.ok()).toBe(true);
    const { id } = await created.json();

    await page.goto(`/search?orderBy=name&q=thing&tag=${id}`);
    await page.getByRole("button", { name: "Clear all", exact: true }).tap();
    release();

    await expect(page).not.toHaveURL(/[?&](q|tag)=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
    await page.waitForTimeout(1_000);
    await expect(page).not.toHaveURL(/[?&](q|tag)=/);
  });

  test("filters that could not be restored stay in the URL", async ({ page }) => {
    await page.route(
      url => url.pathname.endsWith("/api/v1/tags"),
      route => route.fulfill({ status: 500, json: { error: "unavailable" } })
    );
    await page.goto("/search?orderBy=name&archived=true&q=thing&tag=00000000-0000-0000-0000-000000000000");
    await expect(page.getByText("Failed to search items").first()).toBeVisible();

    // Removing another filter must not search without the one still missing.
    await page.getByRole("button", { name: /^Remove filter .*thing/ }).tap();
    await page.waitForTimeout(1_500);
    await expect(page).toHaveURL(/[?&]tag=/);

    await page.getByRole("button", { name: "Clear all", exact: true }).tap();
    await expect(page).not.toHaveURL(/[?&](q|tag)=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
  });

  test("a failed store the URL does not filter by leaves search working", async ({ page }) => {
    await page.route(
      url => url.pathname.endsWith("/api/v1/tags"),
      route => route.fulfill({ status: 500, json: { error: "unavailable" } })
    );
    await page.goto("/search?orderBy=name&q=m-thing");
    await expect(names(page).first()).toHaveText("m-thing 10");
  });

  test("header search and browser history restore the complete filter state", async ({ page }) => {
    await page.goto("/search?orderBy=name&archived=true&fieldSelector=true&fields=Shelf%3Dtop");
    await expect(names(page)).toHaveText(["m-thing 10"]);
    const chip = page.getByRole("button", { name: "Remove filter Shelf: top" });
    await expect(chip).toBeVisible();

    await searchFromHome(page, "a-thing");
    await expect(page).toHaveURL(/q=a-thing/);
    await expect(page).not.toHaveURL(/[?&](archived|fields|fieldSelector|page)=/);
    await expect(chip).toBeHidden();
    await expect(names(page)).toHaveCount(10);

    await page.goBack();
    await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
    await page.goBack();
    await expect(chip).toBeVisible();
    await expect(names(page)).toHaveText(["m-thing 10"]);
    await page.goForward();
    await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
    await page.goForward();
    await expect(chip).toBeHidden();
    await expect(names(page)).toHaveCount(10);
  });

  test("header search resets page but browser back restores it", async ({ page }) => {
    await page.goto("/search?orderBy=name&page=2");
    await expect(names(page).first()).toBeVisible();
    const first = await names(page).first().textContent();
    await searchFromHome(page, "z-thing");
    await expect(page).toHaveURL(/q=z-thing/);
    await expect(page).not.toHaveURL(/[?&]page=/);
    await expect(names(page)).toHaveCount(10);
    await page.goBack();
    await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/[?&]page=2(&|$)/);
    await expect(names(page).first()).toHaveText(first!);
  });

  test("an item's back link returns to the same place in the list", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    const last = page.getByRole("link", { name: "a-thing 19" }).first();
    await last.scrollIntoViewIfNeeded();
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(300);
    const before = await page.evaluate(() => window.scrollY);
    await last.tap();
    await expect(page.getByRole("heading", { name: "a-thing 19", level: 1 })).toBeVisible();
    await page.getByRole("link", { name: "Back to Search", exact: true }).tap();
    await expect(last).toBeInViewport();
    await expect.poll(async () => Math.abs((await page.evaluate(() => window.scrollY)) - before)).toBeLessThan(50);

    // A new visit to the same address starts at the top.
    const tabs = page.getByRole("navigation", { name: "Quick navigation" });
    await tabs.getByRole("link", { name: "Home", exact: true }).tap();
    await tabs.getByRole("link", { name: "Search", exact: true }).tap();
    await expect(names(page).first()).toBeVisible();
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(0);
  });

  test("the way back holds its place where the page scrolls before its results are in", async ({ page }) => {
    await page.setViewportSize({ width: 640, height: 320 });
    // Slow enough for the router to have scrolled as far as the loading page goes.
    let slow = false;
    await page.route(
      url => url.pathname === "/api/v1/entities",
      async route => {
        if (slow) await new Promise(resolve => setTimeout(resolve, 1_500));
        await route.continue().catch(() => undefined);
      }
    );
    await page.goto("/search?orderBy=name");
    const last = page.getByRole("link", { name: "a-thing 19" }).first();
    const open = async () => {
      await last.scrollIntoViewIfNeeded();
      const before = await page.evaluate(() => window.scrollY);
      await last.tap();
      await expect(page.getByRole("heading", { name: "a-thing 19", level: 1 })).toBeVisible();
      await page.getByRole("link", { name: "Back to Search", exact: true }).tap();
      return before;
    };
    slow = true;
    const before = await open();
    expect(before).toBeGreaterThan(300);
    await expect.poll(async () => Math.abs((await page.evaluate(() => window.scrollY)) - before)).toBeLessThan(50);
    await expect(last).toBeInViewport();

    // Someone who has started to scroll or type is left where they are.
    await open();
    await page.waitForTimeout(300);
    await page.keyboard.press("Home");
    await expect(names(page).first()).toBeVisible();
    await page.waitForTimeout(500);
    expect(await page.evaluate(() => window.scrollY)).toBeLessThan(before - 50);
  });

  test("field filters and their chips stay in step", async ({ page }) => {
    await page.goto("/search?orderBy=name&fieldSelector=true&fields=Shelf%3Dtop");
    const chip = page.getByRole("button", { name: "Remove filter Shelf: top" });
    await expect(chip).toBeVisible();
    await expect(names(page)).toHaveText(["m-thing 10"]);

    // Deleting the row in the field editor, not the chip.
    await page.getByRole("button", { name: "Remove filter Shelf", exact: true }).tap();
    await expect(chip).toBeHidden();
    await expect(names(page)).toHaveCount(12);
    await expect(page).not.toHaveURL(/fields=/);

    // Choosing the criteria again applies them.
    await page.locator("#main-content").getByRole("button", { name: "Add", exact: true }).tap();
    await page.getByRole("combobox", { name: "Field", exact: true }).tap();
    await page.getByRole("option", { name: "Shelf" }).tap();
    await page.getByRole("combobox", { name: "Field value" }).tap();
    await page.getByRole("option", { name: "top" }).tap();
    await expect(chip).toBeVisible();
    await expect(names(page)).toHaveText(["m-thing 10"]);
  });
});
