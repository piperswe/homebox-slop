import { expect, test, type Locator, type Page, type Route } from "../playwright";
import { pickMiddleOfMonth } from "./form-controls";
import { collectionTabs, navigationGroups, settingsSections } from "../../lib/navigation";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block", viewport: { width: 1440, height: 900 } });
test.describe.configure({ timeout: 60_000 });

const longUser = "Alexandria Montgomery-Fitzgerald of the Northern Workshop";
const longCollection = "Montgomery-Fitzgerald Household and Workshop Inventory";
const missing = "0f95dfcf-66ef-42d1-acd8-80027ae50967";

interface Session {
  token: string;
  attachmentToken: string;
}

async function register(page: Page, name: string): Promise<Session> {
  const email = `navigation-${crypto.randomUUID()}@example.com`;
  const password = "Navigation fixture password";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", { data: { name, email, password } });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 50_000 });
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  return login.json();
}

async function send(page: Page, session: Session, method: "GET" | "POST" | "PUT", path: string, data?: object) {
  const response = await page.request.fetch(`/api/v1${path}`, {
    method,
    data,
    headers: { Authorization: session.token },
  });
  expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBeTruthy();
  return response.json();
}

async function setFeatures(page: Page, session: Session, on: boolean) {
  const { currency } = await send(page, session, "GET", "/groups");
  await send(page, session, "PUT", "/groups", {
    name: longCollection,
    currency,
    garage: { enabled: on },
    cablesEnabled: on,
  });
}

async function seed(page: Page) {
  const session = await register(page, longUser);
  await setFeatures(page, session, true);
  const types: { id: string; isLocation: boolean }[] = await send(page, session, "GET", "/entity-types");
  const type = (isLocation: boolean) => types.find(entry => entry.isLocation === isLocation)!.id;
  const entity = async (name: string, isLocation = false) =>
    (await send(page, session, "POST", "/entities", { name, quantity: 1, entityTypeId: type(isLocation) }))
      .id as string;
  const ids = {
    item: await entity("Cordless drill"),
    vehicle: await entity("Delivery van"),
    location: await entity("Tool cupboard", true),
    tag: (await send(page, session, "POST", "/tags", { name: "Workshop" })).id as string,
    template: (await send(page, session, "POST", "/templates", { name: "Power tool", defaultQuantity: 1 }))
      .id as string,
  };
  await send(page, session, "PUT", `/entities/${ids.vehicle}/vehicle`, {
    kind: "automobile",
    requestKey: "navigation",
  });
  return { session, ...ids };
}

// One account per worker: the tests here leave its records alone.
let fixture: Promise<Awaited<ReturnType<typeof seed>>> | undefined;
async function signIn(page: Page) {
  const seeded = await (fixture ??= seed(page));
  await setSessionCookies(page, seeded.session);
  return seeded;
}

const sidebar = (page: Page) => page.getByRole("navigation", { name: "Main navigation" });
const appHeader = (page: Page) => page.locator("header[data-no-pull-refresh]");
// The element assistive technology reads is not visible itself, so roles do not find it.
const tooltip = (page: Page) => page.locator("[role=tooltip]");
/** Reka keeps other tooltips closed while the pointer goes straight from one trigger to the next. */
async function hover(page: Page, target: Locator) {
  await page.mouse.move(800, 700);
  await expect(tooltip(page)).toHaveCount(0);
  await target.hover();
}
const title = (page: Page, name: string) => page.getByRole("heading", { level: 1, name, exact: true });
const destinations = [...navigationGroups.flatMap(group => group.sections), ...settingsSections].map(({ to }) => to);

async function fillMaintenance(page: Page, item: string, name: string) {
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Entry name").fill(name);
  const save = dialog.getByRole("button", { name: "Add", exact: true });
  await expect(save).toBeDisabled();
  await dialog.getByRole("combobox", { name: "Item" }).click();
  await page.getByRole("option", { name: item }).click();
  await pickMiddleOfMonth(dialog.getByRole("textbox", { name: "Scheduled date", exact: true }));
  await save.click();
}

/** What the collection picker leaves behind for a page that is not loaded again. */
async function switchCollection(page: Page, collection: string) {
  await page.evaluate(value => {
    const key = "homebox/active-collection";
    const oldValue = sessionStorage.getItem(key);
    sessionStorage.setItem(key, value);
    window.dispatchEvent(new StorageEvent("storage", { key, oldValue, newValue: value, storageArea: sessionStorage }));
  }, collection);
}

const activeCollection = (page: Page) => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"));

/**
 * Waits until the collection is known for good. The first settings answer in a new browser
 * says whose preferences these are, and drops a collection chosen before that.
 */
async function collectionSettled(page: Page, collection: string) {
  await expect
    .poll(async () => {
      const owner = await page.evaluate(() => localStorage.getItem("homebox/preferences/owner"));
      return owner ? activeCollection(page) : null;
    })
    .toBe(collection);
}

async function pullToRefresh(page: Page) {
  await page
    .locator("main")
    .first()
    .evaluate(main => {
      window.scrollTo({ top: 0, behavior: "instant" });
      for (const [type, y] of [
        ["touchstart", 300],
        ["touchmove", 500],
        ["touchend", 500],
      ] as const) {
        const event = new Event(type, { bubbles: true });
        Object.defineProperty(event, "touches", { value: [{ clientX: 195, clientY: y }] });
        main.dispatchEvent(event);
      }
    });
}

async function currentEntries(page: Page) {
  return sidebar(page)
    .locator("[aria-current]")
    .evaluateAll(links => links.map(link => link.textContent!.trim()));
}

const refuse = (status: number) => (route: Route) =>
  route.fulfill({ status, json: { error: "Fixture failure" } }).catch(() => undefined);

/** An owner of two collections, with the first one selected. */
async function twoCollections(page: Page) {
  const session = await register(page, "Switcher");
  await setSessionCookies(page, session);
  const first = (await send(page, session, "GET", "/groups")).id as string;
  const second = (await send(page, session, "POST", "/groups", { name: "Second collection" })).id as string;
  return { session, first, second };
}

/** What the service worker answers from its copy when the server takes too long. */
async function keptCopy(route: Route) {
  if (route.request().headers()["x-hb-network-only"]) return route.abort("failed").catch(() => undefined);
  const response = await route.fetch();
  await route.fulfill({ response, headers: { ...response.headers(), "x-hb-cache": "hit" } }).catch(() => undefined);
}

test.describe("sidebar", () => {
  test("every entry fits at 1440x900 with both optional features on", async ({ page }) => {
    await signIn(page);
    await page.goto("/home");
    await expect(sidebar(page).getByRole("link", { name: "Cable library", exact: true })).toBeVisible();
    await expect(sidebar(page).getByRole("link", { name: "Garage", exact: true })).toBeVisible();
    const nav = await sidebar(page).evaluate(element => [element.scrollHeight, element.clientHeight]);
    expect(nav[0]).toBeLessThanOrEqual(nav[1]!);
    for (const to of destinations) await expect(sidebar(page).locator(`a[href="${to}"]`)).toBeInViewport({ ratio: 1 });
    await expect(page.getByTestId("logout-button")).toBeInViewport({ ratio: 1 });
    // Each destination has one entry.
    const links = await sidebar(page)
      .locator("a")
      .evaluateAll(all => all.map(link => link.getAttribute("href")));
    expect(new Set(links).size).toBe(links.length);
  });

  test("the Collection submenu lists the tabs the page has", async ({ page }) => {
    await signIn(page);
    await page.goto("/collection/attachment-categories");
    await sidebar(page)
      .getByRole("button", { name: /Collection/ })
      .last()
      .click();
    const names = (scope: string) =>
      page.locator(`${scope} a[href^="/collection/"]`).evaluateAll(all => all.map(link => link.getAttribute("href")));
    await expect
      .poll(async () => new Set(await names("nav[aria-label='Main navigation']")))
      .toEqual(new Set(collectionTabs.map(tab => tab.to)));
    expect(new Set(await names("#main-content nav"))).toEqual(new Set(collectionTabs.map(tab => tab.to)));
    expect(await currentEntries(page)).toEqual(["Collection", "Attachment categories"]);
  });

  test("a record's page highlights the section it belongs to", async ({ page }) => {
    const ids = await signIn(page);
    for (const [path, entry, current] of [
      ["/home", "Home", "page"],
      [`/item/${ids.item}`, "Search", "true"],
      [`/item/${ids.item}/edit`, "Search", "true"],
      [`/item/${ids.vehicle}`, "Garage", "true"],
      [`/location/${ids.location}`, "Locations", "true"],
      [`/location/${ids.location}/edit`, "Locations", "true"],
      [`/tag/${ids.tag}`, "Tags", "true"],
      [`/template/${ids.template}`, "Templates", "true"],
      ["/label-templates/queue", "Label templates", "true"],
      ["/reports/label-generator", "Label templates", "true"],
      ["/collection/invites", "Collection", "true"],
      ["/diagnostics", undefined, undefined],
    ] as const) {
      await page.goto(path);
      if (!entry) {
        await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
        await expect(sidebar(page).locator("[aria-current]")).toHaveCount(0);
        continue;
      }
      await expect.poll(() => currentEntries(page), path).toEqual([entry]);
      await expect(sidebar(page).locator("[aria-current]"), path).toHaveAttribute("aria-current", current);
    }
  });

  test("long names stay on one line and can be read in full", async ({ page }) => {
    await signIn(page);
    await page.goto("/home");
    const greeting = page.getByTestId("sidebar-greeting");
    await expect(greeting).toHaveText(`Welcome, ${longUser}`);
    expect((await greeting.boundingBox())!.height).toBeLessThan(24);
    const picker = page.getByRole("combobox", { name: "Select collection", exact: true });
    await expect(picker).toHaveAccessibleDescription(longCollection);
    expect((await picker.boundingBox())!.height).toBeLessThan(40);
    const nav = await sidebar(page).evaluate(element => [element.scrollWidth, element.clientWidth]);
    expect(nav[0]).toBeLessThanOrEqual(nav[1]!);

    await hover(page, greeting);
    await expect(tooltip(page)).toContainText(longUser);
    await hover(page, picker);
    await expect(tooltip(page)).toContainText(longCollection);

    // The list opens under its button, also with a tooltip around that button.
    const below = (await picker.boundingBox())!.y;
    await picker.click();
    const option = page.getByRole("option", { name: longCollection });
    await expect(option).toBeInViewport({ ratio: 1 });
    await expect(tooltip(page)).toHaveCount(0);
    expect((await option.boundingBox())!.y).toBeGreaterThan(below);
  });

  test("the collapsed sidebar names its icons and does not single out Sign out", async ({ page }) => {
    await signIn(page);
    await page
      .context()
      .addCookies([{ name: "sidebar:state", value: "false", url: new URL(test.info().project.use.baseURL!).origin }]);
    await page.goto("/home");
    const signOut = page.getByTestId("logout-button");
    const profile = sidebar(page).locator('a[href="/profile"]');
    await expect(signOut).toBeVisible();
    expect((await signOut.boundingBox())!.width).toBeLessThan(48);
    const colors = (element: typeof signOut) =>
      element.evaluate(node => [getComputedStyle(node).backgroundColor, getComputedStyle(node).color]);
    expect(await colors(signOut)).toEqual(await colors(profile));
    // The optional entries move the ones below them when they arrive.
    await expect(sidebar(page).locator('a[href="/garage"]')).toBeVisible();
    await expect(sidebar(page).locator('a[href="/cables"]')).toBeVisible();
    await hover(page, signOut);
    await expect(tooltip(page)).toContainText("Sign out");
    await hover(page, sidebar(page).locator('a[href="/insurance"]'));
    await expect(tooltip(page)).toContainText("Insurance");
    await hover(page, page.getByRole("combobox", { name: "Select collection", exact: true }));
    await expect(tooltip(page)).toContainText(longCollection);
  });

  test("a tooltip opened before the collection is known names it once it is", async ({ page }) => {
    await signIn(page);
    const release = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups/all", async route => {
      await release.promise;
      await route.continue().catch(() => undefined);
    });
    await page.goto("/home");
    await hover(page, page.getByRole("combobox", { name: "Select collection", exact: true }));
    await expect(tooltip(page)).toHaveText("Select collection");
    release.resolve();
    await expect(tooltip(page)).toHaveText(longCollection);
  });
});

