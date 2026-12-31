import { randomUUID } from "node:crypto";
import { expect, test, type APIRequestContext, type Page, type Route } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.describe.configure({ timeout: 150_000 });

/** An account of its own with one tag and one location, both called `name`. */
async function account(request: APIRequestContext, name: string) {
  const email = `first-load-${randomUUID()}@example.test`;
  const password = "fixture account password";
  await expect(async () => {
    const registration = await request.post("/api/v1/users/register", { data: { name, email, password, token: "" } });
    expect(registration.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  const session = (await login.json()) as { token: string; attachmentToken: string };
  await fill(request, session.token, name);
  return { email, password, session };
}

async function fill(request: APIRequestContext, token: string, name: string, tenant?: string) {
  const headers: Record<string, string> = { Authorization: token };
  if (tenant) headers["X-Tenant"] = tenant;
  const tag = await request.post("/api/v1/tags", { headers, data: { name, description: "", color: "" } });
  expect(tag.ok()).toBe(true);
  const types = await (await request.get("/api/v1/entity-types", { headers })).json();
  const entityTypeId = types.find((type: { isLocation: boolean }) => type.isLocation).id;
  const location = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1, entityTypeId } });
  expect(location.ok()).toBe(true);
}

/** Notes each time the link called `name` comes into the page or goes out of it. */
async function watchLink(page: Page, name: string) {
  await page.addInitScript(name => {
    const seen: string[] = [];
    Object.assign(window, { linkChanges: seen });
    const look = () => {
      const there = [...document.querySelectorAll("main a")].some(link => link.textContent?.trim() === name);
      const now = there ? "shown" : "gone";
      if (now !== (seen.at(-1) ?? "gone")) seen.push(now);
    };
    new MutationObserver(look).observe(document, { subtree: true, childList: true, characterData: true });
  }, name);
}

const linkChanges = (page: Page) => page.evaluate(() => (window as unknown as { linkChanges: string[] }).linkChanges);

const link = (page: Page, name: string | RegExp) => page.getByRole("main").getByRole("link", { name, exact: true });

const later = (milliseconds: number) => async (route: Route) => {
  await new Promise(resolve => setTimeout(resolve, milliseconds));
  await route.continue().catch(() => undefined);
};

