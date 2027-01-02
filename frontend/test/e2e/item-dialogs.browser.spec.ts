import type { APIRequestContext, Locator, Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { choose } from "./form-controls";
import { setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

// Answers are held back and changed here, and the service worker would give its own.
test.use({ serviceWorkers: "block" });

const APP = "/api/v1";

async function setup(page: Page, request: APIRequestContext) {
  const { session, headers } = await setupGarage(request);
  await setSessionCookies(page, session);
  const get = async (path: string) => {
    const response = await request.get(APP + path, { headers });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const post = async (path: string, data: object) => {
    const response = await request.post(APP + path, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const types = (await get("/entity-types")) as { id: string; isLocation: boolean }[];
  const locationType = types.find(type => type.isLocation)!.id;
  return {
    headers,
    get,
    post,
    types,
    item: async (name: string, facts: object = {}) =>
      (await post("/entities", { name, quantity: 1, ...facts })).id as string,
    location: async (name: string, parentId?: string) =>
      (await post("/entities", { name, quantity: 1, entityTypeId: locationType, parentId })).id as string,
  };
}

/** Holds back every answer to `url` until it is released, and says when the first one was asked for. */
async function hold(page: Page, url: RegExp, fail = false) {
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  const asked = page.waitForRequest(url);
  asked.catch(() => {});
  await page.route(url, async route => {
    if (route.request().method() !== "GET") return route.fallback();
    await held;
    if (fail) await route.fulfill({ status: 500, json: { error: "held back" } });
    else await route.fallback();
  });
  return { release, asked };
}

/** Every request that would add something. */
function additions(page: Page) {
  const sent: Record<string, unknown>[] = [];
  page.on("request", call => {
    const path = new URL(call.url()).pathname;
    if (call.method() === "POST" && (path === `${APP}/entities` || path.endsWith("/create-item")))
      sent.push(call.postDataJSON());
  });
  return sent;
}

/** A page that needs little, with the app ready for its shortcuts. */
async function openProfile(page: Page) {
  await page.goto("/profile");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
}

async function openAdd(page: Page, name: "Item" | "Location" | "Tag") {
  await page.getByRole("button", { name: "Add", exact: true }).first().click();
  await page.getByRole("menuitem", { name, exact: true }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  return page.getByRole("dialog");
}

test("the add dialog says what it adds, has a type field, and starts at the name", async ({ page, request }) => {
  await setup(page, request);
  await page.goto("/profile");
  const dialog = await openAdd(page, "Item");
  await expect(dialog.getByRole("heading", { name: "Add item", exact: true })).toBeVisible();
  await expect(dialog.getByLabel(/^Item name/)).toBeFocused();
  await expect(dialog.getByText("Item type", { exact: true })).toBeVisible();
  await choose(dialog.getByRole("combobox", { name: "Item type" }), { label: "Location" });
  await expect(dialog.getByRole("heading", { name: "Add location", exact: true })).toBeVisible();
});

test("on a phone the add dialog opens without the keyboard", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await setup(page, request);
  await openProfile(page);
  await page.keyboard.press("Shift+Digit1");
  const name = page.getByRole("dialog").getByLabel(/^Item name/);
  await expect(name).toBeVisible();
  await expect(name).not.toBeFocused();
});

test.describe("adding before the form is ready", () => {
  async function withTemplate(page: Page, request: APIRequestContext, visit = true) {
    const data = await setup(page, request);
    const shelf = await data.location("Shelf");
    const template = await data.post("/templates", {
      name: "Bottle",
      defaultName: "Template name",
      defaultDescription: "Template description",
      defaultQuantity: 4,
      defaultLocationId: shelf,
      defaultTagIds: [],
      fields: [],
    });
    await page.addInitScript(id => localStorage.setItem("homebox:lastUsedTemplate", id), template.id as string);
    if (visit) await page.goto("/profile");
    return { ...data, shelf, url: new RegExp(`/api/v1/templates/${template.id}$`) };
  }

  test("adds once, with the defaults and with what was entered meanwhile", async ({ page, request }) => {
    const { shelf, url } = await withTemplate(page, request);
    const sent = additions(page);
    const template = await hold(page, url);
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("My bottle");
    await dialog.getByLabel(/^Item quantity/).fill("7");
    await dialog.getByLabel(/^Item description/).fill("My description");
    const add = dialog.getByRole("button", { name: "Add", exact: true });
    await add.click();
    await expect(dialog.getByRole("status").filter({ hasText: "Loading the defaults" })).toBeVisible();
    await expect(add).toBeDisabled();
    expect(sent).toEqual([]);
    template.release();
    await expect(page.getByRole("heading", { name: "My bottle", exact: true })).toBeVisible();
    expect(sent).toMatchObject([{ name: "My bottle", quantity: 7, description: "My description", parentId: shelf }]);
  });

  test("“Add and start another” is remembered as that", async ({ page, request }) => {
    const { url } = await withTemplate(page, request);
    const sent = additions(page);
    const template = await hold(page, url);
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("First bottle");
    await dialog.getByRole("button", { name: "Add and start another" }).click();
    template.release();
    await expect.poll(() => sent.length).toBe(1);
    // The dialog stays, with the template filled in for the next one.
    await expect(dialog.getByLabel(/^Item name/)).toHaveValue("Template name");
    expect(sent).toHaveLength(1);
  });

  test("a change, or closing the dialog, takes it back", async ({ page, request }) => {
    const { url } = await withTemplate(page, request);
    const sent = additions(page);
    const template = await hold(page, url);
    let dialog = await openAdd(page, "Item");
    await template.asked;
    const name = dialog.getByLabel(/^Item name/);
    const add = dialog.getByRole("button", { name: "Add", exact: true });
    await name.fill("Bottl");
    await add.click();
    await expect(add).toBeDisabled();
    await name.fill("Bottle");
    await expect(add).toBeEnabled();
    await add.click();
    await expect(add).toBeDisabled();
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    template.release();
    dialog = await openAdd(page, "Item");
    await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
    expect(sent).toEqual([]);
  });

  test("choosing a tag takes it back too", async ({ page, request }) => {
    const { post, url } = await withTemplate(page, request, false);
    await post("/tags", { name: "Camping", description: "", color: "" });
    const sent = additions(page);
    const template = await hold(page, url);
    await page.goto("/profile");
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("My bottle");
    await dialog.getByPlaceholder("Select tags").click();
    await expect(page.getByRole("option", { name: "Camping" })).toBeVisible();
    const add = page.locator('[role="dialog"] button[type="submit"]');
    await add.dispatchEvent("click");
    await expect(add).toBeDisabled();
    await page.getByRole("option", { name: "Camping" }).click();
    await expect(add).toBeEnabled();
    template.release();
    await expect(page.getByText("Using template: Bottle")).toBeVisible();
    expect(sent).toEqual([]);
  });

  test("what was entered while the parent of a subitem loads is kept", async ({ page, request }) => {
    const { item, shelf, url } = await withTemplate(page, request, false);
    const parent = await item("Box", { parentId: shelf });
    const sent = additions(page);
    await page.goto(`/item/${parent}`);
    await expect(page.getByRole("heading", { name: "Box", exact: true })).toBeVisible();
    await page.waitForLoadState("networkidle");
    const lookup = await hold(page, new RegExp(`/api/v1/entities/${parent}$`));
    const template = page.waitForRequest(url);
    await page.getByRole("button", { name: "Add subitem" }).click();
    const dialog = page.getByRole("dialog", { name: "Add subitem" });
    await lookup.asked;
    await dialog.getByLabel(/^Item name/).fill("Lid");
    await dialog.getByLabel(/^Item quantity/).fill("2");
    await dialog.getByLabel(/^Item description/).fill("Of the box");
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    expect(sent).toEqual([]);
    lookup.release();
    await template;
    await expect(page.getByRole("heading", { name: "Lid", exact: true })).toBeVisible();
    expect(sent).toMatchObject([{ name: "Lid", quantity: 2, description: "Of the box", parentId: parent }]);
  });

  test("a field set back to what it was is kept too", async ({ page, request }) => {
    const { url } = await withTemplate(page, request);
    const sent = additions(page);
    const template = await hold(page, url);
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("One bottle");
    await dialog.getByLabel(/^Item quantity/).fill("7");
    await dialog.getByLabel(/^Item quantity/).fill("1");
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    template.release();
    await expect.poll(() => sent.length).toBe(1);
    expect(sent).toMatchObject([{ name: "One bottle", quantity: 1, description: "Template description" }]);
  });

  test("a photo goes with the item it was chosen for", async ({ page, request }) => {
    const { url } = await withTemplate(page, request);
    // Photos are read once the test says so.
    await page.evaluate(() => {
      const read = FileReader.prototype.readAsDataURL;
      const waiting: (() => void)[] = [];
      FileReader.prototype.readAsDataURL = function (blob) {
        waiting.push(() => read.call(this, blob));
      };
      Object.assign(window, { readPhotos: () => waiting.splice(0).forEach(go => go()) });
    });
    const sent = additions(page);
    const uploads: string[] = [];
    page.on("request", call => {
      if (call.method() === "POST" && call.url().endsWith("/attachments")) uploads.push(call.url());
    });
    const template = await hold(page, url);
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("First bottle");
    const another = dialog.getByRole("button", { name: "Add and start another" });
    await another.click();
    await expect(another).toBeDisabled();
    await dialog.locator('input[type="file"]').setInputFiles({
      name: "bottle.png",
      mimeType: "image/png",
      buffer: Buffer.from(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
        "base64"
      ),
    });
    await expect(another).toBeEnabled();
    template.release();
    await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
    await another.click();
    await expect(another).toBeDisabled();
    expect(sent).toEqual([]);
    await page.evaluate(() => (window as unknown as { readPhotos: () => void }).readPhotos());
    await expect.poll(() => uploads.length).toBe(1);
    await expect(dialog.getByLabel(/^Item name/)).toHaveValue("Template name");
    await expect(dialog.getByText("bottle.png")).toHaveCount(0);
    expect(sent).toHaveLength(1);
  });

  test("a slow clipboard belongs to the item it was asked for", async ({ page, request }) => {
    await withTemplate(page, request, false);
    // A clipboard of the page's own, so the one of this computer stays out of it.
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", {
        value: { read: () => new Promise((_, reject) => Object.assign(window, { failClipboard: reject })) },
      });
    });
    await page.goto("/profile");
    const sent = additions(page);
    const dialog = await openAdd(page, "Item");
    await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
    await dialog.getByLabel(/^Item name/).fill("First bottle");
    await dialog.getByTestId("paste-image-button").click();
    const another = dialog.getByRole("button", { name: "Add and start another" });
    await another.click();
    await expect(another).toBeDisabled();
    expect(sent).toEqual([]);
    // Without the photo, it is up to the user again.
    await page.evaluate(() =>
      (window as unknown as { failClipboard: (error: Error) => void }).failClipboard(new Error())
    );
    await expect(another).toBeEnabled();
    expect(sent).toEqual([]);
    await another.click();
    await expect.poll(() => sent.length).toBe(1);
  });

  test("a clipboard that is still read does not hold up the form after a lookup", async ({ page, request }) => {
    await withTemplate(page, request, false);
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", {
        value: { read: () => new Promise((_, reject) => Object.assign(window, { failClipboard: reject })) },
      });
    });
    await page.goto("/profile");
    const sent = additions(page);
    const dialog = await openAdd(page, "Item");
    await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
    await dialog.getByLabel(/^Item name/).fill("Jam");
    await dialog.getByTestId("paste-image-button").click();
    await dialog.getByRole("button", { name: "Enter barcode", exact: true }).click();
    const lookup = page.getByRole("dialog", { name: "Import product" });
    await lookup.getByLabel("Product's barcode").fill("4006381333931");
    await lookup.getByRole("button", { name: "Use barcode only" }).click();
    await expect(dialog.getByLabel("Product barcode (optional)")).toHaveValue("4006381333931");
    await page.evaluate(() =>
      (window as unknown as { failClipboard: (error: Error) => void }).failClipboard(new Error())
    );
    await expect(page.getByText("read the clipboard")).toBeVisible();
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    await expect.poll(() => sent.length).toBe(1);
    expect(sent).toMatchObject([{ name: "Jam", productBarcode: "4006381333931" }]);
  });

  test("a tag that could not be made stops the item, also when the tag of the page arrives", async ({
    page,
    request,
  }) => {
    const { post } = await withTemplate(page, request, false);
    const tag = await post("/tags", { name: "Kitchen", description: "", color: "" });
    let known = false;
    await page.route(/\/api\/v1\/tags(\?.*)?$/, route =>
      route.request().method() !== "GET" || known ? route.fallback() : route.fulfill({ json: [] })
    );
    await page.goto(`/tag/${tag.id}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.waitForLoadState("networkidle");
    known = true;
    const list = await hold(page, /\/api\/v1\/tags(\?.*)?$/);
    let fail = () => {};
    const held = new Promise<void>(resolve => (fail = resolve));
    await page.route(/\/api\/v1\/tags$/, async route => {
      if (route.request().method() !== "POST") return route.fallback();
      await held;
      await route.fulfill({ status: 500, json: { error: "held back" } });
    });
    const sent = additions(page);
    const dialog = await openAdd(page, "Item");
    await list.asked;
    await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
    await dialog.getByLabel(/^Item name/).fill("First bottle");
    const asked = page.waitForRequest(call => call.method() === "POST" && call.url().endsWith("/tags"));
    await dialog.getByPlaceholder("Select tags").fill("Camping");
    await page.getByRole("option", { name: "Add Camping" }).click();
    await asked;
    const add = page.locator('[role="dialog"] button[type="submit"]');
    await add.dispatchEvent("click");
    await expect(add).toBeDisabled();
    list.release();
    await expect(page.locator('[role="dialog"]').getByText("Kitchen")).toBeVisible();
    await expect(add).toBeDisabled();
    fail();
    await expect(add).toBeEnabled();
    expect(sent).toEqual([]);
  });

  test("a new tag goes with the item it was made for", async ({ page, request }) => {
    await withTemplate(page, request);
    const sent = additions(page);
    const dialog = await openAdd(page, "Item");
    await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
    await dialog.getByLabel(/^Item name/).fill("First bottle");
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    await page.route(/\/api\/v1\/tags$/, async route => {
      if (route.request().method() === "POST") await held;
      await route.fallback();
    });
    const asked = page.waitForRequest(call => call.method() === "POST" && call.url().endsWith("/tags"));
    await dialog.getByPlaceholder("Select tags").fill("Camping");
    await page.getByRole("option", { name: "Add Camping" }).click();
    await asked;
    const another = page.locator('[role="dialog"] button', { hasText: "Add and start another" });
    await another.dispatchEvent("click");
    await expect(another).toBeDisabled();
    expect(sent).toEqual([]);
    release();
    await expect.poll(() => sent.length).toBe(1);
    expect(sent[0]).toMatchObject({ name: "First bottle", tagIds: [expect.any(String)] });
    await expect(dialog.getByLabel(/^Item name/)).toHaveValue("Template name");
    await expect(dialog.getByText("Camping")).toHaveCount(0);
  });

  test("what was cleared stays empty after a lookup", async ({ page, request }) => {
    const { url } = await withTemplate(page, request);
    const sent = additions(page);
    const template = await hold(page, url);
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("Jam");
    await dialog.getByLabel(/^Item description/).fill("Sweet");
    await dialog.getByLabel(/^Item description/).fill("");
    await dialog.getByRole("button", { name: "Enter barcode", exact: true }).click();
    const lookup = page.getByRole("dialog", { name: "Import product" });
    await lookup.getByLabel("Product's barcode").fill("4006381333931");
    await lookup.getByRole("button", { name: "Use barcode only" }).click();
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    template.release();
    await expect.poll(() => sent.length).toBe(1);
    expect(sent).toMatchObject([{ name: "Jam", description: "", productBarcode: "4006381333931" }]);
  });

  test("a barcode brought by a lookup is not lost when another template is chosen", async ({ page, request }) => {
    const { post, url } = await withTemplate(page, request);
    await post("/templates", { name: "Jar", defaultQuantity: 1, defaultTagIds: [], fields: [] });
    const sent = additions(page);
    const template = await hold(page, url);
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("Jam");
    await dialog.getByRole("button", { name: "Enter barcode", exact: true }).click();
    const lookup = page.getByRole("dialog", { name: "Import product" });
    await lookup.getByLabel("Product's barcode").fill("4006381333931");
    await lookup.getByRole("button", { name: "Use barcode only" }).click();
    // The first template is asked for again, and never arrives.
    await dialog.getByRole("combobox", { name: "Apply a template" }).click();
    await page.getByRole("option", { name: "Jar" }).click();
    await expect(dialog.getByText("Using template: Jar")).toBeVisible();
    await expect(dialog.getByLabel("Product barcode (optional)")).toHaveValue("4006381333931");
    await choosePlace(page, dialog, "Shelf");
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    await expect.poll(() => sent.length).toBe(1);
    expect(sent).toMatchObject([{ name: "Jam", productBarcode: "4006381333931" }]);
    template.release();
  });

  test("nothing is added when a default does not load", async ({ page, request }) => {
    const { url } = await withTemplate(page, request);
    const sent = additions(page);
    const template = await hold(page, url, true);
    const dialog = await openAdd(page, "Item");
    await template.asked;
    await dialog.getByLabel(/^Item name/).fill("My bottle");
    await dialog.getByLabel(/^Item quantity/).fill("7");
    const add = dialog.getByRole("button", { name: "Add", exact: true });
    await add.click();
    await expect(add).toBeDisabled();
    template.release();
    await expect(page.getByText("Not everything this form starts with could be loaded")).toBeVisible();
    await expect(add).toBeEnabled();
    await expect(dialog.getByLabel(/^Item name/)).toHaveValue("My bottle");
    await expect(dialog.getByLabel(/^Item quantity/)).toHaveValue("7");
    expect(sent).toEqual([]);
  });
});

test("an item added on a tag's page has the tag, also when the tags come late", async ({ page, request }) => {
  const data = await setup(page, request);
  const shelf = await data.location("Shelf");
  const tag = await data.post("/tags", { name: "Camping", description: "", color: "" });
  const sent = additions(page);
  const tags = await hold(page, /\/api\/v1\/tags(\?.*)?$/);
  await page.goto(`/tag/${tag.id}`);
  const dialog = await openAdd(page, "Item");
  await dialog.getByLabel(/^Item name/).fill("Tent");
  await choosePlace(page, dialog, "Shelf");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  expect(sent).toEqual([]);
  tags.release();
  await expect.poll(() => sent.length).toBe(1);
  expect(sent).toMatchObject([{ name: "Tent", parentId: shelf, tagIds: [tag.id] }]);
});

test("a tag that is newer than the list of tags is added too", async ({ page, request }) => {
  const data = await setup(page, request);
  const shelf = await data.location("Shelf");
  const tag = await data.post("/tags", { name: "Camping", description: "", color: "" });
  let fresh = false;
  await page.route(/\/api\/v1\/tags(\?.*)?$/, route =>
    route.request().method() !== "GET" || fresh ? route.fallback() : route.fulfill({ json: [] })
  );
  await page.goto(`/tag/${tag.id}`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.waitForLoadState("networkidle");
  fresh = true;
  const sent = additions(page);
  const dialog = await openAdd(page, "Item");
  await dialog.getByLabel(/^Item name/).fill("Tent");
  await choosePlace(page, dialog, "Shelf");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect.poll(() => sent.length).toBe(1);
  expect(sent).toMatchObject([{ name: "Tent", parentId: shelf, tagIds: [tag.id] }]);
});

test("an item is not added without the tag of the page it was started from", async ({ page, request }) => {
  const data = await setup(page, request);
  await data.location("Shelf");
  const tag = await data.post("/tags", { name: "Camping", description: "", color: "" });
  await page.route(/\/api\/v1\/tags(\?.*)?$/, route =>
    route.request().method() === "GET" ? route.fulfill({ json: [] }) : route.fallback()
  );
  await page.goto(`/tag/${tag.id}`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.waitForLoadState("networkidle");
  const sent = additions(page);
  const list = await hold(page, /\/api\/v1\/tags(\?.*)?$/);
  let dialog = await openAdd(page, "Item");
  await list.asked;
  await dialog.getByLabel(/^Item name/).fill("Tent");
  const add = () => dialog.getByRole("button", { name: "Add", exact: true });
  await add().click();
  await expect(add()).toBeDisabled();
  list.release();
  await expect(page.getByText("Not everything this form starts with could be loaded")).toBeVisible();
  await expect(add()).toBeEnabled();
  expect(sent).toEqual([]);

  // What an earlier dialog still waits for does not hold up the next one.
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  const first = await hold(page, /\/api\/v1\/tags(\?.*)?$/);
  dialog = await openAdd(page, "Item");
  await first.asked;
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await page.route(/\/api\/v1\/tags(\?.*)?$/, route =>
    route.request().method() === "GET" ? route.fulfill({ json: [tag] }) : route.fallback()
  );
  dialog = await openAdd(page, "Item");
  await dialog.getByLabel(/^Item name/).fill("Tent");
  await choosePlace(page, dialog, "Shelf");
  await add().click();
  await expect.poll(() => sent.length).toBe(1);
  expect(sent).toMatchObject([{ name: "Tent", tagIds: [tag.id] }]);
  first.release();
});

test("a location is added to the location of the page, also when that is new", async ({ page, request }) => {
  const data = await setup(page, request);
  await data.location("Shelf");
  const attic = await data.location("Attic");
  // The app's own list is without the new location until the dialog is open and had it.
  let opened = false;
  const answers = { stale: 0, fresh: 0 };
  await page.route(/\/api\/v1\/entities\?.*isLocation=true/, async route => {
    // The copy for offline use is not what the dialog reads.
    if (route.request().method() !== "GET" || route.request().headers()["x-hb-network-only"]) return route.fallback();
    const fresh = opened && answers.stale > 0;
    answers[fresh ? "fresh" : "stale"]++;
    const response = await route.fetch();
    const body = await response.json();
    const items = body.items.filter((entry: { id: string }) => fresh || entry.id !== attic);
    const total = body.total - (body.items.length - items.length);
    await route.fulfill({ response, json: { ...body, items, total } });
  });
  await page.goto(`/location/${attic}`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.waitForLoadState("networkidle");
  opened = true;
  const sent = additions(page);
  const dialog = await openAdd(page, "Location");
  await dialog.getByLabel(/^Location name/).fill("Corner");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect.poll(() => sent.length).toBe(1);
  expect(sent).toMatchObject([{ name: "Corner", parentId: attic }]);
  expect(answers.stale).toBeGreaterThan(0);
  expect(answers.fresh).toBeGreaterThan(0);
  await page.unrouteAll({ behavior: "ignoreErrors" });
});

test("a cancelled item leaves nothing behind for the next one", async ({ page, request }) => {
  await setup(page, request);
  await openProfile(page);
  for (const round of [1, 2]) {
    const dialog = await openAdd(page, "Item");
    const quantity = dialog.getByLabel(/^Item quantity/);
    await expect(quantity, `round ${round}`).toHaveValue("1");
    await quantity.fill("7");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  }
});

async function choosePlace(page: Page, dialog: Locator, name: string) {
  await dialog.getByRole("combobox", { name: "Parent location" }).click();
  await page.getByPlaceholder("Search locations").fill(name);
  await page.getByRole("option", { name: new RegExp(name) }).click();
}

test("an item type dialog opened right after loading stays open", async ({ page, request }) => {
  const data = await setup(page, request);
  const groups = await hold(page, /\/api\/v1\/groups\/all$/);
  await page.goto("/collection/entity-types");
  await groups.asked;
  await page.locator("main").getByRole("button", { name: "Add", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("They get a page of their own among the locations")).toBeVisible();
  await dialog.getByLabel(/^Name/).fill("Tool");
  const current = () => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"));
  expect(await current()).toBeFalsy();
  groups.release();
  await expect.poll(current).toBeTruthy();
  await expect(dialog.getByLabel(/^Name/)).toHaveValue("Tool");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toBeHidden();
  const types = (await data.get("/entity-types")) as { name: string }[];
  expect(types.filter(type => type.name === "Tool")).toHaveLength(1);
});

test("a file opened right after loading can be deleted", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.item("Drill");
  const saved = await request.post(`${APP}/entities/${id}/attachments`, {
    headers: data.headers,
    multipart: {
      file: { name: "manual.txt", mimeType: "text/plain", buffer: Buffer.from("Tighten to 20 Nm") },
      type: "manual",
      name: "manual.txt",
    },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  const groups = await hold(page, /\/api\/v1\/groups\/all$/);
  await page.goto("/attachment-search");
  await groups.asked;
  await page.getByRole("button", { name: "View text file" }).click();
  const dialog = page.getByRole("dialog", { name: "manual.txt" });
  await expect(dialog).toBeVisible();
  groups.release();
  await expect.poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBeTruthy();
  await dialog.getByRole("button", { name: "Delete" }).click();
  await page.getByRole("button", { name: "Delete attachment" }).click();
  await expect(page.getByText("Attachment deleted")).toBeVisible();
  expect((await data.get(`/entities/${id}`)).attachments).toEqual([]);
});

test("the print menu says why there is no printing with one click", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.item("Drill");
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), labelPrinting: true } });
  });
  await page.goto(`/item/${id}`);
  await page.getByRole("button", { name: "More print options" }).click();
  await expect(page.getByText("To print with one click, set a default template.")).toBeVisible();
  await expect(page.getByText("not set up to print")).toHaveCount(0);
});

test("the item header names the item once and shows its controls", async ({ page, request }) => {
  const data = await setup(page, request);
  const cellar = await data.location("Cellar");
  const shelf = await data.location("Shelf", cellar);
  const id = await data.item("Drill", { parentId: shelf });
  await page.goto(`/item/${id}`);
  const header = page.locator("[data-page-header]");
  const crumbs = header.getByRole("navigation").first();
  await expect(crumbs.getByRole("link")).toHaveText(["Cellar", "Shelf"]);
  await expect(crumbs).not.toContainText("Drill");
  await expect(header).not.toContainText(" - ");
  const more = page.getByRole("button", { name: "Increase quantity" });
  expect(await more.evaluate(button => getComputedStyle(button.parentElement!).opacity)).toBe("1");
  // On a phone the actions fit one row.
  await page.setViewportSize({ width: 375, height: 844 });
  const top = async (name: string) =>
    Math.round((await header.getByRole("button", { name, exact: true }).boundingBox())!.y);
  await expect.poll(async () => (await top("More actions")) - (await top("Enrich"))).toBe(0);
});

test("the item header gives the name, the paths and the tags the whole width", async ({
  page,
  request,
  browserName,
}) => {
  // Many widths and text sizes, each with a load of its own.
  test.setTimeout(150_000);
  const data = await setup(page, request);
  // Too long for one line on a phone, whatever the font.
  const workshop = await data.location("Workshop in the basement");
  const storage = await data.location("Storage shelves", workshop);
  const carton = await data.location("Parts carton", await data.location("Bin A", storage));
  const tower = await data.item("Desktop PC tower", { parentId: storage });
  const tagIds: string[] = [];
  for (const name of ["Computer parts", "Spares", "Needs testing"]) {
    tagIds.push((await data.post("/tags", { name, color: "", icon: "", description: "" })).id);
  }
  const id = await data.item("Example desktop motherboard (Rev 1.03)", { parentId: tower, tagIds });
  const saved = await request.put(`${APP}/entities/${id}`, {
    headers: data.headers,
    data: { ...(await data.get(`/entities/${id}`)), parentId: tower, tagIds, locationId: carton },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();

  const header = page.locator("[data-page-header]");
  const own = header.getByRole("navigation", { name: "Location" });
  const tags = header.getByRole("list", { name: "Tags" }).getByRole("link");
  const open = async (path: string, width: number, fontSize = "") => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(path);
    await page.evaluate(size => (document.documentElement.style.fontSize = size), fontSize);
    await expect(header.getByRole("button", { name: "More actions" })).toBeVisible();
  };
  /** Where the parts of the header are, and what is wrong with them. */
  const layout = () =>
    header.evaluate(element => {
      const lines = (part: Element) =>
        Math.round(part.getBoundingClientRect().height / parseFloat(getComputedStyle(part).lineHeight));
      const actions = element.querySelector("[data-page-actions]")!;
      const within = element.getBoundingClientRect();
      const wrong: string[] = [];
      const controls = [...element.querySelectorAll<HTMLElement>("a, button")].filter(control =>
        control.checkVisibility({ visibilityProperty: true })
      );
      const name = (control: HTMLElement) => control.getAttribute("aria-label") || control.innerText.trim();
      for (const control of controls) {
        const box = control.getBoundingClientRect();
        if (box.left < within.left - 1 || box.right > within.right + 1) wrong.push(`cut off: ${name(control)}`);
      }
      // The two halves of the print button share an edge.
      const buttons = controls.filter(control => actions.contains(control));
      for (const [index, one] of buttons.entries()) {
        const a = one.getBoundingClientRect();
        for (const other of buttons.slice(index + 1)) {
          const b = other.getBoundingClientRect();
          const overlap = Math.min(a.right, b.right) - Math.max(a.left, b.left);
          const height = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
          if (overlap > 0.5 && height > 0.5) wrong.push(`overlap: ${name(one)} and ${name(other)}`);
        }
      }
      for (const part of [actions, ...element.querySelectorAll("nav")]) {
        const over = part.scrollWidth - part.clientWidth;
        if (over > 1) wrong.push(`too wide by ${over}: ${part.tagName}`);
      }
      const pin = element.querySelector("[data-own-location] > svg")!.getBoundingClientRect();
      const path = element.querySelector("[data-own-location] nav")!;
      const line = parseFloat(getComputedStyle(path).lineHeight);
      const centre = (pin.top + pin.bottom) / 2 - path.getBoundingClientRect().top;
      return {
        wrong,
        // One height, with a border or without.
        heights: [...new Set(buttons.map(button => button.getBoundingClientRect().height))],
        titleLines: lines(element.querySelector("h1")!),
        tagRows: new Set([...element.querySelectorAll<HTMLElement>("ul[role=list] > li")].map(tag => tag.offsetTop))
          .size,
        pathLines: lines(path),
        pinOnFirstLine: centre > 0 && centre < line,
        actionsBelow:
          actions.getBoundingClientRect().top >= actions.previousElementSibling!.getBoundingClientRect().bottom,
      };
    });

  for (const width of [1440, 1280]) {
    await open(`/item/${id}`, width);
    await expect(own.getByRole("link")).toHaveText([
      "Workshop in the basement",
      "Storage shelves",
      "Bin A",
      "Parts carton",
    ]);
    await expect(tags).toHaveCount(3);
    await expect(header.getByRole("button", { name: /^Show (all|fewer)/ })).toHaveCount(0);
    expect(await layout(), `at ${width}`).toEqual({
      wrong: [],
      heights: [36],
      titleLines: 1,
      tagRows: 1,
      pathLines: 1,
      pinOnFirstLine: true,
      actionsBelow: true,
    });
  }
  // Every action is there, in this order for the keyboard.
  const names = ["Edit", "Enrich", "Print label", "More print options", "Find box", "Show QR code", "Add subitem"];
  await header.getByRole("link", { name: "Edit", exact: true }).focus();
  for (const name of [...names.slice(1), "More actions"]) {
    await page.keyboard.press(browserName === "webkit" ? "Alt+Tab" : "Tab");
    await expect(header.getByRole(name === "Find box" ? "link" : "button", { name, exact: true })).toBeFocused();
  }

  // Narrower, and with larger text, everything wraps inside the header.
  for (const [width, fontSize] of [
    [820, ""],
    [640, ""],
    [390, ""],
    [390, "32px"],
    [320, "32px"],
  ] as const) {
    await open(`/item/${id}`, width, fontSize);
    await expect(own.getByRole("link")).toHaveCount(4);
    await expect(tags.first()).toBeVisible();
    const found = await layout();
    expect(found.wrong, `at ${width} ${fontSize}`).toEqual([]);
    expect(found.actionsBelow, `at ${width} ${fontSize}`).toBe(true);
    // The pin stays beside the first line of a path that takes more than one.
    expect(found.pinOnFirstLine, `at ${width} ${fontSize}`).toBe(true);
    if (width <= 390) expect(found.pathLines, `at ${width} ${fontSize}`).toBeGreaterThan(1);
    for (const name of [...names, "More actions"]) {
      await expect(
        header.getByRole(/^(Edit|Find box)$/.test(name) ? "link" : "button", { name, exact: true })
      ).toBeVisible();
    }
  }

  // What the actions open stays on the page: beside the sidebar, and on a small screen with large text.
  const opened = async (name: string, role: "menu" | "dialog") => {
    await header.getByRole("button", { name, exact: true }).click();
    const panel = page.getByRole(role);
    await expect(panel).toBeVisible();
    // The opening animation moves and scales it.
    await expect.poll(() => panel.evaluate(element => element.getAnimations().length)).toBe(0);
    const found = await panel.evaluate(element => {
      const box = element.getBoundingClientRect();
      const from = document.querySelector("[data-page-header]")!.getBoundingClientRect().left;
      const cut = [...element.querySelectorAll<HTMLElement>("a, button, [role=menuitem], [role=radio], img, p")]
        .filter(part => {
          const { left, right } = part.getBoundingClientRect();
          return left < -1 || right > innerWidth + 1;
        })
        .map(part => part.innerText || part.tagName);
      return { overSidebar: box.left < from - 1, outside: box.left < -1 || box.right > innerWidth + 1, cut };
    });
    await page.keyboard.press("Escape");
    await expect(panel).toHaveCount(0);
    return found;
  };
  const inPlace = { overSidebar: false, outside: false, cut: [] };
  for (const path of [`/item/${id}`, `/location/${carton}`]) {
    for (const width of [1280, 1024]) {
      await open(path, width);
      expect(await opened("More print options", "menu"), `${path} at ${width}`).toEqual(inPlace);
      expect(await opened("More actions", "menu"), `${path} at ${width}`).toEqual(inPlace);
    }
    await open(path, 320, "32px");
    for (const [name, role] of [
      ["More print options", "menu"],
      ["More actions", "menu"],
      ["Show QR code", "dialog"],
    ] as const) {
      const { outside, cut } = await opened(name, role);
      expect({ outside, cut }, `${path}: ${name} with large text`).toEqual({ outside: false, cut: [] });
    }
  }
  // With the sidebar beside them and large text, the labels wrap inside their buttons.
  await open(`/item/${id}`, 820, "32px");
  // The paths have a few letters' width left there, which is not what this is about.
  expect((await layout()).wrong.filter(what => !what.endsWith("NAV"))).toEqual([]);

  // A location has the same actions in the same place.
  await open(`/location/${carton}`, 1280);
  await expect(header.getByRole("heading", { level: 1 })).toHaveText("Parts carton");
  const place = await header.evaluate(element => {
    const actions = element.querySelector("[data-page-actions]")!;
    const title = element.querySelector("h1")!;
    return {
      below: actions.getBoundingClientRect().top >= actions.previousElementSibling!.getBoundingClientRect().bottom,
      lines: Math.round(title.getBoundingClientRect().height / parseFloat(getComputedStyle(title).lineHeight)),
    };
  });
  expect(place).toEqual({ below: true, lines: 1 });
});

test.describe("the edit form", () => {
  const facts = {
    description: "**Strong**",
    serialNumber: "SN-1",
    modelNumber: "M-1",
    manufacturer: "Acme",
    notes: "A note",
    insured: true,
    purchaseFrom: "Shop",
    purchasePrice: 12.5,
    purchaseDate: "2024-02-03",
    warrantyExpires: "2031-04-05",
    warrantyDetails: "Two years",
  };

  async function filled(page: Page, request: APIRequestContext) {
    const data = await setup(page, request);
    const shelf = await data.location("Shelf");
    const id = await data.item("Drill", { parentId: shelf });
    const item = await data.get(`/entities/${id}`);
    const saved = await request.put(`${APP}/entities/${id}`, {
      headers: data.headers,
      data: { ...item, ...facts, parentId: shelf, tagIds: [] },
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
    return { ...data, id };
  }

  test("shows what is edited and nothing of the item page", async ({ page, request }) => {
    const { id } = await filled(page, request);
    await page.goto(`/item/${id}`);
    await expect(page.getByRole("tab", { name: "Overview" })).toBeVisible();
    await page.getByRole("link", { name: "Edit", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Edit Drill", exact: true })).toBeVisible();
    await expect(page.getByRole("link", { name: "Back to Drill" })).toBeVisible();
    await expect(page.getByRole("tab")).toHaveCount(0);
    for (const name of ["More actions", "Add subitem", "Show QR code"])
      await expect(page.getByRole("button", { name })).toHaveCount(0);
    // The first field is the name.
    const first = page.getByRole("region", { name: "Edit details" }).locator("input").first();
    await expect(first).toHaveValue("Drill");
  });

  for (const width of [1440, 390])
    test(`has every label above its field at ${width} px`, async ({ page, request }) => {
      await page.setViewportSize({ width, height: 900 });
      const { id } = await filled(page, request);
      await page.goto(`/item/${id}/edit`);
      await page.getByRole("button", { name: "Open all sections" }).click();
      await expect(page.locator("#edit-purchaseDate input")).toBeVisible();
      const wrong = await page.locator('[id^="edit-"]:has(label):not(:has([role="checkbox"]))').evaluateAll(fields =>
        fields.flatMap(field => {
          const label = field.querySelector("label")!.getBoundingClientRect();
          const input = field.querySelector("input, textarea, [role=combobox]")!.getBoundingClientRect();
          return label.bottom <= input.top + 1 && Math.abs(label.left - input.left) < 8 ? [] : [field.id];
        })
      );
      expect(wrong).toEqual([]);
      // A date looks like the other fields.
      const look = (selector: string) =>
        page.locator(selector).evaluate(element => {
          const { fontFamily, fontSize, height, borderColor } = getComputedStyle(element);
          return { fontFamily, fontSize, height, borderColor };
        });
      expect(await look("#edit-purchaseDate input")).toEqual(await look("#edit-purchaseFrom input"));
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    });

  test("opened and saved again leaves the item as it was", async ({ page, request }) => {
    const { id, get } = await filled(page, request);
    const before = await get(`/entities/${id}`);
    await page.goto(`/item/${id}/edit`);
    await page.getByRole("button", { name: "Open all sections" }).click();
    await expect(page.locator("#edit-purchaseDate input")).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Drill", exact: true })).toBeVisible();
    const after = await get(`/entities/${id}`);
    expect({ ...after, updatedAt: "" }).toEqual({ ...before, updatedAt: "" });
  });
});

test("on a phone a message leaves the buttons of a dialog free", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await setup(page, request);
  await page.route("**/api/v1/tags", route =>
    route.request().method() === "POST" ? route.fulfill({ status: 500, json: { error: "no" } }) : route.fallback()
  );
  await openProfile(page);
  await page.keyboard.press("Shift+Digit3");
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel(/^Tag name/).fill("Camping");
  const add = dialog.getByRole("button", { name: "Add", exact: true });
  await add.click();
  const toast = page.locator("[data-sonner-toast]").first();
  await expect(toast).toBeVisible();
  await expect(add).toBeEnabled();
  await expect(async () => {
    const [message, button, field] = await Promise.all([
      toast.boundingBox(),
      add.boundingBox(),
      dialog.getByLabel(/^Tag name/).boundingBox(),
    ]);
    expect(message!.y + message!.height).toBeLessThan(field!.y);
    expect(message!.y + message!.height).toBeLessThan(button!.y);
  }).toPass();
  // The text of every kind of message can be read on its own background.
  const contrast = await toast.evaluate(element => {
    const channel = (value: number) => (value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
    const light = (color: string) => {
      const [r, g, b] = color.match(/[\d.]+/g)!.map(value => channel(Number(value) / 255));
      return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
    };
    return ["success", "info", "warning", "error"].map(kind => {
      element.setAttribute("data-type", kind);
      element.setAttribute("style", "transition: none");
      const style = getComputedStyle(element);
      const [a, b] = [light(style.color), light(style.backgroundColor)].sort((x, y) => y - x);
      return (a! + 0.05) / (b! + 0.05);
    });
  });
  for (const ratio of contrast) expect(ratio).toBeGreaterThanOrEqual(4.5);
});

test("a list opened right away in an add dialog stays open", async ({ page, request }) => {
  const data = await setup(page, request);
  await data.post("/tags", { name: "Camping", description: "", color: "" });
  await openProfile(page);
  for (const [kind, name, list] of [
    ["Item", /^Item name/, "Parent location"],
    ["Tag", /^Tag name/, "Parent tag"],
  ] as const) {
    const dialog = await openAdd(page, kind);
    await expect(dialog.getByLabel(name)).toBeFocused();
    await dialog.getByRole("combobox", { name: list }).click();
    const search = page.locator("input:focus");
    await expect(search).toHaveAttribute("placeholder", /./);
    // Long enough for the menu that opened the dialog to be gone.
    await page.waitForTimeout(400);
    await expect(search).toHaveAttribute("placeholder", /./);
    // Escape closes the list first, and only then the dialog.
    await page.keyboard.press("Escape");
    await expect(search).toHaveCount(0);
    await expect(dialog.getByRole("combobox", { name: list })).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  }
});

test("the icons of a tag have names, and none is chosen by its label", async ({ page, request }) => {
  await setup(page, request);
  await page.goto("/profile");
  const dialog = await openAdd(page, "Tag");
  const icons = dialog.getByRole("group", { name: "Tag icon" });
  const names = await icons
    .getByRole("button")
    .evaluateAll(buttons => buttons.map(button => button.getAttribute("aria-label") ?? ""));
  expect(names.length).toBeGreaterThan(10);
  expect(new Set(names).size).toBe(names.length);
  expect(names.filter(name => !/^[A-Z][a-z ]+$/.test(name))).toEqual([]);
  await dialog.getByText("Tag icon", { exact: true }).click();
  await expect(icons.locator('[aria-pressed="true"]')).toHaveCount(0);
});

test("the quick menu finds a page by its name", async ({ page, request }) => {
  await setup(page, request);
  await openProfile(page);
  await page.keyboard.press("Control+Backquote");
  await expect(page.getByRole("dialog", { name: "Quick menu" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog", { name: "Quick menu" })).toBeHidden();
  await page.keyboard.press("Control+Backquote");
  const menu = page.getByRole("dialog", { name: "Quick menu" });
  await menu.getByPlaceholder("Search pages and actions").fill("warran");
  await expect(menu.getByRole("option")).toHaveText(["Warranties"]);
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/warranties$/);
});

test("Quick add names a problem once its field was left", async ({ page, request }) => {
  await setup(page, request);
  await page.goto("/quick-add");
  const name = page.getByLabel("Base name");
  await expect(name).not.toHaveAttribute("aria-invalid", "true");
  await name.focus();
  await page.keyboard.press("Tab");
  await expect(name).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByLabel("Next number")).not.toHaveAttribute("aria-invalid", "true");
  // Looking into the list of locations is not leaving the field.
  const place = page.getByRole("combobox", { name: "Parent location", includeHidden: true });
  await place.click();
  await expect(page.locator("input:focus")).toHaveAttribute("placeholder", /./);
  await expect(place).not.toHaveAttribute("aria-invalid", "true");
  // An empty part of the page: the list may cover the other fields.
  // It listens for clicks outside a moment after it has opened.
  await expect(async () => {
    await page.mouse.click(1270, 700);
    await expect(place).toHaveAttribute("aria-expanded", "false", { timeout: 500 });
  }).toPass();
  await expect(place).toHaveText("Select a location");
  await expect(place).toHaveAttribute("aria-invalid", "true");
});

test("Quick add says what is missing where it is missing", async ({ page, request }) => {
  await setup(page, request);
  await page.goto("/quick-add");
  const start = page.getByRole("button", { name: "Start session" });
  await page.getByLabel("Next number").fill("1.5");
  await start.click();
  const name = page.getByLabel("Base name");
  await expect(name).toBeFocused();
  for (const field of [name, page.getByLabel("Next number"), page.getByRole("combobox", { name: "Parent location" })]) {
    await expect(field).toHaveAttribute("aria-invalid", "true");
    await expect(field).toHaveAccessibleDescription(/\S/);
  }
  await name.fill("Box");
  await expect(name).not.toHaveAttribute("aria-invalid", "true");
});