test.describe("phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  test("the More menu reaches every destination", async ({ page }) => {
    await signIn(page);
    await page.goto("/home");
    const more = page.getByRole("navigation", { name: "Quick navigation" }).getByRole("button", { name: "More" });
    for (const to of destinations) {
      await more.click();
      const link = page.getByRole("dialog").locator(`a[href="${to}"]`);
      await expect(link).toBeVisible();
      // Opening the menu shows no tooltip over it, although it focuses a control.
      await expect(tooltip(page)).toHaveCount(0);
      expect((await link.boundingBox())!.height).toBeGreaterThanOrEqual(44);
      await link.click();
      await expect(page).toHaveURL(new RegExp(`${to}([?#]|$)`));
      await expect(page.getByRole("dialog")).toHaveCount(0);
    }
  });

  test("Quick Add stays within reach while the server is not", async ({ page }) => {
    await page.addInitScript(() =>
      localStorage.setItem("homebox/preferences/location", JSON.stringify({ mobileCenterAction: "scan" }))
    );
    await page.route("**/api/v1/users/self/settings", route => route.fulfill({ json: { item: {} } }));
    await signIn(page);
    await page.goto("/home");
    await expect(title(page, "Home")).toBeVisible();
    const more = page.getByRole("navigation", { name: "Quick navigation" }).getByRole("button", { name: "More" });
    const quickAdd = page.getByRole("dialog").getByRole("link", { name: "Quick add", exact: true });
    await more.click();
    await expect(page.getByRole("dialog").getByRole("link", { name: "Box finder" })).toBeVisible();
    // The Create menu offers it; that menu is what is unavailable while offline.
    await expect(quickAdd).toHaveCount(0);
    // An answer still on its way would show that the server can be reached.
    await page.waitForLoadState("networkidle");
    await page.route("**/api/**", route => route.abort("failed"));
    await page.evaluate(() => window.dispatchEvent(new Event("offline")));
    await expect(quickAdd).toBeVisible({ timeout: 20_000 });
    await quickAdd.click();
    await expect(page).toHaveURL(/\/quick-add$/);
  });

  for (const width of [390, 320]) {
    test(`the header is one row at ${width}px and keeps search and scan`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await signIn(page);
      await page.goto("/home");
      const header = appHeader(page);
      const fits = async () => {
        expect((await header.boundingBox())!.height).toBeLessThanOrEqual(56);
        const [scroll, client] = await header.evaluate(node => [node.scrollWidth, node.clientWidth]);
        expect(scroll).toBeLessThanOrEqual(client!);
        for (const button of await header.getByRole("button").all()) await expect(button).toBeInViewport({ ratio: 1 });
      };
      await fits();
      await expect(header.getByRole("searchbox")).toBeHidden();
      await expect(header.getByRole("button", { name: "Scanner" })).toBeVisible();

      const open = header.getByRole("button", { name: "Search", exact: true });
      await open.click();
      const box = header.getByRole("searchbox", { name: "Search" });
      await expect(box).toBeFocused();
      await fits();
      expect((await box.boundingBox())!.width).toBeGreaterThan(100);
      await page.keyboard.press("Escape");
      await expect(box).toBeHidden();
      await expect(open).toBeFocused();
      await open.click();
      await box.fill("drill");
      await box.press("Enter");
      await expect(page).toHaveURL(/\/search\?.*q=drill/);
      await expect(page.locator("[data-list-row] h2")).toHaveText(["Cordless drill"]);
      await fits();
    });
  }

  test("the installed app's history buttons fit beside search and scan", async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await page.addInitScript(() => {
      const matchMedia = window.matchMedia.bind(window);
      window.matchMedia = query => {
        const result = matchMedia(query);
        if (query === "(display-mode: standalone)") Object.defineProperty(result, "matches", { value: true });
        return result;
      };
    });
    await signIn(page);
    await page.goto("/home");
    const header = appHeader(page);
    for (const name of ["Go back", "Go forward", "Search", "Scanner"])
      await expect(header.getByRole("button", { name, exact: true })).toBeInViewport({ ratio: 1 });
    expect((await header.boundingBox())!.height).toBeLessThanOrEqual(56);
    const [scroll, client] = await header.evaluate(node => [node.scrollWidth, node.clientWidth]);
    expect(scroll).toBeLessThanOrEqual(client!);
  });
});

test("the Search page has one search box, and the header offers one elsewhere", async ({ page }) => {
  await signIn(page);
  await page.goto("/home");
  const header = appHeader(page).getByRole("searchbox", { name: "Search" });
  await header.fill("van");
  await header.press("Enter");
  await expect(page.locator("main").getByRole("searchbox", { name: "Search", exact: true })).toHaveValue("van");
  await expect(header).toHaveCount(0);
  await expect(appHeader(page).getByRole("button", { name: "Scanner" })).toBeVisible();

  // Also at the address with a slash at the end, and on the way back to it.
  await page.goto("/Search/?q=drill");
  const results = page.locator("[data-list-row] h2");
  await expect(results).toHaveText(["Cordless drill"]);
  await expect(header).toHaveCount(0);
  await expect(sidebar(page).locator("[aria-current]")).toHaveAttribute("aria-current", "page");
  await results.first().click();
  await expect(title(page, "Cordless drill")).toBeVisible();
  await page.getByRole("link", { name: "Back to Search", exact: true }).click();
  await expect(results).toHaveText(["Cordless drill"]);
  await expect(page).toHaveURL(/q=drill/);
});

for (const width of [1440, 390]) {
  test(`every page's heading has the same place and size at ${width}px`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width, height: 900 });
    const ids = await signIn(page);
    // Next to the photo or icon of a record its heading is further right.
    const pages: [string, boolean][] = [
      ...destinations.filter(to => to !== "/box-finder").map((to): [string, boolean] => [to, false]),
      ["/quick-add", false],
      ["/attachment-search", false],
      ["/label-templates/queue", false],
      ["/label-templates/batch", false],
      ["/reports/label-generator", false],
      ["/reports/search-index", false],
      [`/item/${missing}`, false],
      ["/no/such/page", false],
      ["/box-finder", true],
      [`/item/${ids.item}`, true],
      [`/location/${ids.location}`, true],
      [`/tag/${ids.tag}`, true],
      [`/template/${ids.template}`, true],
    ];
    const seen: Record<string, unknown> = {};
    for (const [path, offset] of pages) {
      await page.goto(path);
      const heading = page.locator("main [data-page-header] h1");
      await expect(heading, path).toBeVisible();
      await expect(page.getByRole("heading", { level: 1 }), path).toHaveCount(1);
      const { x } = (await heading.boundingBox())!;
      const style = await heading.evaluate(node => {
        const { fontSize, fontWeight } = getComputedStyle(node);
        return `${fontSize} ${fontWeight}`;
      });
      seen[path] = offset ? style : `${style} at ${Math.round(x)}`;
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth
      );
      expect(overflow, path).toBeLessThanOrEqual(0);
    }
    const expected = (offset: boolean) => (offset ? "24px 600" : seen["/home"]);
    expect(seen).toEqual(Object.fromEntries(pages.map(([path, offset]) => [path, expected(offset)])));
    expect(seen["/home"]).toMatch(/^24px 600 at /);
  });
}

test.describe("back links", () => {
  test("lead to the record's list, and return to where the visitor was in it", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 500 });
    const ids = await signIn(page);
    for (const [path, name, to] of [
      [`/item/${ids.item}`, "Back to Search", "/search"],
      [`/item/${ids.item}/edit`, "Back to Cordless drill", `/item/${ids.item}`],
      [`/item/${ids.vehicle}`, "Back to Garage", "/garage"],
      [`/location/${ids.location}`, "Back to Locations", "/locations"],
      [`/location/${ids.location}/edit`, "Back to Tool cupboard", `/location/${ids.location}`],
      [`/tag/${ids.tag}`, "Back to Tags", "/tags"],
      [`/template/${ids.template}`, "Back to Templates", "/templates"],
      ["/label-templates/queue", "Back to Label templates", "/label-templates"],
      [`/box-finder?item=${ids.item}`, "Back to Item", `/item/${ids.item}`],
    ] as const) {
      await page.goto(path);
      await expect(page.getByRole("link", { name, exact: true }), path).toHaveAttribute("href", to);
      await expect(page.locator("[data-back-link]"), path).toHaveCount(1);
    }

    await page.goto("/search?orderBy=name&archived=true&q=drill");
    await page.getByRole("link", { name: "Cordless drill" }).first().click();
    await expect(title(page, "Cordless drill")).toBeVisible();
    await page.getByRole("link", { name: "Back to Search", exact: true }).click();
    await expect(page).toHaveURL(/\/search\?.*archived=true/);
    await expect(page).toHaveURL(/q=drill/);
    // It went back rather than on.
    await page.goForward();
    await expect(title(page, "Cordless drill")).toBeVisible();
  });
});