/** Pulls the page down as with a finger. */
async function pull(page: Page) {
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

/** Waits until nothing was asked or answered for a while. A held request can keep a page from ever being idle. */
async function quiet(page: Page) {
  let last = Date.now();
  const note = () => (last = Date.now());
  const events = ["request", "requestfinished", "requestfailed"] as const;
  for (const event of events) page.on(event as "request", note);
  await expect.poll(() => Date.now() - last, { timeout: 60_000 }).toBeGreaterThan(1_200);
  for (const event of events) page.off(event as "request", note);
}

const LISTS = [
  ["/tags", "/api/v1/tags"],
  ["/locations", "/api/v1/entities/tree"],
] as const;

for (const [path, api] of LISTS) {
  for (const [speed, slow] of [
    ["a fast server", []],
    // The list is there before it is known which collection is open, and after.
    ["the collections answered late", ["**/api/v1/groups/all"]],
    ["the list answered late", [`**${api}*`]],
    ["a slow server", ["**/api/v1/**"]],
  ] as const) {
    test(`${path} appears once and stays, with ${speed}`, async ({ page, request }) => {
      const { session } = await account(request, "Shelf one");
      await setSessionCookies(page, session);
      const asked: Record<string, number> = {};
      const unnamed: string[] = [];
      page.on("request", sent => {
        // The copy for offline use is fetched apart from what the page asks for.
        if (sent.headers()["x-hb-network-only"]) return;
        const { pathname, searchParams } = new URL(sent.url());
        // Locations asks for the items in the tree apart, after the locations.
        const name = pathname + (searchParams.get("withItems") === "true" ? " with items" : "");
        asked[name] = (asked[name] ?? 0) + 1;
        if (!sent.headers()["x-tenant"]) unnamed.push(name);
      });
      for (const url of slow) await page.route(url, later(url.endsWith("**") ? 400 : 1_000));
      await watchLink(page, "Shelf one");
      await page.goto(path);
      await expect(link(page, "Shelf one")).toBeVisible();
      // The collection is known by now, and nothing is asked for any more.
      await expect(page.getByRole("combobox", { name: "Select collection" })).toBeVisible();
      await expect.poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBeTruthy();
      await quiet(page);
      expect(await linkChanges(page)).toEqual(["shown"]);
      expect(asked["/api/v1/tags"]).toBe(1);
      expect(asked["/api/v1/entity-types"]).toBe(1);
      expect(asked[api]).toBe(1);
      // An answer for the default collection of the moment could be for another one.
      for (const list of ["/api/v1/tags", "/api/v1/entity-types", api]) expect(unnamed).not.toContain(list);
    });
  }

  test(`${path} pulled down before the collection is known asks for nothing yet`, async ({ page, request }) => {
    const { session } = await account(request, "Shelf one");
    await setSessionCookies(page, session);
    await page.setViewportSize({ width: 390, height: 844 });
    const unnamed: string[] = [];
    page.on("request", sent => {
      const { pathname } = new URL(sent.url());
      const list = /^\/api\/v1\/(tags|entity-types|entities)/.test(pathname);
      if (list && !sent.headers()["x-tenant"]) unnamed.push(pathname);
    });
    const release = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups/all", async route => {
      await release.promise;
      await route.continue();
    });
    const asked = page.waitForRequest("**/api/v1/groups/all");
    await page.goto(path);
    await asked;
    await expect(page.locator("main").first()).toBeVisible();
    await pull(page);
    await expect(page.getByTestId("pull-to-refresh")).toBeVisible();
    release.resolve();
    await expect(link(page, "Shelf one")).toBeVisible();
    await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
    expect(unnamed).toEqual([]);
  });

  test(`${path} says when its first load failed, and can try again`, async ({ page, request }) => {
    const { session } = await account(request, "Shelf one");
    await setSessionCookies(page, session);
    let failing = true;
    await page.route(`**${api}*`, route =>
      failing ? route.fulfill({ status: 500, json: { error: "x" } }) : route.continue()
    );
    await page.goto(path);
    const alert = page.getByRole("alert").filter({ hasText: /Could not load/ });
    await expect(alert).toBeVisible();
    await expect(page.getByText(/^No (tags|locations) found$/)).toHaveCount(0);
    failing = false;
    await alert.getByRole("button", { name: "Retry" }).click();
    await expect(link(page, "Shelf one")).toBeVisible();
    await expect(alert).toHaveCount(0);
  });

  test(`${path} never shows another collection after a switch`, async ({ page, request }) => {
    const { session } = await account(request, "First shelf");
    const created = await request.post("/api/v1/groups", {
      headers: { Authorization: session.token },
      data: { name: "Second collection" },
    });
    expect(created.ok()).toBe(true);
    const second = (await created.json()).id as string;
    await fill(request, session.token, "Second shelf", second);

    await setSessionCookies(page, session);
    await page.goto(path);
    await expect(link(page, "First shelf")).toBeVisible();
    await quiet(page);

    // The first collection is asked for once more, and answers only after the switch.
    const release = Promise.withResolvers<void>();
    const answered = Promise.withResolvers<void>();
    await page.route(`**${api}*`, async route => {
      if (route.request().headers()["x-tenant"] === second) return route.continue();
      const response = await route.fetch();
      await release.promise;
      await route.fulfill({ response }).catch(() => undefined);
      answered.resolve();
    });
    const held = page.waitForRequest(sent => new URL(sent.url()).pathname === api);
    await fill(request, session.token, "Another first shelf");
    await held;
    await page.getByRole("combobox", { name: "Select collection" }).click();
    await page.getByRole("option", { name: "Second collection" }).click();
    await expect(link(page, "Second shelf")).toBeVisible();
    await expect(link(page, "First shelf")).toHaveCount(0);
    release.resolve();
    await answered.promise;
    await quiet(page);
    await expect(link(page, "Second shelf")).toBeVisible();
    await expect(link(page, /First shelf|Another first shelf/)).toHaveCount(0);
  });

  test(`${path} never shows the account that signed out`, async ({ page, request }) => {
    const first = await account(request, "Shelf of the first");
    const second = await account(request, "Shelf of the second");
    await setSessionCookies(page, first.session);
    // The first account's list is answered only after the second one signed in.
    const release = Promise.withResolvers<void>();
    const answered = Promise.withResolvers<void>();
    let held = true;
    await page.route(`**${api}*`, async route => {
      if (!held) return route.continue();
      const response = await route.fetch();
      await release.promise;
      await route.fulfill({ response }).catch(() => undefined);
      answered.resolve();
    });
    await watchLink(page, "Shelf of the first");
    const asked = page.waitForRequest(sent => new URL(sent.url()).pathname === api);
    await page.goto(path);
    await asked;
    await page.getByTestId("logout-button").click();
    await expect(page).toHaveURL("/");
    held = false;
    await page.fill("input[type='text']", second.email);
    await page.fill("input[type='password']", second.password);
    await page.click("button[type='submit']");
    await expect(page).toHaveURL("/home");
    await page.getByRole("link", { name: path === "/tags" ? "Tags" : "Locations", exact: true }).click();
    await expect(link(page, "Shelf of the second")).toBeVisible();
    release.resolve();
    await answered.promise;
    await quiet(page);
    await expect(link(page, "Shelf of the second")).toBeVisible();
    expect(await linkChanges(page)).toEqual([]);
  });
}

