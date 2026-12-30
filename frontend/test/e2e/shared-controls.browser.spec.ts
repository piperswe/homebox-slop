import { expect, test, type Locator, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.describe.configure({ timeout: 180_000 });

const PIXEL = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64"
);

// A collection of its own. Sign-up is rate limited per address, so wait a turn.
async function registerAndLogin(page: Page) {
  const email = `controls-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Controls Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

async function post(page: Page, path: string, data: object): Promise<string> {
  const response = await page.request.post(`/api/v1${path}`, { data });
  expect(response.ok(), path).toBe(true);
  return (await response.json()).id;
}

async function fixture(page: Page) {
  const group = await (await page.request.get("/api/v1/groups")).json();
  const cables = await page.request.put("/api/v1/groups", {
    data: { name: group.name, currency: group.currency, cablesEnabled: true },
  });
  expect(cables.ok()).toBe(true);
  const types: { id: string; isLocation: boolean }[] = await (await page.request.get("/api/v1/entity-types")).json();
  const place = types.find(type => type.isLocation)!.id;
  const location = await post(page, "/entities", { name: "Test shed", quantity: 1, entityTypeId: place });
  const item = await post(page, "/entities", { name: "Test drill", quantity: 1, parentId: location });
  const many = await post(page, "/entities", { name: "Test screws", quantity: 48, parentId: location });
  const tag = await post(page, "/tags", { name: "Test tag", description: "", color: "" });
  const template = await post(page, "/templates", {
    name: "Test template",
    description: "",
    notes: "",
    defaultName: "",
    defaultDescription: "",
    defaultManufacturer: "",
    defaultModelNumber: "",
    defaultWarrantyDetails: "",
    defaultQuantity: 1,
    fields: [],
  });
  await post(page, `/entities/${item}/maintenance`, {
    name: "Test oiling",
    description: "",
    scheduledDate: "2026-01-05",
    completedDate: null,
    cost: "0",
  });
  return { location, item, many, tag, template };
}

/** The solid primary buttons of a page or dialog. One that shows a chosen state is not an action. */
const primaries = (page: Page, area = page.locator("#main-content")) =>
  area.evaluate(main => {
    const probe = document.body.appendChild(document.createElement("div"));
    probe.className = "bg-primary";
    const primary = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return [...main.querySelectorAll<HTMLElement>("button, a")]
      .filter(e => e.getBoundingClientRect().width > 1 && getComputedStyle(e).backgroundColor === primary)
      .filter(
        e => !e.matches("[aria-pressed], [aria-current], [aria-checked], [role=tab], [role=checkbox], [role=switch]")
      )
      .map(e => e.getAttribute("aria-label") || e.textContent?.trim() || e.outerHTML.slice(0, 80));
  });

test("each view has at most one primary button", async ({ page }) => {
  await registerAndLogin(page);
  const ids = await fixture(page);
  const expected: Record<string, string[]> = {
    "/home": [],
    "/search": ["Search"],
    "/locations": ["Add"],
    "/tags": ["Add"],
    "/templates": ["Add"],
    "/cables": [],
    "/maintenance": ["Add"],
    "/warranties": [],
    "/insurance": [],
    "/value": ["Export CSV"],
    "/attachment-search": ["Search attachments"],
    "/label-templates": ["Add template"],
    "/profile": [],
    "/collection/members": ["Add invite"],
    "/collection/invites": ["Add invite"],
    "/collection/notifiers": ["Add"],
    "/collection/settings": ["Save"],
    "/collection/entity-types": ["Add"],
    "/collection/tools": [],
    [`/item/${ids.item}`]: ["Edit"],
    [`/item/${ids.item}?tab=attachments`]: ["Edit"],
    [`/item/${ids.item}?tab=maintenance`]: ["Edit"],
    [`/item/${ids.item}/edit`]: ["Save"],
    [`/location/${ids.location}`]: ["Add item"],
    [`/location/${ids.location}/edit`]: ["Save"],
    [`/tag/${ids.tag}`]: ["Edit"],
    [`/template/${ids.template}`]: ["Add item"],
  };
  for (const [path, names] of Object.entries(expected)) {
    await page.goto(path);
    await expect(page.locator("#main-content").getByRole("heading").first()).toBeVisible();
    await expect.poll(() => primaries(page), path).toEqual(names);
  }
});

test("the primary button moves on with the steps of a dialog or page", async ({ page }) => {
  await registerAndLogin(page);
  await fixture(page);
  await page.route("**/api/v1/products/search-from-barcode*", route =>
    route.fulfill({
      json: ["Test lamp", "Test lamp, white"].map(name => ({
        barcode: "4006381333931",
        imageBase64: "",
        imageURL: "",
        item: { name, quantity: 1 },
        manufacturer: "",
        modelNumber: "",
        notes: "",
        search_engine_name: "example.com",
      })),
    })
  );
  await page.goto("/search");
  await page.getByRole("button", { name: "Add", exact: true }).first().click();
  await page.getByRole("menuitem", { name: "Item", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Enter barcode" }).click();
  const dialog = page.getByRole("dialog", { name: "Import product" });
  await expect(dialog).toBeVisible();
  const consent = dialog.getByRole("button", { name: "Enable product lookups" });
  await expect(consent).toBeVisible();
  await expect.poll(() => primaries(page, dialog)).toEqual(["Search product"]);
  await consent.click();
  await expect(consent).toHaveCount(0);
  await dialog.getByRole("textbox").fill("4006381333931");
  await dialog.getByRole("button", { name: "Search product" }).click();
  await expect(dialog.getByText("Test lamp, white")).toBeVisible();
  await expect.poll(() => primaries(page, dialog)).toEqual(["Import selected"]);

  await page.goto("/quick-add");
  await page.getByLabel("Base name").fill("Test box");
  await page.getByRole("combobox", { name: "Parent location" }).click();
  await page.getByRole("option", { name: "Test shed" }).click();
  await page.getByRole("button", { name: "Start session" }).click();
  const photo = page.getByTestId("quick-add-library");
  await expect(photo).toBeAttached();
  await expect.poll(() => primaries(page)).toEqual([expect.stringMatching(/^Take photo/)]);
  await photo.setInputFiles({
    name: "photo.png",
    mimeType: "image/png",
    buffer: PIXEL,
  });
  await expect.poll(() => primaries(page)).toEqual(["Save item"]);
});

const colours = (button: Locator) =>
  button.evaluate(element => {
    const of = (name: string) => {
      const probe = document.body.appendChild(document.createElement("div"));
      probe.style.color = `hsl(var(--${name}))`;
      const color = getComputedStyle(probe).color;
      probe.remove();
      return color;
    };
    const { color, backgroundColor } = getComputedStyle(element);
    return {
      text: color === of("destructive-text") ? "red" : color === of("destructive-foreground") ? "on red" : "other",
      fill: backgroundColor === of("destructive") ? "red" : "other",
    };
  });

test("delete looks the same everywhere: red text, then solid red in the confirmation", async ({ page }) => {
  await registerAndLogin(page);
  const ids = await fixture(page);

  for (const path of [
    "/templates",
    `/item/${ids.item}`,
    `/location/${ids.location}`,
    `/tag/${ids.tag}`,
    `/template/${ids.template}`,
  ]) {
    await page.goto(path);
    const main = page.getByRole("main");
    await expect(main.getByRole("button", { name: "More actions", exact: true })).toBeVisible();
    // Only in the menu. While that is open, the page behind it has no roles to find.
    await expect(main.getByRole("button", { name: /^Delete/ })).toHaveCount(0);
    await main.getByRole("button", { name: "More actions", exact: true }).click();
    const entries = page.getByRole("menuitem");
    const remove = entries.last();
    await expect(remove).toHaveText("Delete");
    await page.mouse.move(0, 0);
    await remove.evaluate(element => element.blur());
    await expect.poll(() => colours(remove), path).toEqual({ text: "red", fill: "other" });
    await remove.focus();
    await expect.poll(() => colours(remove), path).toEqual({ text: "on red", fill: "red" });
    await remove.press("Enter");
    const dialog = page.getByRole("alertdialog");
    const final = dialog.getByRole("button", { name: /^(Delete|Confirm)/ });
    await expect.poll(() => colours(final), path).toEqual({ text: "on red", fill: "red" });
    // The menu entry that asked is gone by the time that somebody has read the question.
    await expect(page.locator('[role="menu"]')).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await expect(main.getByRole("button", { name: "More actions", exact: true })).toBeFocused();
  }

  await page.goto("/maintenance");
  const entry = page.locator("#main-content").getByRole("button", { name: "Delete", exact: true });
  expect(await colours(entry)).toEqual({ text: "red", fill: "other" });
  // It is the last action of its row, and it asks first.
  expect(await entry.evaluate(element => element.nextElementSibling)).toBeNull();
  await entry.click();
  await expect(page.getByRole("alertdialog")).toBeVisible();

  await page.route("**/api/v1/group/exports", route =>
    route.fulfill({
      json: {
        items: [
          {
            id: "11111111-1111-4111-8111-111111111111",
            createdAt: "2026-01-05T10:00:00Z",
            status: "completed",
            kind: "export",
            progress: 100,
            sizeBytes: 2048,
            artifactPath: "backup.zip",
            error: "",
          },
        ],
      },
    })
  );
  await page.goto("/collection/tools");
  const backup = page.locator("#main-content").getByRole("button", { name: "Delete", exact: true });
  await expect(backup).toHaveCount(1);
  expect(await colours(backup)).toEqual({ text: "red", fill: "other" });
  await expect(backup).toHaveCSS("border-top-width", "1px");
});

test("a red error message does not colour the button inside it", async ({ page }) => {
  await registerAndLogin(page);
  await page.route(/\/api\/v1\/coverage\b/, route => route.fulfill({ status: 500, json: {} }));
  await page.goto("/insurance");
  const alert = page.locator("#main-content").getByRole("alert");
  await expect(alert).toBeVisible();
  expect((await colours(alert)).text).toBe("red");
  expect((await colours(alert.getByRole("button", { name: "Retry" }))).text).toBe("other");
});

test("an icon button shows its name on hover and on keyboard focus", async ({ page }) => {
  await registerAndLogin(page);
  const { item } = await fixture(page);
  await page.goto(`/item/${item}`);
  const more = page.getByRole("main").getByRole("button", { name: "More actions", exact: true });
  const tooltip = page.locator("[data-icon-tooltip]");
  await expect(more).toBeVisible();

  await more.hover();
  await expect(tooltip).toHaveAttribute("data-name", "More actions");
  await page.keyboard.press("Escape");
  await expect(tooltip).toHaveCount(0);

  await page.mouse.move(0, 0);
  await page.getByRole("main").getByRole("button", { name: "Add subitem", exact: true }).focus();
  await expect(tooltip).toHaveCount(0); // it has text
  // Safari does not tab to buttons by default, so move there after a key press.
  await page.keyboard.press("Tab");
  await more.focus();
  await expect(tooltip).toHaveAttribute("data-name", "More actions");
  // Opening the menu takes the name away.
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menu")).toBeVisible();
  await expect(tooltip).toHaveCount(0);
});

test("cards say what matters in words, and a quantity only when it is not one", async ({ page }) => {
  await registerAndLogin(page);
  const { item } = await fixture(page);
  const current = await (await page.request.get(`/api/v1/entities/${item}`)).json();
  const update = await page.request.put(`/api/v1/entities/${item}`, {
    data: { ...current, tagIds: [], parentId: current.parent.id, insured: true, archived: false },
  });
  expect(update.ok()).toBe(true);

  // None left, or half of one, is not the same as one.
  for (const [name, quantity] of [
    ["Test batteries", 0],
    ["Test cheese", 0.5],
  ] as const) {
    await post(page, "/entities", { name, quantity, parentId: current.parent.id });
  }

  await page.goto("/search?q=Test&orderBy=name");
  const card = (name: string) =>
    page.locator("[data-list-row]").filter({ has: page.getByRole("heading", { name, exact: true }) });
  await expect(card("Test screws").getByTestId("card-quantity")).toHaveText("Quantity:×48");
  await expect(card("Test batteries").getByTestId("card-quantity")).toHaveText("Quantity:×0");
  await expect(card("Test cheese").getByTestId("card-quantity")).toHaveText("Quantity:×0.5");
  await expect(card("Test drill")).toBeVisible();
  await expect(card("Test drill").getByTestId("card-quantity")).toHaveCount(0);
  await expect(card("Test drill").getByText("Insured", { exact: true })).toBeVisible();
  // Without a photo a card shows a quiet tile.
  await expect(card("Test drill").locator("[data-photo-placeholder]")).toBeVisible();
  await expect(card("Test drill").locator("img")).toHaveCount(0);
});

test("stat cards look the same, and only the ones that filter are buttons", async ({ page }) => {
  await registerAndLogin(page);
  await fixture(page);
  const look = (card: Locator) =>
    card.evaluate(element => {
      const { backgroundColor, padding, borderRadius } = getComputedStyle(element);
      return { backgroundColor, padding, borderRadius };
    });
  await page.goto("/value");
  const value = page.getByTestId("value-card-total");
  await expect(value).toBeVisible();
  const reference = await look(value);
  await page.goto("/insurance");
  const insurance = page.locator('[data-testid^="insurance-card-"]');
  await expect(insurance.first()).toBeVisible();
  expect(await look(insurance.first())).toEqual(reference);
  for (const card of await insurance.all()) {
    expect(await card.evaluate(element => element.tagName)).toBe("DIV");
    expect(await card.getAttribute("aria-pressed")).toBeNull();
  }

  await page.goto("/warranties");
  const soon = page.getByRole("button", { name: /^Expiring soon/ });
  const active = page.getByRole("button", { name: /^Active/ });
  await expect(soon).toHaveAttribute("aria-pressed", "true");
  await expect(active).toHaveAttribute("aria-pressed", "false");
  await active.click();
  await expect(active).toHaveAttribute("aria-pressed", "true");
  await expect(soon).toHaveAttribute("aria-pressed", "false");
});

test("fields and file links have names of their own", async ({ page }) => {
  await registerAndLogin(page);
  const { item } = await fixture(page);
  const attached = await page.request.post(`/api/v1/entities/${item}/attachments`, {
    multipart: { file: { name: "manual.txt", mimeType: "text/plain", buffer: Buffer.from("text") }, type: "manual" },
  });
  expect(attached.ok()).toBe(true);
  await page.goto(`/item/${item}?tab=attachments`);
  await expect(page.getByRole("link", { name: "Download manual.txt", exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Open manual.txt in new tab", exact: true })).toBeVisible();

  // Named by a label or aria-label, not only by the placeholder.
  for (const [path, open] of [["/value"], ["/label-templates/print"], ["/search", "Saved searches"], ["/insurance"]]) {
    await page.goto(path!);
    if (open) await page.getByRole("button", { name: open, exact: true }).click();
    const fields = page.locator("input[placeholder]:visible");
    await expect(fields.first()).toBeVisible();
    const unnamed = await fields.evaluateAll(inputs =>
      (inputs as HTMLInputElement[])
        .filter(input => !input.labels?.length && !input.ariaLabel && !input.getAttribute("aria-labelledby"))
        .map(input => input.placeholder)
    );
    expect(unnamed, path).toEqual([]);
  }

  await page.goto("/search");
  for (const filter of ["Locations", "Tags", "Item types"]) {
    await page.locator("#main-content").getByRole("button", { name: filter }).click();
    await expect(page.getByRole("textbox", { name: `Search in ${filter}`, exact: true })).toBeVisible();
    await page.keyboard.press("Escape");
  }
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  /** Taps 3 px inside a corner of the 44 px square around the control. */
  async function tapEdge(page: Page, control: Locator, dx: number, dy: number) {
    // Clear of the bars that float over the bottom of the page.
    await control.evaluate(element => element.scrollIntoView({ block: "center" }));
    // A dialog that is still opening is smaller than it will be.
    await page.evaluate(() =>
      Promise.all(
        document
          .getAnimations()
          .filter(a => a.effect?.getComputedTiming().endTime !== Infinity)
          .map(a => a.finished.catch(() => undefined))
      )
    );
    const box = (await control.boundingBox())!;
    await page.touchscreen.tap(box.x + box.width / 2 + dx * 19, box.y + box.height / 2 + dy * 19);
  }

  test("a tap beside a small checkbox reaches it, and nothing else", async ({ page, browserName }) => {
    test.skip(browserName === "firefox", "Playwright's Firefox does not report a coarse pointer");
    await registerAndLogin(page);
    await fixture(page);
    await page.goto("/search?q=Test&orderBy=name");
    const boxes = page.getByRole("checkbox", { name: "Select card" });
    await expect(boxes).toHaveCount(2);
    const [first, second] = [boxes.nth(0), boxes.nth(1)];
    let on = false;
    for (const [dx, dy] of [
      [-1, -1],
      [1, -1],
      [1, 1],
      [-1, 1],
    ] as const) {
      await tapEdge(page, first, dx, dy);
      on = !on;
      await expect(first).toBeChecked({ checked: on });
      await expect(second).not.toBeChecked();
      await expect(page).toHaveURL(/\/search/);
    }

    await page.getByRole("button", { name: "Table", exact: true }).tap();
    const rows = page.getByRole("checkbox", { name: "Select row" });
    await tapEdge(page, rows.nth(0), 0, 1);
    await expect(rows.nth(0)).toBeChecked();
    await expect(rows.nth(1)).not.toBeChecked();
    await tapEdge(page, rows.nth(1), 0, -1);
    await expect(rows.nth(1)).toBeChecked();
    await expect(rows.nth(0)).toBeChecked();

    // A label beside its checkbox, in rows that follow each other.
    await page.getByRole("button", { name: "Clear selection", exact: true }).tap();
    await page.getByRole("button", { name: "List settings", exact: true }).first().tap();
    const dialog = page.getByRole("dialog", { name: "List settings" });
    const archived = dialog.getByRole("checkbox", { name: "Archived", exact: true });
    const above = dialog.getByRole("checkbox", { name: "Location", exact: true });
    const before = await above.isChecked();
    const was = await archived.isChecked();
    await tapEdge(page, archived, 0, -1);
    await expect(archived).toBeChecked({ checked: !was });
    await tapEdge(page, archived, 0, 1);
    await expect(archived).toBeChecked({ checked: was });
    await expect(above).toBeChecked({ checked: before });

    // The button beside a checkbox works up to its own edge.
    const names = () => dialog.getByRole("checkbox").evaluateAll(boxes => boxes.map(b => b.getAttribute("aria-label")));
    const order = await names();
    const row = page
      .locator("div")
      .filter({ has: page.getByRole("checkbox", { name: "Location", exact: true }) })
      .last();
    const box = (await row.getByRole("button", { name: "Move down" }).boundingBox())!;
    await page.touchscreen.tap(box.x + box.width - 2, box.y + box.height / 2);
    const at = order.indexOf("Location");
    await expect.poll(async () => (await names()).indexOf("Location")).toBe(at + 1);
    await expect(above).toBeChecked({ checked: before });
  });

  test("a confirmation taller than the screen can still be cancelled", async ({ page }) => {
    await registerAndLogin(page);
    // The test server is a demo, which cannot be wiped.
    const status = await (await page.request.get("/api/v1/status")).json();
    await page.route("**/api/v1/status", route => route.fulfill({ json: { ...status, demo: false } }));
    await page.setViewportSize({ width: 568, height: 320 });
    await page.goto("/collection/tools");
    await page.getByRole("button", { name: "Wipe inventory", exact: true }).tap();
    const dialog = page.getByRole("alertdialog", { name: /Wipe inventory/ });
    await expect(dialog).toBeVisible();
    await expect.poll(async () => (await dialog.boundingBox())!.y).toBeGreaterThanOrEqual(0);
    const { y, height } = (await dialog.boundingBox())!;
    expect(y + height).toBeLessThanOrEqual(320);
    await dialog.getByRole("button", { name: "Cancel", exact: true }).tap();
    await expect(dialog).toBeHidden();
  });

  test("the last entry of a menu or panel can be reached on a low screen", async ({ page, browserName }) => {
    await registerAndLogin(page);
    await fixture(page);
    await page.setViewportSize({ width: 568, height: 320 });
    await page.goto("/search?q=Test&orderBy=name");
    const reach = async (area: Locator, last: Locator) => {
      await expect(area).toBeVisible();
      await expect.poll(async () => (await area.boundingBox())!.y).toBeGreaterThanOrEqual(0);
      const { y, height } = (await area.boundingBox())!;
      expect(y + height).toBeLessThanOrEqual(320);
      // By scrolling the panel itself, as a finger does.
      await area.evaluate(element => element.scrollTo(0, element.scrollHeight));
      await expect(last).toBeInViewport({ ratio: 0.95 });
    };

    await page.getByRole("button", { name: "More filters", exact: true }).tap();
    const options = page.getByRole("dialog").filter({ has: page.getByRole("button", { name: "Reset search" }) });
    await reach(options, options.getByRole("button", { name: "Reset search" }));
    // A switch inside its label leaves the tap to the label, which is as high as a finger needs.
    const labels = options.locator("label", { has: page.getByRole("switch") });
    for (const label of browserName === "firefox" ? [] : await labels.all()) {
      await expect.poll(async () => (await label.boundingBox())!.height).toBeGreaterThanOrEqual(44);
      const area = label.getByRole("switch");
      expect(await area.evaluate(element => getComputedStyle(element, "::after").content)).toBe("none");
    }
    await page.keyboard.press("Escape");
    await expect(options).toBeHidden();

    await page.getByRole("button", { name: "Table", exact: true }).tap();
    const row = page.getByRole("row").filter({ has: page.getByRole("link", { name: "Test drill", exact: true }) });
    await row.getByRole("button", { name: "Open menu" }).tap();
    const remove = page.getByRole("menuitem", { name: /^Delete/ });
    await reach(page.getByRole("menu"), remove);
    await remove.tap();
    await expect(page.getByRole("alertdialog")).toBeVisible();
  });

  test("large text does not put one control over another", async ({ page }) => {
    await registerAndLogin(page);
    const { item } = await fixture(page);
    const attached = await page.request.post(`/api/v1/entities/${item}/attachments`, {
      multipart: { file: { name: "photo.png", mimeType: "image/png", buffer: PIXEL }, type: "photo", primary: "true" },
    });
    expect(attached.ok()).toBe(true);
    await page.setViewportSize({ width: 320, height: 568 });
    const enlarge = () => page.evaluate(() => (document.documentElement.style.fontSize = "32px"));

    await page.goto(`/item/${item}`);
    await page.getByTestId("item-photo").getByRole("button").first().tap();
    const photo = page.getByRole("dialog");
    await expect(photo).toBeVisible();
    await expect(photo.getByRole("button", { name: "Close", exact: true })).toBeFocused();
    await enlarge();
    const controls = [
      photo.getByRole("link", { name: "Download", exact: true }).last(),
      photo.getByRole("button", { name: "Delete", exact: true }),
      photo.getByRole("button", { name: "Close", exact: true }),
    ];
    await expect
      .poll(async () => {
        const boxes = await Promise.all(controls.map(async control => (await control.boundingBox())!));
        return boxes.slice(1).every((box, i) => box.x >= boxes[i]!.x + boxes[i]!.width);
      })
      .toBe(true);
    // Neither the picture nor its thumbnail can be shown: the buttons of the file move up.
    const load = photo.getByRole("button", { name: "Load preview", exact: true });
    await expect(async () => {
      const image = photo.getByRole("img", { name: "photo.png" });
      if (await image.count()) await image.first().dispatchEvent("error");
      await expect(load).toBeVisible({ timeout: 500 });
      await expect(image).toHaveCount(0, { timeout: 500 });
    }).toPass();
    const lowest = Math.max(...(await Promise.all(controls.map(async c => (await c.boundingBox())!.y + 72))));
    expect((await load.boundingBox())!.y).toBeGreaterThanOrEqual(lowest);

    await page.goto("/search");
    await page.getByRole("navigation", { name: "Quick navigation" }).getByRole("button", { name: "Add" }).tap();
    await page.getByRole("menuitem", { name: "Item", exact: true }).tap();
    const drawer = page.getByRole("dialog");
    await expect(drawer).toBeVisible();
    await enlarge();
    for (const name of ["Scan", "Enter barcode"]) {
      const button = drawer.getByRole("button", { name, exact: true });
      await button.scrollIntoViewIfNeeded();
      await expect.poll(async () => (await button.boundingBox())!.x, name).toBeGreaterThanOrEqual(0);
      const { x, width } = (await button.boundingBox())!;
      expect(x + width, name).toBeLessThanOrEqual(320);
    }
  });

  test("a tab added later does not push the focused one out of view", async ({ page }) => {
    await registerAndLogin(page);
    await page.goto("/collection/tools");
    const nav = page.locator("nav").filter({ has: page.getByRole("link", { name: "Members", exact: true }) });
    const members = nav.getByRole("link", { name: "Members", exact: true });
    await expect(nav.getByRole("link", { name: "Tools", exact: true })).toBeInViewport({ ratio: 0.95 });
    await members.focus();
    await expect(members).toBeInViewport({ ratio: 0.95 });
    await members.evaluate(element => {
      const added = document.createElement("span");
      added.textContent = "A tab that arrives late";
      element.parentElement!.append(added);
    });
    await page.setViewportSize({ width: 380, height: 844 });
    await page.waitForTimeout(300);
    await expect(members).toBeInViewport({ ratio: 0.95 });
    await expect(members).toBeFocused();
  });

  test("tabs stay on one line, and the current one is in view", async ({ page }) => {
    await registerAndLogin(page);
    await page.goto("/collection/tools");
    const nav = page.locator("nav").filter({ has: page.getByRole("link", { name: "Members", exact: true }) });
    const current = nav.getByRole("link", { name: "Tools", exact: true });
    await expect(current).toHaveAttribute("aria-current", "page");
    // The page is not focused or scrolled for it.
    await expect(current).toBeInViewport({ ratio: 0.95 });
    await expect(current).not.toBeFocused();
    await expect(nav.getByRole("link", { name: "Members", exact: true })).not.toBeInViewport();
    const tops = await nav
      .getByRole("link")
      .evaluateAll(links => links.map(l => Math.round(l.getBoundingClientRect().top)));
    expect(new Set(tops).size).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

    // Focus brings a tab into view without opening it.
    await nav.getByRole("link", { name: "Members", exact: true }).focus();
    await expect(nav.getByRole("link", { name: "Members", exact: true })).toBeInViewport({ ratio: 0.95 });
    await expect(page).toHaveURL(/\/collection\/tools$/);
    await nav.getByRole("link", { name: "Members", exact: true }).tap();
    await expect(page).toHaveURL(/\/collection\/members$/);
    await page.goBack();
    await expect(current).toBeInViewport({ ratio: 0.95 });
    // Members may still have the focus. A new width must not bring it back.
    await page.setViewportSize({ width: 380, height: 844 });
    await page.waitForTimeout(300);
    await expect(current).toBeInViewport({ ratio: 0.95 });
  });
});

for (const [scheme, theme] of [
  ["light", "homebox"],
  ["dark", "night"],
] as const) {
  test(`a first visit follows a ${scheme} device`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto("/");
    const root = page.locator("html");
    await expect(root).toHaveAttribute("data-theme", theme);
    const title = page.getByRole("heading", { level: 1 });
    await expect(title).toBeVisible();
    // Still so after the app has started and stored its settings.
    await expect(page.getByRole("button", { name: "Login", exact: true })).toBeVisible();
    await expect(root).toHaveAttribute("data-theme", theme);
    await page.reload();
    await expect(root).toHaveAttribute("data-theme", theme);
  });
}