test.describe("missing records", () => {
  test("say so inside the app and lead back to the list", async ({ page }) => {
    await signIn(page);
    for (const [path, heading, to] of [
      [`/item/${missing}`, "Item not found", "/search"],
      ["/item/not-an-id", "Item not found", "/search"],
      [`/item/${missing}/edit`, "Item not found", "/search"],
      [`/location/${missing}`, "Location not found", "/locations"],
      [`/location/${missing}/edit`, "Location not found", "/locations"],
      [`/tag/${missing}`, "Tag not found", "/tags"],
      [`/template/${missing}`, "Template not found", "/templates"],
      [`/label-templates/${missing}/edit`, "Label template not found", "/label-templates"],
      ["/assets/999-999", "No item has this asset ID", "/search"],
      ["/assets/not-a-number", "No item has this asset ID", "/search"],
      // What a link made from a missing value looks like: no request can be made for these.
      ["/item/undefined", "Item not found", "/search"],
      ["/item/undefined/edit", "Item not found", "/search"],
      ["/garage/undefined", "Item not found", "/search"],
      ["/location/undefined", "Location not found", "/locations"],
      ["/location/null/edit", "Location not found", "/locations"],
      ["/tag/undefined", "Tag not found", "/tags"],
      ["/template/null", "Template not found", "/templates"],
      ["/label-templates/undefined/edit", "Label template not found", "/label-templates"],
      ["/assets/undefined", "No item has this asset ID", "/search"],
    ] as const) {
      await page.goto(path);
      await expect(title(page, heading), path).toBeVisible();
      await expect(page).toHaveURL(new RegExp(path));
      const state = page.locator("[data-not-found]");
      await expect(state.getByRole("link", { name: /^Go to / }), path).toHaveAttribute("href", to);
      await expect(state.getByRole("link", { name: "Return home" }), path).toHaveAttribute("href", "/home");
      await expect(page.getByRole("button", { name: "Try again" }), path).toHaveCount(0);
      await expect(sidebar(page), path).toBeVisible();
    }
    await page.goto(`/tag/${missing}`);
    await page.getByRole("link", { name: "Go to Tags", exact: true }).click();
    await expect(title(page, "Tags")).toBeVisible();
  });

  test("an ID written in capitals or without hyphens finds its record", async ({ page }) => {
    const ids = await signIn(page);
    for (const [path, id, name] of [
      ["/template/", ids.template, "Power tool"],
      ["/tag/", ids.tag, "Workshop"],
      ["/location/", ids.location, "Tool cupboard"],
    ] as const) {
      for (const spelling of [id.toUpperCase(), id.replaceAll("-", "")]) {
        await page.goto(path + spelling);
        await expect(title(page, name), path + spelling).toBeVisible();
      }
    }
  });

  test("a new item starts out in the place or with the tag of the page, however its ID is written", async ({
    page,
  }) => {
    const ids = await signIn(page);
    const dialog = page.getByRole("dialog");
    const create = async (path: string, name: string) => {
      await page.goto(path);
      await expect(title(page, name)).toBeVisible();
      await page.getByRole("button", { name: "Add", exact: true }).first().click();
      await page.getByRole("menuitem", { name: /^Item/ }).first().click();
    };
    for (const spelled of [(id: string) => id.toUpperCase(), (id: string) => id.replaceAll("-", "")]) {
      await create(`/location/${spelled(ids.location)}`, "Tool cupboard");
      await expect(dialog.getByRole("combobox", { name: "Parent location" })).toHaveText("Tool cupboard");
      await create(`/tag/${spelled(ids.tag)}`, "Workshop");
      await expect(dialog.getByText("Workshop", { exact: true })).toBeVisible();
    }
  });

  test("a search for the address of a location does not count as its page", async ({ page }) => {
    const session = await register(page, "Owner");
    await setSessionCookies(page, session);
    const types: { id: string; isLocation: boolean }[] = await send(page, session, "GET", "/entity-types");
    const cellar = await send(page, session, "POST", "/entities", {
      name: "Cellar",
      quantity: 1,
      entityTypeId: types.find(type => type.isLocation)!.id,
    });
    const template = await send(page, session, "POST", "/templates", {
      name: "Bottle",
      defaultQuantity: 1,
      defaultLocationId: cellar.id,
    });
    await page.goto("/search?q=/location/shelf");
    await page.evaluate(id => localStorage.setItem("homebox:lastUsedTemplate", id), template.id);
    await page.getByRole("button", { name: "Add", exact: true }).first().click();
    await page.getByRole("menuitem", { name: /^Item/ }).first().click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
    await expect(dialog.getByRole("combobox", { name: "Parent location" })).toHaveText("Cellar");
  });

  test("an item the server refuses is missing, also when only its saved copy was asked for", async ({ page }) => {
    const ids = await signIn(page);
    await page.goto("/search?q=drill");
    const item = page.locator("[data-list-row] h2").getByText("Cordless drill");
    await expect(item).toBeVisible();
    // Out of reach, but for the request for the copy kept for offline use.
    await page.route("**/api/**", route => route.abort("failed"));
    await page.evaluate(() => window.dispatchEvent(new Event("offline")));
    await expect(page.getByTestId("offline-banner")).toBeVisible();
    await page.route(url => url.pathname === `/api/v1/entities/${ids.item}`, refuse(404));
    await item.click();
    await expect(title(page, "Item not found")).toBeVisible();
    await expect(page.getByRole("button", { name: "Try again" })).toHaveCount(0);
  });

  test("an address the app does not have keeps the app around it", async ({ page }) => {
    await signIn(page);
    await page.goto("/no/such/page");
    await expect(title(page, "Page not found")).toBeVisible();
    await expect(page.getByRole("button", { name: "Try again" })).toHaveCount(0);
    await expect(sidebar(page).locator("[aria-current]")).toHaveCount(0);
    await page.locator("[data-not-found]").getByRole("link", { name: "Return home" }).click();
    await expect(page).toHaveURL(/\/home$/);
  });

  test("are told apart from a record that could not be loaded, which can be tried again", async ({ page }) => {
    const ids = await signIn(page);
    for (const [path, api, record, heading] of [
      [`/item/${ids.item}`, `/entities/${ids.item}`, "item", "Cordless drill"],
      [`/item/${ids.item}/edit`, `/entities/${ids.item}`, "item", undefined],
      [`/location/${ids.location}`, `/entities/${ids.location}`, "location", "Tool cupboard"],
      [`/location/${ids.location}/edit`, `/entities/${ids.location}`, "location", undefined],
      [`/tag/${ids.tag}`, `/tags/${ids.tag}`, "tag", "Workshop"],
      [`/template/${ids.template}`, `/templates/${ids.template}`, "template", "Power tool"],
    ] as const) {
      const failing = (url: URL) => url.pathname.startsWith(`/api/v1${api}`);
      for (const status of [500, 403]) {
        await page.route(failing, refuse(status));
        await page.goto(path);
        const alert = page.getByRole("alert").filter({ hasText: `Failed to load ${record}` });
        await expect(alert, `${status} ${path}`).toBeVisible();
        await expect(page.locator("[data-not-found]"), path).toHaveCount(0);
        await page.unroute(failing);
        await alert.getByRole("button", { name: "Try again" }).click();
        await expect(alert, path).toHaveCount(0);
        if (heading) await expect(title(page, heading), path).toBeVisible();
        else await expect(page.locator("main form, main input").first(), path).toBeVisible();
      }
    }
  });
});

/** A tag and a location with an item in them. */
async function keeper(page: Page) {
  const session = await register(page, "Keeper");
  await setSessionCookies(page, session);
  const types: { id: string; isLocation: boolean }[] = await send(page, session, "GET", "/entity-types");
  const type = (isLocation: boolean) => types.find(entry => entry.isLocation === isLocation)!.id;
  const tag = await send(page, session, "POST", "/tags", { name: "Workshop" });
  const location = await send(page, session, "POST", "/entities", {
    name: "Tool cupboard",
    quantity: 1,
    entityTypeId: type(true),
  });
  await send(page, session, "POST", "/entities", {
    name: "Cordless drill",
    quantity: 1,
    entityTypeId: type(false),
    parentId: location.id,
    tagIds: [tag.id],
  });
  return [
    [`/tag/${tag.id}`, "tag", "Workshop"],
    [`/location/${location.id}`, "location", "Tool cupboard"],
  ] as const;
}

test("trying a tag or location again also brings back what is in it", async ({ page }) => {
  for (const [path, record, name] of await keeper(page)) {
    const outage = (url: URL) => /^\/api\/v1\/(entities|tags)(\/|$)/.test(url.pathname);
    await page.route(outage, refuse(500));
    await page.goto(path);
    await expect.poll(() => activeCollection(page)).toBeTruthy();
    const alert = page.getByRole("alert").filter({ hasText: `Failed to load ${record}` });
    await expect(alert).toBeVisible();
    await page.unroute(outage);
    await alert.getByRole("button", { name: "Try again" }).click();
    await expect(title(page, name)).toBeVisible();
    const main = page.getByRole("main");
    await expect(main.getByText("Cordless drill").first(), record).toBeVisible();
    await expect(main.getByRole("alert")).toHaveCount(0);
  }
});

test("contents that fail late do not replace the ones that trying again brought", async ({ page }) => {
  for (const [path, record, name] of await keeper(page)) {
    const detail = (url: URL) => new RegExp(`^/api/v1/(entities|tags)/${path.split("/").pop()}$`).test(url.pathname);
    const contents = (url: URL) =>
      url.pathname === "/api/v1/entities" && (url.searchParams.has("tags") || url.searchParams.has("parentIds"));
    let failing = true;
    const held: (() => void)[] = [];
    await page.route(detail, route => (failing ? refuse(500)(route) : route.continue()));
    await page.route(contents, async route => {
      if (!failing) return route.continue();
      await new Promise<void>(resolve => held.push(resolve));
      await refuse(500)(route).catch(() => undefined);
    });
    await page.goto(path);
    const alert = page.getByRole("alert").filter({ hasText: `Failed to load ${record}` });
    await expect(alert).toBeVisible();
    await expect.poll(() => held.length).toBeGreaterThan(0);
    failing = false;
    await alert.getByRole("button", { name: "Try again" }).click();
    await expect(title(page, name)).toBeVisible();
    const item = page.getByRole("main").getByText("Cordless drill").first();
    await expect(item).toBeVisible();
    for (const release of held) release();
    await page.waitForTimeout(500);
    await expect(item).toBeVisible();
    await expect(page.getByText("Failed to load items")).toHaveCount(0);
    await page.unroute(detail);
    await page.unroute(contents);
  }
});