for (const kind of ["location", "tag"] as const)
  test(`an item form that was closed on a ${kind} asks for nothing after its owner signed out`, async ({
    page,
    request,
  }) => {
    const { session } = await account(request, "Shelf one");
    const headers = { Authorization: session.token };
    const lists = { location: "/api/v1/entities/tree", tag: "/api/v1/tags" };
    const all: { id: string; name: string }[] = await (await request.get(lists[kind], { headers })).json();
    const { id } = all.find(entry => entry.name === "Shelf one")!;
    await setSessionCookies(page, session);
    const release = Promise.withResolvers<void>();
    const held = Promise.withResolvers<void>();
    const wanted = kind === "tag" ? /\/api\/v1\/tags(\?|$)/ : /\/api\/v1\/entities\?.*isLocation=true/;
    await page.route(wanted, async route => {
      held.resolve();
      await release.promise;
      await route.fulfill({ json: kind === "tag" ? [] : { items: [], total: 0 } }).catch(() => undefined);
    });
    await page.goto(`/${kind}/${id}`);
    await expect(page.getByRole("heading", { level: 1, name: "Shelf one" })).toBeVisible();
    await page.keyboard.press("Shift+Digit1");
    await expect(page.getByRole("dialog", { name: "Add item" })).toBeVisible();
    await held.promise;
    await page.keyboard.press("Escape");
    await page.getByTestId("logout-button").click();
    await expect(page).toHaveURL("/");
    const late: string[] = [];
    page.on("request", sent => /\/api\/v1\/(tags|entities)/.test(sent.url()) && late.push(sent.url()));
    release.resolve();
    await quiet(page);
    expect(late).toEqual([]);
  });

test("a template begun before the collection is known stays open, and adds no tag before the tags are known", async ({
  page,
  request,
}) => {
  const { session } = await account(request, "Early tag");
  await setSessionCookies(page, session);
  const collections = Promise.withResolvers<void>();
  const tags = Promise.withResolvers<void>();
  const hold = (until: Promise<void>) => async (route: Route) => {
    if (route.request().method() === "GET") await until;
    await route.continue().catch(() => undefined);
  };
  await page.route("**/api/v1/groups/all", hold(collections.promise));
  await page.route("**/api/v1/tags", hold(tags.promise));
  const added: string[] = [];
  page.on("request", sent => {
    if (sent.method() === "POST" && sent.url().endsWith("/api/v1/tags")) added.push(sent.url());
  });

  await page.goto("/templates");
  await page.getByRole("main").getByRole("button", { name: "Add", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Template name").fill("Early template");
  const field = dialog.getByPlaceholder("Select tags");
  await field.click();
  await field.fill("Early tag");
  const asked = page.waitForRequest(sent => sent.url().endsWith("/api/v1/tags"));
  collections.resolve();
  await asked;
  await expect(field).toHaveValue("Early tag");
  await field.press("Enter");
  await expect(page.getByRole("option", { name: "Add Early tag" })).toHaveCount(0);

  tags.resolve();
  await page.getByRole("option", { name: "Early tag", exact: true }).click();
  await expect(field).toHaveValue("");
  await expect(dialog.getByLabel("Template name")).toHaveValue("Early template");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(link(page, "Early template").or(page.getByRole("main").getByText("Early template"))).toBeVisible();
  expect(added).toEqual([]);
});