test("an item deleted before its editor has loaded leaves nothing of it on screen", async ({ page }) => {
  const ids = await signIn(page);
  const draft = (url: URL) => url.pathname.endsWith(`/entities/${ids.item}/detail-edit`);
  const main = page.getByRole("main");
  await page.route(draft, refuse(404));
  await page.goto(`/item/${ids.item}/edit`);
  await expect(title(page, "Item not found")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
  await expect(main).not.toContainText("Cordless drill");
  await expect(main.getByRole("tab")).toHaveCount(0);

  // A failure leaves the item, and the form comes back with its values.
  await page.unroute(draft);
  await page.route(draft, refuse(500));
  await page.goto(`/item/${ids.item}/edit`);
  const alert = main.getByRole("alert").filter({ hasText: "Failed to load item" });
  await expect(alert).toBeVisible();
  await expect(title(page, "Edit Cordless drill")).toBeVisible();
  await page.unroute(draft);
  await alert.getByRole("button", { name: "Try again" }).click();
  await expect(main.getByLabel(/^\W*Name/).first()).toHaveValue("Cordless drill");
});

test.describe("a record on screen that is loaded again", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
  for (const [kind, name, heading] of [
    ["item", "Cordless drill", "Item not found"],
    ["location", "Tool cupboard", "Location not found"],
    ["tag", "Workshop", "Tag not found"],
  ] as const) {
    test(`${kind}: stays through an outage and goes when it is deleted or refused`, async ({ page }) => {
      const ids = await signIn(page);
      const reads = (url: URL) =>
        url.pathname.startsWith(`/api/v1/${kind === "tag" ? "tags" : "entities"}/${ids[kind]}`);
      await page.goto(`/${kind}/${ids[kind]}`);
      await expect(title(page, name)).toBeVisible();
      const reload = async (answer: (route: Route) => unknown) => {
        await page.unroute(reads);
        // A pull is ignored while the one before it is still being answered.
        await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
        const asked = page.waitForRequest(request => reads(new URL(request.url())));
        await page.route(reads, answer);
        await pullToRefresh(page);
        await asked;
      };
      await reload(refuse(500));
      await page.waitForTimeout(500);
      await expect(title(page, name)).toBeVisible();

      await reload(refuse(403));
      const alert = page.getByRole("alert").filter({ hasText: `Failed to load ${kind}` });
      await expect(alert).toBeVisible();
      await expect(title(page, name)).toHaveCount(0);
      await page.unroute(reads);
      await alert.getByRole("button", { name: "Try again" }).click();
      await expect(title(page, name)).toBeVisible();

      await reload(refuse(404));
      await expect(title(page, heading)).toBeVisible();
      await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
    });
  }
});

test.describe("a pull that is overtaken by trying again", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
  const contents = (url: URL) =>
    url.pathname === "/api/v1/entities" && (url.searchParams.has("tags") || url.searchParams.has("parentIds"));

  test("does not put its older answer over the newer one", async ({ page }) => {
    for (const [path, record, name] of await keeper(page)) {
      const detail = (url: URL) => new RegExp(`^/api/v1/(entities|tags)/${path.split("/").pop()}$`).test(url.pathname);
      const alert = page.getByRole("alert").filter({ hasText: `Failed to load ${record}` });
      const pull = async () => {
        await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
        const asked = page.waitForRequest(request => detail(new URL(request.url())));
        await pullToRefresh(page);
        await asked;
      };
      await page.goto(path);
      await expect(title(page, name)).toBeVisible();
      await page.waitForLoadState("networkidle");
      await page.route(detail, refuse(403));
      await pull();
      await expect(alert).toBeVisible();

      // Pulled again, answered slowly, and deleted by the time of the newer request.
      await page.unroute(detail);
      const release = Promise.withResolvers<void>();
      const answered = Promise.withResolvers<void>();
      const held = Promise.withResolvers<void>();
      await page.route(detail, async route => {
        const response = await route.fetch();
        held.resolve();
        await release.promise;
        await route.fulfill({ response }).catch(() => undefined);
        answered.resolve();
      });
      await pull();
      await held.promise;
      // The newer route goes first.
      await page.route(detail, refuse(404));
      await alert.getByRole("button", { name: "Try again" }).click();
      const missing = title(page, `${record === "tag" ? "Tag" : "Location"} not found`);
      await expect(missing).toBeVisible();
      release.resolve();
      await answered.promise;
      await page.waitForTimeout(500);
      await expect(missing).toBeVisible();
      await expect(title(page, name)).toHaveCount(0);
      await page.unrouteAll({ behavior: "ignoreErrors" });
    }
  });

  test("does not hide contents that have been loaded since", async ({ page }) => {
    for (const [path, record, name] of await keeper(page)) {
      const detail = (url: URL) => new RegExp(`^/api/v1/(entities|tags)/${path.split("/").pop()}$`).test(url.pathname);
      await page.goto(path);
      await expect(title(page, name)).toBeVisible();
      await page.waitForLoadState("networkidle");
      const release = Promise.withResolvers<void>();
      const answered = Promise.withResolvers<void>();
      const held = Promise.withResolvers<void>();
      await page.route(detail, refuse(403));
      await page.route(contents, async route => {
        held.resolve();
        await release.promise;
        await refuse(500)(route);
        answered.resolve();
      });
      await pullToRefresh(page);
      await held.promise;
      const alert = page.getByRole("alert").filter({ hasText: `Failed to load ${record}` });
      await expect(alert).toBeVisible();
      await page.unroute(detail);
      await page.route(contents, route => route.continue());
      await alert.getByRole("button", { name: "Try again" }).click();
      await expect(title(page, name)).toBeVisible();
      const item = page.getByRole("main").getByText("Cordless drill").first();
      await expect(item).toBeVisible();
      release.resolve();
      await answered.promise;
      await page.waitForTimeout(500);
      await expect(item).toBeVisible();
      await page.unrouteAll({ behavior: "ignoreErrors" });
    }
  });
});

test.describe("a collection that changes under the page", () => {
  test("a template is asked for, shown and deleted only where it belongs", async ({ page }) => {
    const { session, first, second } = await twoCollections(page);
    const { id } = await send(page, session, "POST", "/templates", { name: "First's template", defaultQuantity: 1 });
    const asked: [string, string | undefined][] = [];
    let failing = true;
    let held: Promise<void> | undefined;
    await page.route(`**/api/v1/templates/${id}`, async route => {
      asked.push([route.request().method(), route.request().headers()["x-tenant"]]);
      if (failing) return refuse(500)(route);
      const response = await route.fetch();
      await held;
      await route.fulfill({ response }).catch(() => undefined);
    });
    await page.goto(`/template/${id}`);
    await collectionSettled(page, first);
    const alert = page.getByRole("alert").filter({ hasText: "Failed to load template" });
    await expect(alert).toBeVisible();

    // Another collection: it is asked for there, where it does not exist.
    failing = false;
    await switchCollection(page, second);
    await expect(title(page, "Template not found")).toBeVisible();
    expect(asked.at(-1)).toEqual(["GET", second]);

    // Back in its own, a confirmation from before the next switch deletes nothing.
    await switchCollection(page, first);
    await expect(title(page, "First's template")).toBeVisible();
    await page.getByRole("main").getByRole("button", { name: "More actions", exact: true }).click();
    await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
    const confirm = page.getByRole("alertdialog");
    await expect(confirm).toBeVisible();
    await switchCollection(page, second);
    await expect(page.getByText("First's template", { exact: true })).toHaveCount(0);
    const yes = confirm.getByRole("button", { name: /confirm|delete/i });
    if (await yes.isVisible()) await yes.click();
    await page.waitForTimeout(500);
    expect(asked.map(([method]) => method)).not.toContain("DELETE");

    // An answer that arrives after the switch is not shown either.
    const late = Promise.withResolvers<void>();
    held = late.promise;
    const before = asked.length;
    await switchCollection(page, first);
    await expect.poll(() => asked.length).toBeGreaterThan(before);
    held = undefined;
    await switchCollection(page, second);
    await expect(title(page, "Template not found")).toBeVisible();
    late.resolve();
    await page.waitForTimeout(500);
    await expect(title(page, "Template not found")).toBeVisible();
  });

  test("a template saved as the collection changes is not shown in the next one", async ({ page }) => {
    const { session, first, second } = await twoCollections(page);
    const { id } = await send(page, session, "POST", "/templates", { name: "First's template", defaultQuantity: 1 });
    const saving = Promise.withResolvers<string | undefined>();
    const release = Promise.withResolvers<void>();
    await page.route(`**/api/v1/templates/${id}`, async route => {
      if (route.request().method() !== "PUT") return route.continue();
      saving.resolve(route.request().headers()["x-tenant"]);
      const response = await route.fetch();
      await release.promise;
      await route.fulfill({ response }).catch(() => undefined);
    });
    await page.goto(`/template/${id}`);
    await expect(title(page, "First's template")).toBeVisible();
    await collectionSettled(page, first);
    await page.getByRole("main").getByRole("button", { name: "Edit", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Edit template" });
    await dialog.getByRole("textbox", { name: "Template name" }).fill("Renamed in the first");
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    expect(await saving.promise).toBe(first);
    await switchCollection(page, second);
    await expect(dialog).toHaveCount(0);
    await expect(title(page, "Template not found")).toBeVisible();
    release.resolve();
    await page.waitForTimeout(500);
    await expect(title(page, "Template not found")).toBeVisible();
    await switchCollection(page, first);
    await expect(title(page, "Renamed in the first")).toBeVisible();
  });

  test("a maintenance entry is looked up, created and listed in the collection on screen", async ({ page }) => {
    const { session, first, second } = await twoCollections(page);
    const types: { id: string; isLocation: boolean }[] = await send(page, session, "GET", "/entity-types");
    const entityTypeId = types.find(type => !type.isLocation)!.id;
    await send(page, session, "POST", "/entities", { name: "Boiler", quantity: 1, entityTypeId });
    await page.goto("/maintenance");
    await collectionSettled(page, first);
    const picker = page.getByRole("combobox", { name: "Select collection" });
    await expect(picker).toContainText("Switcher's Home");
    // Changed from outside, which the page does not follow until it is loaded again.
    await switchCollection(page, second);
    await expect(picker).toContainText("Switcher's Home");

    const tenants = new Set<string | undefined>();
    page.on("request", request => {
      const { pathname, searchParams } = new URL(request.url());
      if ((pathname === "/api/v1/entities" && searchParams.has("q")) || pathname.endsWith("/maintenance"))
        tenants.add(request.headers()["x-tenant"]);
    });
    await page.locator("[data-page-header]").getByRole("button", { name: "Add", exact: true }).click();
    await fillMaintenance(page, "Boiler", "Bleed the boiler");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.getByRole("main").getByText("Bleed the boiler")).toBeVisible();
    expect([...tenants]).toEqual([first]);
  });

  for (const kind of ["tag", "location"] as const) {
    test(`a ${kind}'s page can still be opened again from "Try again"`, async ({ page }) => {
      const { session, first, second } = await twoCollections(page);
      const types: { id: string; isLocation: boolean }[] = await send(page, session, "GET", "/entity-types");
      const { id } =
        kind === "tag"
          ? await send(page, session, "POST", "/tags", { name: "First's record" })
          : await send(page, session, "POST", "/entities", {
              name: "First's record",
              quantity: 1,
              entityTypeId: types.find(type => type.isLocation)!.id,
            });
      await page.goto(`/${kind}/${id}`);
      await expect(title(page, "First's record")).toBeVisible();
      await collectionSettled(page, first);
      await switchCollection(page, second);
      const alert = page.getByRole("alert").filter({ hasText: `Failed to load ${kind}` });
      await expect(alert).toBeVisible();
      await alert.getByRole("button", { name: "Try again" }).click();
      // The app starts anew.
      await expect(title(page, `${kind === "tag" ? "Tag" : "Location"} not found`)).toBeVisible({ timeout: 15_000 });
    });
  }

  test("Cable Library's help follows the role in the collection it asks about", async ({ page }) => {
    const { first, second } = await twoCollections(page);
    // An owner of the first, a member of the second.
    await page.route("**/api/v1/groups/members", async route => {
      const rows = await (await route.fetch()).json();
      const role = route.request().headers()["x-tenant"] === second ? "user" : "owner";
      await route.fulfill({ json: rows.map((row: object) => ({ ...row, role })) });
    });
    await page.goto("/cables");
    const off = page.locator("[data-feature-off]");
    await expect(off).toContainText("You can turn it on in the collection settings.");
    await collectionSettled(page, first);
    await switchCollection(page, second);
    await expect(off).toContainText("Only an owner of this collection can turn it on.");
    await expect(off.getByRole("link")).toHaveCount(0);
    await switchCollection(page, first);
    await expect(off).toContainText("You can turn it on in the collection settings.");
  });
});

test("a label template that loads after a retry is not loaded again over the design", async ({ page }) => {
  const session = await register(page, "Designer");
  await setSessionCookies(page, session);
  const { id } = await send(page, session, "POST", "/label-templates", {
    name: "Shelf label",
    width: 62,
    height: 29,
    dpi: 300,
    outputFormat: "png",
  });
  let reachable = false;
  let reads = 0;
  await page.route(`**/api/v1/label-templates/${id}`, route => {
    if (!reachable) return route.abort("failed");
    reads++;
    return route.continue();
  });
  await page.goto("/home");
  await expect(title(page, "Home")).toBeVisible();
  await page.route("**/api/v1/status**", route => route.abort("failed"));
  await page.goto(`/label-templates/${id}/edit`);
  await expect(page.getByText("This page isn't available offline.")).toBeVisible();
  reachable = true;
  await page.getByRole("alert").getByRole("button", { name: "Try again" }).click();
  const name = page.getByRole("textbox", { name: "Template name" });
  await expect(name).toHaveValue("Shelf label");
  await name.fill("Half-typed name");
  const before = reads;
  await page.unroute("**/api/v1/status**");
  const checked = page.waitForResponse("**/api/v1/status**");
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await checked;
  await page.waitForTimeout(1_000);
  await expect(name).toHaveValue("Half-typed name");
  expect(reads).toBe(before);

  // Without a retry, it loads by itself once the server is back.
  reachable = false;
  await page.route("**/api/v1/status**", route => (reachable ? route.continue() : route.abort("failed")));
  page.on("dialog", dialog => void dialog.accept());
  await page.goto(`/label-templates/${id}/edit`);
  await expect(page.getByRole("alert").filter({ hasText: "Failed to load label template" })).toBeVisible();
  reachable = true;
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await expect(name).toHaveValue("Shelf label", { timeout: 20_000 });
});

test("a label template that was refused does not come back from a kept copy", async ({ page }) => {
  const session = await register(page, "Designer");
  await setSessionCookies(page, session);
  const { id } = await send(page, session, "POST", "/label-templates", {
    name: "Shelf label",
    width: 62,
    height: 29,
    dpi: 300,
    outputFormat: "png",
  });
  const record = `**/api/v1/label-templates/${id}`;
  await page.route(record, refuse(403));
  await page.goto(`/label-templates/${id}/edit`);
  const again = page.getByRole("alert").getByRole("button", { name: "Try again" });
  await expect(again).toBeVisible();
  await page.waitForLoadState("networkidle");
  await page.unroute(record);
  const answered = Promise.withResolvers<string | undefined>();
  await page.route(record, async route => {
    await keptCopy(route);
    answered.resolve(route.request().headers()["x-hb-network-only"]);
  });
  await again.click();
  expect(await answered.promise).toBe("1");
  await page.waitForTimeout(500);
  await expect(page.getByRole("textbox", { name: "Template name" })).toHaveCount(0);
  await page.unroute(record);
  await again.click();
  await expect(page.getByRole("textbox", { name: "Template name" })).toHaveValue("Shelf label");
});

test("a label template or asset lookup that fails can be tried again where it is", async ({ page }) => {
  await signIn(page);
  for (const [path, failure, heading] of [
    [`/label-templates/${missing}/edit`, "Failed to load label template", "Label template not found"],
    ["/assets/999-999", "Could not look up the asset ID", "No item has this asset ID"],
  ] as const) {
    const api = (url: URL) => url.pathname.startsWith("/api/") && url.pathname.endsWith(path.replace("/edit", ""));
    await page.route(api, refuse(500));
    await page.goto(path);
    // The lookup is repeated by itself once the collection is known.
    await expect.poll(() => activeCollection(page)).toBeTruthy();
    const alert = page.getByRole("alert").filter({ hasText: failure });
    await expect(alert).toBeVisible();
    await expect(page).toHaveURL(new RegExp(path));
    await page.unroute(api);
    await alert.getByRole("button", { name: "Try again" }).click();
    await expect(title(page, heading)).toBeVisible();
  }
});

test("an asset lookup answered with nonsense can be tried again", async ({ page }) => {
  await signIn(page);
  for (const json of [{ items: {} }, { items: [{ id: "undefined" }] }]) {
    await page.route("**/api/v1/assets/**", route => route.fulfill({ json }));
    await page.goto("/assets/000-001");
    const alert = page.getByRole("alert").filter({ hasText: "Could not look up the asset ID" });
    await expect(alert).toBeVisible();
    await expect(page).toHaveURL(/\/assets\/000-001$/);
    await page.unrouteAll();
  }
});

test.describe("a form loaded after a retry", () => {
  for (const kind of ["item", "location"] as const) {
    test(`${kind}: a late answer from the connection check does not replace what was typed`, async ({ page }) => {
      const ids = await signIn(page);
      const id = ids[kind];
      let reachable = false;
      let confirmed = false;
      let reads = 0;
      const failing = (url: URL) => url.pathname.startsWith(`/api/v1/entities/${id}`);
      await page.route(failing, route => {
        if (!reachable) return route.abort("failed");
        // The form's own data; the page around it may refresh.
        if (/\/detail-edit$|\/entities\/[^/]+$/.test(new URL(route.request().url()).pathname)) reads++;
        return route.continue();
      });
      await page.goto("/home");
      await expect(title(page, "Home")).toBeVisible();
      // The check that would load the record by itself is still out.
      await page.route("**/api/v1/status**", route => (confirmed ? route.continue() : route.abort("failed")));
      await page.goto(`/${kind}/${id}/edit`);
      await expect(page.getByText("This page isn't available offline.")).toBeVisible();
      reachable = true;
      await page.getByRole("alert").getByRole("button", { name: "Try again" }).click();
      const name = page
        .getByRole("main")
        .getByLabel(/^\W*Name/)
        .first();
      await expect(name).toHaveValue(kind === "item" ? "Cordless drill" : "Tool cupboard");
      await name.fill("Half-typed name");
      const before = reads;
      confirmed = true;
      const checked = page.waitForResponse("**/api/v1/status**");
      await page.evaluate(() => window.dispatchEvent(new Event("online")));
      await checked;
      await page.waitForTimeout(1_000);
      await expect(name).toHaveValue("Half-typed name");
      expect(reads).toBe(before);
    });
  }
});

test.describe("a record that could not be reached for a moment, while the server answers its checks", () => {
  /** Lets the page fail, also when it tries again by itself, and returns the way to end that. */
  async function unreachable(page: Page, path: string, record: string, blocked: (pathname: string) => boolean) {
    const outage = { over: false, attempts: [] as number[], failed: 0, loaded: 0 };
    const isRecord = (url: string) => new URL(url).pathname.endsWith(record);
    page.on("requestfailed", request => {
      if (isRecord(request.url())) outage.failed++;
    });
    await page.route(
      (url: URL) => url.pathname.startsWith("/api/v1/") && blocked(url.pathname),
      route => {
        if (!isRecord(route.request().url())) return outage.over ? route.continue() : route.abort("failed");
        if (outage.over) {
          outage.loaded ||= Date.now();
          return route.continue();
        }
        outage.attempts.push(Date.now());
        return route.abort("failed");
      }
    );
    await page.goto(path);
    await expect(page.getByRole("alert").getByRole("button", { name: "Try again" })).toBeVisible();
    // The first, and the one that the page makes as soon as the server answers a check.
    await expect.poll(() => outage.failed).toBeGreaterThan(1);
    return outage;
  }

  for (const [kind, path, record, name] of [
    ["item", "", "/detail-context", "Cordless drill"],
    ["item", "/edit", "/detail-edit", "Cordless drill"],
    ["location", "", "", "Tool cupboard"],
    ["location", "/edit", "", "Tool cupboard"],
    ["tag", "", "", "Workshop"],
    ["template", "", "", "Power tool"],
    ["label-templates", "/edit", "", "Shelf label"],
    ["assets", "", "", "Cordless drill"],
  ] as const) {
    test(`${kind}${path}: loads by itself`, async ({ page }) => {
      const { session, ...ids } = await signIn(page);
      let id: string;
      if (kind === "label-templates") {
        const label = { name, width: 62, height: 29, dpi: 300, outputFormat: "png" };
        id = (await send(page, session, "POST", "/label-templates", label)).id;
      } else if (kind === "assets") id = (await send(page, session, "GET", `/entities/${ids.item}`)).assetId;
      else id = ids[kind];
      // Around the item's form its page loads something of its own, which works here.
      const blocked = (pathname: string) => pathname.includes(record === "/detail-edit" ? id + record : id);
      const outage = await unreachable(page, `/${kind}/${id}${path}`, id + record, blocked);
      outage.over = true;
      const field = page.getByRole("main").getByLabel(kind === "label-templates" ? "Template name" : /^\W*Name/);
      if (path) await expect(field.first()).toHaveValue(name, { timeout: 15_000 });
      else await expect(title(page, name)).toBeVisible({ timeout: 15_000 });
    });
  }

  /**
   * Counts the probes that the page's connection monitor has dealt with, not just received,
   * and can hold them back. Other parts of the page ask for the status as well.
   */
  async function watchChecks(page: Page) {
    await page.addInitScript(() => {
      const checks = Object.assign(Promise.withResolvers<void>(), { done: 0, held: false });
      (window as unknown as { __checks: typeof checks }).__checks = checks;
      const send = window.fetch.bind(window);
      window.fetch = async (...request) => {
        const probe =
          String(request[0]).endsWith("/api/v1/status") &&
          Object.keys(request[1] ?? {})
            .sort()
            .join() === "cache,signal";
        if (!probe) return send(...request);
        if (checks.held) await checks.promise;
        const response = await send(...request);
        const read = response.json.bind(response);
        response.json = async () => {
          const body = await read();
          // A message arrives after everything that follows from this answer at once.
          const { port1, port2 } = new MessageChannel();
          port1.onmessage = () => checks.done++;
          port2.postMessage(null);
          return body;
        };
        return response;
      };
    });
    type Checked = Window & { __checks: PromiseWithResolvers<void> & { done: number; held: boolean } };
    return {
      done: () => page.evaluate(() => (window as unknown as Checked).__checks.done),
      hold: () => page.evaluate(() => void ((window as unknown as Checked).__checks.held = true)),
      release: () =>
        page.evaluate(() => {
          const checks = (window as unknown as Checked).__checks;
          checks.held = false;
          checks.resolve();
        }),
    };
  }

  /** What the page was about to send has been sent once this returns. */
  const roundTrip = (page: Page) =>
    page.evaluate(async () => {
      for (let i = 0; i < 3; i++) await (await fetch("/api/v1/status")).text();
    });

  /** Stops the clock at a point where a check of a server that is well no longer leads to an attempt. */
  async function pauseAttempts(
    page: Page,
    outage: Awaited<ReturnType<typeof unreachable>>,
    checks: Awaited<ReturnType<typeof watchChecks>>
  ) {
    await page.clock.pauseAt((await page.evaluate(() => Date.now())) + 1_000);
    await expect(async () => {
      const [before, done] = [outage.attempts.length, await checks.done()];
      await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
      await expect.poll(checks.done).toBeGreaterThan(done);
      await roundTrip(page);
      await expect.poll(() => outage.failed).toBe(outage.attempts.length);
      expect(outage.attempts.length).toBe(before);
    }).toPass();
  }

  /** Lets time pass until the page has checked the server by itself, and could go on to load. */
  async function pastPause(page: Page, checks: Awaited<ReturnType<typeof watchChecks>>) {
    const before = await checks.done();
    await expect(async () => {
      // In steps, as a check gives up after five seconds on this clock.
      await page.clock.runFor(2_000);
      expect(await checks.done()).toBeGreaterThan(before);
    }).toPass();
    await roundTrip(page);
  }

  for (const kind of ["tag", "assets"] as const) {
    test(`${kind}: loads at once when the network is back, not at the next check`, async ({ page }) => {
      const { session, ...ids } = await signIn(page);
      const id = kind === "tag" ? ids.tag : (await send(page, session, "GET", `/entities/${ids.item}`)).assetId;
      const checks = await watchChecks(page);
      await page.clock.install();
      const outage = await unreachable(page, `/${kind}/${id}`, id, pathname => pathname.includes(id));
      await pauseAttempts(page, outage, checks);
      outage.over = true;
      await page.evaluate(() => window.dispatchEvent(new Event("online")));
      await expect.poll(() => outage.loaded).toBeTruthy();
      await page.clock.resume();
      await expect(title(page, kind === "tag" ? "Workshop" : "Cordless drill")).toBeVisible();
    });
  }

  test("what is missing on the page is said once", async ({ page }) => {
    const { tag } = await signIn(page);
    await page.addInitScript(() => {
      const said: string[] = ((window as unknown as { __said: string[] }).__said = []);
      new MutationObserver(changes => {
        for (const { addedNodes } of changes)
          for (const node of addedNodes)
            if (node instanceof HTMLElement && node.matches("[data-sonner-toast]")) said.push(node.innerText);
      }).observe(document, { childList: true, subtree: true });
    });
    await page.route("**/api/v1/entities?*", refuse(502));
    const outage = await unreachable(page, `/tag/${tag}`, tag, pathname => pathname.includes(tag));
    await expect.poll(() => outage.failed, { timeout: 20_000 }).toBeGreaterThan(3);
    const failures = () =>
      page.evaluate(() =>
        (window as unknown as { __said: string[] }).__said.filter(text => text.includes("Failed to load items"))
      );
    expect(await failures()).toHaveLength(1);
    await page.getByRole("alert").getByRole("button", { name: "Try again" }).click();
    await expect.poll(failures).toHaveLength(2);
  });

  for (const [found, heading] of [
    ["there", "Cordless drill"],
    ["gone", "Item not found"],
  ] as const) {
    test(`item: that a load by hand has found it ${found} is not lost to the page's own attempt`, async ({ page }) => {
      const { item } = await signIn(page);
      const checks = await watchChecks(page);
      const started = Promise.withResolvers<void>();
      const byHand = Promise.withResolvers<Route>();
      let reads = 0;
      await page.route(`**/api/v1/entities/${item}`, route => route.abort("failed"));
      await page.route(`**/api/v1/entities/${item}/detail-context`, route => {
        reads++;
        // The first is never answered, and the page gives up on it.
        if (reads === 1) return started.resolve();
        if (reads === 2) return byHand.resolve(route);
        return route.fulfill({ status: 502, body: "Bad gateway" });
      });
      await page.goto(`/item/${item}`);
      await started.promise;
      await expect.poll(checks.done).toBeGreaterThan(0);
      // The page's own attempt has to wait for a check, which comes only after the click.
      await checks.hold();
      await page.getByRole("alert").getByRole("button", { name: "Try again" }).click({ timeout: 20_000 });
      const route = await byHand.promise;
      const before = await checks.done();
      await checks.release();
      await expect.poll(checks.done).toBeGreaterThan(before);
      await (found === "there" ? route.continue() : refuse(404)(route));
      await expect(title(page, heading)).toBeVisible();
      await roundTrip(page);
      expect(reads).toBe(2);
      await expect(title(page, heading)).toBeVisible();
    });
  }

  test.describe("and is pulled", () => {
    test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
    for (const [kind, name] of [
      ["tag", "Workshop"],
      ["location", "Tool cupboard"],
    ] as const) {
      test(`${kind}: the page's own attempt waits for the pull, and follows if that fails`, async ({ page }) => {
        const { [kind]: id } = await signIn(page);
        const checks = await watchChecks(page);
        await page.clock.install();
        const outage = await unreachable(page, `/${kind}/${id}`, id, pathname => pathname.includes(id));
        await pauseAttempts(page, outage, checks);
        const pulls = [Promise.withResolvers<Route>(), Promise.withResolvers<Route>()];
        let reads = 0;
        await page.route(
          (url: URL) => url.pathname.startsWith("/api/") && url.pathname.endsWith(id),
          route => (pulls[reads] ? pulls[reads++]!.resolve(route) : refuse(500)(route))
        );
        await pullToRefresh(page);
        const first = await pulls[0]!.promise;
        await pastPause(page, checks);
        expect(reads).toBe(1);
        await first.abort("failed");
        // Now it is the page's turn.
        await page.clock.resume();
        await (await pulls[1]!.promise).continue();
        await expect(title(page, name)).toBeVisible();
      });

      test(`${kind}: what a pull has found is used`, async ({ page }) => {
        const { [kind]: id } = await signIn(page);
        const checks = await watchChecks(page);
        await page.clock.install();
        const outage = await unreachable(page, `/${kind}/${id}`, id, pathname => pathname.includes(id));
        await pauseAttempts(page, outage, checks);
        const pull = Promise.withResolvers<Route>();
        let reads = 0;
        await page.route(
          (url: URL) => url.pathname.startsWith("/api/") && url.pathname.endsWith(id),
          route => (reads++ ? refuse(500)(route) : pull.resolve(route))
        );
        await pullToRefresh(page);
        const route = await pull.promise;
        await pastPause(page, checks);
        await route.continue();
        await expect(title(page, name)).toBeVisible();
        await page.clock.resume();
        expect(reads).toBe(1);
      });
    }
  });

  for (const [kind, path, record, name] of [
    ["assets", "", "", "Cordless drill"],
    ["item", "/edit", "/detail-edit", "Cordless drill"],
    ["location", "/edit", "", "Tool cupboard"],
    ["tag", "", "", "Workshop"],
    ["template", "", "", "Power tool"],
  ] as const) {
    test(`${kind}${path}: the answer that shows the server is back is used, not asked for again`, async ({ page }) => {
      const { session, ...ids } = await signIn(page);
      const id = kind === "assets" ? (await send(page, session, "GET", `/entities/${ids.item}`)).assetId : ids[kind];
      const byHand = Promise.withResolvers<Route>();
      let phase: "down" | "by hand" | "answered" = "down";
      let more = 0;
      await page.route(
        (url: URL) => url.pathname.startsWith("/api/") && url.pathname.endsWith(id + record),
        route => {
          if (phase === "down") return route.abort("failed");
          if (phase === "by hand") {
            phase = "answered";
            return byHand.resolve(route);
          }
          more++;
          return refuse(500)(route);
        }
      );
      await page.goto(`/${kind}/${id}${path}`);
      const again = page.getByRole("alert").getByRole("button", { name: "Try again" });
      await expect(again).toBeVisible();
      await page.waitForLoadState("networkidle");
      // Now nothing gets through, and after two failed checks in a row the server counts as gone.
      const rest = (url: URL) => url.pathname.startsWith("/api/") && !url.pathname.endsWith(id + record);
      await page.route(rest, route => route.abort("failed"));
      const status = "**/api/v1/status**";
      await page.route(status, route => route.abort("failed"));
      await page.evaluate(() => window.dispatchEvent(new Event("online")));
      const gone = () => page.evaluate(() => sessionStorage.getItem("hb.offline.unreachable"));
      await expect.poll(gone, { timeout: 15_000 }).toBe("1");
      phase = "by hand";
      await again.click();
      const route = await byHand.promise;
      expect(await gone()).toBe("1");
      // The first answer to get through is the one to that click, not a check.
      await page.unroute(rest);
      await route.continue();
      const field = page.getByRole("main").getByLabel(/^\W*Name/);
      if (path) await expect(field.first()).toHaveValue(name);
      else await expect(title(page, name)).toBeVisible();
      expect(more).toBe(0);
    });
  }

  test("template: what one collection was waiting for does not replace what another one loads", async ({ page }) => {
    const { session, first, second } = await twoCollections(page);
    const { id } = await send(page, session, "POST", "/templates", { name: "First's template", defaultQuantity: 1 });
    const held = Promise.withResolvers<Route>();
    let reads = 0;
    await page.route(`**/api/v1/templates/${id}`, route => {
      if (route.request().headers()["x-tenant"] !== second) return route.abort("failed");
      reads++;
      if (reads === 1) return held.resolve(route);
      return refuse(500)(route);
    });
    const checks = await watchChecks(page);
    await page.goto(`/template/${id}`);
    await expect(page.getByRole("alert").getByRole("button", { name: "Try again" })).toBeVisible();
    await collectionSettled(page, first);
    await switchCollection(page, second);
    const route = await held.promise;
    const before = await checks.done();
    // Were the page still waiting for the first collection, this would replace the load.
    await page.evaluate(() => window.dispatchEvent(new Event("online")));
    await expect.poll(checks.done).toBeGreaterThan(before);
    await route.continue();
    await expect(title(page, "Template not found")).toBeVisible();
    expect(reads).toBe(1);
  });
});

test.describe("a load by hand that is overtaken by the page's own", () => {
  /**
   * Leaves a request by hand unanswered, lets the page load the record by itself as
   * the server comes back, and returns the way to answer the first one after all.
   */
  async function overtaken(page: Page, path: string, record: (url: URL) => boolean, newer: (route: Route) => unknown) {
    let phase: "down" | "by hand" | "back" = "down";
    const held = Promise.withResolvers<Route>();
    await page.goto("/home");
    await expect(title(page, "Home")).toBeVisible();
    await page.waitForLoadState("networkidle");
    await page.route("**/api/v1/status**", route =>
      phase === "back" ? route.continue() : route.abort("failed").catch(() => undefined)
    );
    await page.route(record, route => {
      if (phase === "down") return route.abort("failed");
      if (phase === "back") return newer(route);
      held.resolve(route);
    });
    await page.goto(path);
    const again = page.getByRole("alert").getByRole("button", { name: "Try again" });
    await expect(page.getByText("This page isn't available offline.")).toBeVisible();
    await expect(again).toBeVisible();
    phase = "by hand";
    await again.click();
    const route = await held.promise;
    phase = "back";
    await page.evaluate(() => window.dispatchEvent(new Event("online")));
    return async (answer: Parameters<Route["fulfill"]>[0]) => {
      await route.fulfill(answer).catch(() => undefined);
      await page.waitForTimeout(500);
    };
  }

  for (const [how, answer] of [
    ["not found", { status: 404, json: { error: "Fixture failure" } }],
    ["the item as it was", null],
  ] as const) {
    test(`item: the form that loaded survives a late answer (${how})`, async ({ page }) => {
      const ids = await signIn(page);
      const draft = (url: URL) => url.pathname.endsWith(`/entities/${ids.item}/detail-edit`);
      let body: unknown;
      const late = await overtaken(page, `/item/${ids.item}/edit`, draft, async route => {
        const response = await route.fetch();
        body = await response.json();
        await route.fulfill({ response });
      });
      const main = page.getByRole("main");
      const name = main.getByLabel(/^\W*Name/).first();
      await expect(name).toHaveValue("Cordless drill", { timeout: 20_000 });
      await name.fill("Half-typed name");
      await main.getByRole("combobox", { name: "Location" }).first().click();
      await page.getByRole("option", { name: /Tool cupboard/ }).click();
      const location = main.getByRole("combobox", { name: "Location" }).first();
      await expect(location).toContainText("Tool cupboard");
      await late(answer ?? { json: body });
      await expect(name).toHaveValue("Half-typed name");
      await expect(location).toContainText("Tool cupboard");
    });
  }

  for (const [kind, path, heading] of [
    ["tag", "", "Tag not found"],
    ["location", "", "Location not found"],
    ["location", "/edit", "Location not found"],
    ["template", "", "Template not found"],
  ] as const) {
    test(`${kind}${path}: a late failure does not replace "not found"`, async ({ page }) => {
      const ids = await signIn(page);
      const record = (url: URL) => new RegExp(`^/api/v1/(entities|tags|templates)/${ids[kind]}$`).test(url.pathname);
      let reads = 0;
      const late = await overtaken(page, `/${kind}/${ids[kind]}${path}`, record, route => {
        reads++;
        return refuse(404)(route);
      });
      await expect(title(page, heading)).toBeVisible({ timeout: 20_000 });
      const before = reads;
      await late({ status: 502, body: "Bad gateway" });
      await expect(title(page, heading)).toBeVisible();
      expect(reads).toBe(before);
    });
  }

  for (const [kind, path, heading] of [
    ["tag", "", "Workshop"],
    ["location", "", "Tool cupboard"],
    ["location", "/edit", null],
    ["template", "", "Power tool"],
  ] as const) {
    test(`${kind}${path}: a kept copy does not bring back what the server refused`, async ({ page }) => {
      const ids = await signIn(page);
      const record = (url: URL) => new RegExp(`^/api/v1/(entities|tags|templates)/${ids[kind]}$`).test(url.pathname);
      const shown = heading
        ? title(page, heading)
        : page
            .getByRole("main")
            .getByLabel(/^\W*Name/)
            .first();
      await page.route(record, refuse(403));
      await page.goto(`/${kind}/${ids[kind]}${path}`);
      const again = page.getByRole("alert").getByRole("button", { name: "Try again" });
      await expect(again).toBeVisible();
      await page.waitForLoadState("networkidle");
      // The login page of a proxy does not count as the server's consent.
      await page.unroute(record);
      const proxied = page.waitForResponse(response => record(new URL(response.url())));
      await page.route(record, route => route.fulfill({ contentType: "text/html", body: "<h1>Log in</h1>" }));
      await again.click();
      await proxied;
      await expect(again).toBeVisible();

      await page.unroute(record);
      const answered = Promise.withResolvers<string | undefined>();
      await page.route(record, async route => {
        await keptCopy(route);
        answered.resolve(route.request().headers()["x-hb-network-only"]);
      });
      await again.click();
      expect(await answered.promise).toBe("1");
      await page.waitForTimeout(500);
      await expect(again).toBeVisible();
      await expect(shown).toHaveCount(0);
      await page.unroute(record);
      await again.click();
      await expect(shown).toBeVisible();

      if (path !== "/edit") return;
      // The copy was never shown, so there is nothing old in the form to protect against.
      const sent = page.waitForRequest(request => request.method() === "PUT" && record(new URL(request.url())));
      await page.route(record, route => (route.request().method() === "PUT" ? refuse(500)(route) : route.continue()));
      await shown.fill("Tool shed");
      await page.getByRole("main").getByRole("button", { name: "Save", exact: true }).first().click();
      expect((await sent).postDataJSON()).toMatchObject({ name: "Tool shed" });
    });
  }

  test("a template refused in one collection stays so after a visit to another", async ({ page }) => {
    const { session, first, second } = await twoCollections(page);
    const { id } = await send(page, session, "POST", "/templates", { name: "First's template", defaultQuantity: 1 });
    const record = `**/api/v1/templates/${id}`;
    await page.route(record, refuse(403));
    await page.goto(`/template/${id}`);
    const alert = page.getByRole("alert").filter({ hasText: "Failed to load template" });
    await expect(alert).toBeVisible();
    await collectionSettled(page, first);
    await page.unroute(record);
    await switchCollection(page, second);
    await expect(title(page, "Template not found")).toBeVisible();
    await page.route(record, keptCopy);
    await switchCollection(page, first);
    await expect(alert).toBeVisible();
    await expect(title(page, "First's template")).toHaveCount(0);
  });

  test("a refused asset lookup stands when the collection it was for turns out to be the default one", async ({
    page,
  }) => {
    await signIn(page);
    const known = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups/all", async route => {
      await known.promise;
      await route.continue().catch(() => undefined);
    });
    const lookup = "**/api/v1/assets/000-001**";
    await page.route(lookup, refuse(403));
    await page.goto("/assets/000-001");
    const alert = page.getByRole("alert").filter({ hasText: "Could not look up the asset ID" });
    await expect(alert).toBeVisible();
    await page.route(lookup, keptCopy);
    known.resolve();
    await expect.poll(() => activeCollection(page)).toBeTruthy();
    await page.waitForTimeout(1_000);
    await expect(alert).toBeVisible();
    await expect(page).toHaveURL(/\/assets\/000-001$/);
  });

  for (const path of ["", "/edit"]) {
    test(`location${path}: half an answer is a failure that can be tried again`, async ({ page }) => {
      const ids = await signIn(page);
      const record = `**/api/v1/entities/${ids.location}`;
      await page.route(record, async route => {
        const { attachments: _, ...rest } = await (await route.fetch()).json();
        await route.fulfill({ json: rest });
      });
      await page.goto(`/location/${ids.location}${path}`);
      const again = page.getByRole("alert").getByRole("button", { name: "Try again" });
      await expect(again).toBeVisible();
      await page.unroute(record);
      await again.click();
      if (path) await expect(page.getByLabel(/^\W*Name/).first()).toHaveValue("Tool cupboard");
      else await expect(title(page, "Tool cupboard")).toBeVisible();
    });
  }

  test("a refused asset lookup is not repeated over and over", async ({ page }) => {
    await signIn(page);
    const lookup = "**/api/v1/assets/000-001**";
    await page.route(lookup, refuse(403));
    await page.goto("/assets/000-001");
    const again = page.getByRole("alert").getByRole("button", { name: "Try again" });
    await expect(again).toBeVisible();
    // The page looks again when its collection becomes known.
    await page.waitForLoadState("networkidle");
    await expect(again).toBeVisible();
    let reads = 0;
    await page.route(lookup, route => {
      reads++;
      return keptCopy(route);
    });
    await again.click();
    await page.waitForTimeout(3_000);
    expect(reads).toBeGreaterThan(0);
    expect(reads).toBeLessThanOrEqual(3);
    await expect(again).toBeVisible();
  });

  test.describe("and by a pull", () => {
    test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
    for (const kind of ["tag", "location"] as const) {
      for (const outcome of ["found", "missing"] as const) {
        test(`${kind}: ${outcome} by a pull is not undone when the connection is back`, async ({ page }) => {
          const ids = await signIn(page);
          const record = (url: URL) => new RegExp(`^/api/v1/(entities|tags)/${ids[kind]}$`).test(url.pathname);
          await page.route(record, route => route.fulfill({ status: 502, body: "Bad gateway" }));
          await page.goto(`/${kind}/${ids[kind]}`);
          await expect(page.getByRole("alert").getByRole("button", { name: "Try again" })).toBeVisible();
          await page.waitForLoadState("networkidle");
          await page.unroute(record);
          if (outcome === "missing") await page.route(record, refuse(404));
          await pullToRefresh(page);
          const name = kind === "tag" ? "Workshop" : "Tool cupboard";
          const result = title(page, outcome === "found" ? name : `${kind === "tag" ? "Tag" : "Location"} not found`);
          await expect(result).toBeVisible();
          await page.waitForLoadState("networkidle");

          await page.unroute(record);
          await page.route(record, refuse(500));
          const checked = page.waitForResponse("**/api/v1/status**");
          await page.evaluate(() => {
            window.dispatchEvent(new Event("offline"));
            window.dispatchEvent(new Event("online"));
          });
          await checked;
          await page.waitForTimeout(1_000);
          await expect(result).toBeVisible();
        });
      }
    }
  });

  test("a record that a proxy keeps refusing is not asked for over and over", async ({ page }) => {
    const ids = await signIn(page);
    let reads = 0;
    await page.route(
      (url: URL) => url.pathname.endsWith(`/entities/${ids.item}/detail-edit`),
      route => {
        reads++;
        return route.fulfill({ status: 502, body: "Bad gateway" }).catch(() => undefined);
      }
    );
    await page.goto(`/item/${ids.item}/edit`);
    await expect(page.getByRole("alert").getByRole("button", { name: "Try again" })).toBeVisible();
    await page.waitForTimeout(3_000);
    expect(reads).toBeGreaterThan(0);
    expect(reads).toBeLessThanOrEqual(3);
  });
});

test.describe("a feature that is turned off", () => {
  async function signInWithout(page: Page) {
    const session = await register(page, "Owner");
    await setSessionCookies(page, session);
    return session;
  }
  const asMember = (page: Page) =>
    page.route("**/api/v1/groups/members", async route => {
      const rows = await (await route.fetch()).json();
      await route.fulfill({ json: rows.map((row: object) => ({ ...row, role: "user" })) });
    });

  test("tells an owner where to turn it on, and works once they did", async ({ page }) => {
    const session = await signInWithout(page);
    for (const [path, feature] of [
      ["/cables", "Cable library"],
      ["/garage", "Garage"],
    ] as const) {
      await page.goto(path);
      const off = page.locator("[data-feature-off]");
      await expect(title(page, feature)).toBeVisible();
      await expect(off).toContainText(`${feature} is turned off for this collection.`);
      await expect(off).toContainText("You can turn it on in the collection settings.");
      await expect(off.getByRole("link", { name: "Open collection settings" })).toHaveAttribute(
        "href",
        "/collection/settings"
      );
      await expect(sidebar(page).getByRole("link", { name: feature, exact: true })).toHaveCount(0);
    }
    await setFeatures(page, session, true);
    await page.goto("/cables");
    await expect(title(page, "Cable library")).toBeVisible();
    await expect(page.locator("[data-feature-off]")).toHaveCount(0);
    await expect(page.getByRole("main").getByRole("button").first()).toBeVisible();
  });

  test("tells others to ask an owner", async ({ page }) => {
    await signInWithout(page);
    await asMember(page);
    for (const path of ["/cables", "/garage"]) {
      await page.goto(path);
      const off = page.locator("[data-feature-off]");
      await expect(off).toContainText("Only an owner of this collection can turn it on.");
      await expect(off.getByRole("link")).toHaveCount(0);
    }
  });

  test("Cable Library tells being off apart from a refusal and from a failure", async ({ page }) => {
    await signIn(page);
    const catalog = "**/api/v1/cable-definitions**";
    const main = page.getByRole("main");
    await page.route(catalog, refuse(403));
    await page.goto("/cables");
    await expect(main).toContainText("You do not have access to the cable library in this collection.");
    await expect(page.locator("[data-feature-off]")).toHaveCount(0);
    await page.unroute(catalog);
    await page.route(catalog, refuse(500));
    await page.goto("/cables");
    const alert = main.getByRole("alert");
    await expect(alert).toBeVisible();
    await expect(page.locator("[data-feature-off]")).toHaveCount(0);
    await page.unroute(catalog);
    await alert.getByRole("button", { name: "Try again" }).click();
    await expect(alert).toHaveCount(0);

    // An answer that does not say whether it is on is a failure too.
    await page.route(catalog, refuse(403));
    await page.route(/\/api\/v1\/groups\?live=1$/, async route => {
      const { cablesEnabled: _, ...group } = await (await route.fetch()).json();
      await route.fulfill({ json: group });
    });
    await page.goto("/cables");
    await expect(alert).toBeVisible();
    await expect(page.locator("[data-feature-off]")).toHaveCount(0);
  });

  test("no role is claimed when the answer does not name one", async ({ page }) => {
    await signInWithout(page);
    await page.route("**/api/v1/groups/members", async route => {
      const rows = await (await route.fetch()).json();
      await route.fulfill({ json: rows.map(({ role: _, ...row }: { role: string }) => row) });
    });
    const answered = page.waitForResponse("**/api/v1/groups/members");
    await page.goto("/cables");
    await answered;
    const off = page.locator("[data-feature-off]");
    await page.waitForTimeout(500);
    await expect(off).toContainText("An owner of this collection can turn it on in the collection settings.");
    await expect(off.getByRole("link")).toBeVisible();
  });
});

test("Maintenance entries cannot be started before the collection is known", async ({ page }) => {
  const session = await register(page, "Maintainer");
  await setSessionCookies(page, session);
  const release = Promise.withResolvers<void>();
  await page.route("**/api/v1/groups/all", async route => {
    await release.promise;
    await route.continue().catch(() => undefined);
  });
  await page.goto("/maintenance");
  const create = page.locator("[data-page-header]").getByRole("button", { name: "Add", exact: true });
  await expect(create).toBeDisabled();
  release.resolve();
  await create.click();
  await expect(page.getByRole("dialog").getByRole("combobox", { name: "Item" })).toBeVisible();
});

for (const [how, answer] of [
  ["were refused", refuse(500)],
  [
    "came back as a login page",
    (route: Route) => route.fulfill({ contentType: "text/html", body: "<h1>Log in</h1>" }).catch(() => undefined),
  ],
  ["came from a kept copy", keptCopy],
  ["came back broken", (route: Route) => route.fulfill({ json: { items: [null] } }).catch(() => undefined)],
] as const)
  test(`Maintenance says when its items ${how}, and loads them again`, async ({ page }) => {
    await signIn(page);
    await page.goto("/maintenance");
    const create = page.getByRole("main").getByRole("button", { name: "Add", exact: true });
    await expect(create).toBeEnabled();
    await expect.poll(() => activeCollection(page)).toBeTruthy();
    await page.waitForLoadState("networkidle");
    const items = (url: URL) => url.pathname === "/api/v1/entities";
    await page.route(items, answer);
    await create.click();
    const dialog = page.getByRole("dialog", { name: "Add entry" });
    const alert = dialog.getByRole("alert").filter({ hasText: "Failed to load items" });
    await expect(alert).toBeVisible();
    await page.unroute(items);
    await alert.getByRole("button", { name: "Try again" }).click();
    await expect(alert).toHaveCount(0);
    await dialog.getByRole("combobox", { name: "Item" }).click();
    await expect(page.getByRole("option", { name: /Cordless drill/ })).toBeVisible();
  });

test("Maintenance tells items with the same name apart and finds one by what it shows", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const session = await register(page, "Maintainer");
  await setSessionCookies(page, session);
  const types: { id: string; isLocation: boolean }[] = await send(page, session, "GET", "/entity-types");
  const add = (name: string, isLocation: boolean, parentId?: string) =>
    send(page, session, "POST", "/entities", {
      name,
      quantity: 1,
      parentId,
      entityTypeId: types.find(type => type.isLocation === isLocation)!.id,
    });
  const name = "Wall-mounted condensing combination boiler with weather compensation";
  const places = ["Boiler room beside the northern stairwell", "Garden shed behind the southern greenhouse"];
  const assets: string[] = [];
  for (const place of places) {
    const { id } = await add(name, false, (await add(place, true)).id);
    assets.push((await send(page, session, "GET", `/entities/${id}`)).assetId);
  }
  expect(assets[0]).not.toBe(assets[1]);
  await page.goto("/maintenance");
  await page.locator("[data-page-header]").getByRole("button", { name: "Add", exact: true }).click();
  const item = page.getByRole("dialog").getByRole("combobox", { name: "Item" });
  await item.click();
  const options = page.getByRole("option");
  await expect(options).toHaveCount(2);
  /** Neither cut off nor pushed out of its row. */
  const readable = async (row: Locator, text: string) => {
    const mark = row.getByText(`· #${text}`, { exact: true });
    const [outer, inner] = [(await row.boundingBox())!, (await mark.boundingBox())!];
    expect(inner.x).toBeGreaterThanOrEqual(outer.x);
    expect(inner.x + inner.width).toBeLessThanOrEqual(outer.x + outer.width);
    expect(await mark.evaluate(node => node.scrollWidth <= node.clientWidth || !node.clientWidth)).toBe(true);
  };
  for (const asset of assets) await readable(options.filter({ hasText: asset }), asset);

  const search = page.getByPlaceholder("Type to search…").last();
  for (const query of [assets[1]!, `#${assets[1]}`, "Garden shed"]) {
    await search.fill(query);
    await expect(options.first()).toContainText(assets[1]!);
    // Also once a search on the server would have answered.
    await page.waitForTimeout(700);
    await expect(options.first(), query).toContainText(assets[1]!);
  }
  await options.first().click();
  await expect(item).toContainText(assets[1]!);
  await readable(item, assets[1]!);
  // The long name does not push the form past the screen.
  const box = (await item.boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
});

for (const [width, height] of [
  [1440, 900],
  [640, 320],
] as const) {
  test(`Maintenance entries can be created from the Maintenance page at ${width}x${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    const session = await register(page, "Maintainer");
    await setSessionCookies(page, session);
    const types: { id: string; isLocation: boolean }[] = await send(page, session, "GET", "/entity-types");
    const entityTypeId = types.find(type => !type.isLocation)!.id;
    await send(page, session, "POST", "/entities", { name: "Water heater", quantity: 1, entityTypeId });
    await page.goto("/maintenance");
    const main = page.getByRole("main");
    await expect(title(page, "Maintenance")).toBeVisible();
    // Dialogs close when the collection changes, which includes becoming known.
    await expect.poll(() => activeCollection(page)).toBeTruthy();
    await main.locator("[data-page-header]").getByRole("button", { name: "Add", exact: true }).click();
    const dialog = page.getByRole("dialog");
    const box = (await dialog.boundingBox())!;
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.y + box.height).toBeLessThanOrEqual(height);
    await fillMaintenance(page, "Water heater", "Flush the tank");
    await expect(dialog).toHaveCount(0);
    await expect(main.getByText("Flush the tank")).toBeVisible();
    await expect(main.getByText("Water heater")).toBeVisible();
  });
}

test("Diagnostics opened from the app stays in it, and opened directly depends on nothing", async ({ page }) => {
  await signIn(page);
  await page.goto("/profile");
  await page.getByRole("main").getByRole("link", { name: "Open diagnostics" }).click();
  await expect(page).toHaveURL(/\/diagnostics$/);
  await expect(sidebar(page)).toBeVisible();
  await expect.poll(() => currentEntries(page)).toEqual(["Profile"]);
  await expect(page.getByRole("link", { name: "Back to Profile", exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(sidebar(page)).toHaveCount(0);
});
