import { randomUUID } from "node:crypto";
import type { Page } from "@playwright/test";
import { expect, test } from "../playwright";
import type { LabelTemplateOut } from "../../lib/api/types/data-contracts";
import { signIn, type Account } from "./account";
import { setSessionCookies } from "./session";

// Playwright cannot intercept a request a service worker makes.
test.use({ serviceWorkers: "block" });

const PIXEL = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64"
);

async function demo(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  await setSessionCookies(page, await response.json());
}

const tab = (page: Page, name: string | RegExp) => page.getByRole("tab", { name });
const label = (account: Account, name: string, more: object = {}) =>
  account.call<LabelTemplateOut>("post", "/label-templates", {
    name,
    description: "",
    width: 66.7,
    height: 25.4,
    dpi: 300,
    isShared: false,
    outputFormat: "png",
    preset: "",
    canvasData: { version: "6.0.0", objects: [] },
    ...more,
  });

test("the addresses of the three pages before lead to their tabs", async ({ page }) => {
  await demo(page);
  for (const [from, to, name] of [
    ["/label-templates/batch?x=1#here", "/label-templates/print?x=1#here", "Items and locations"],
    ["/reports/label-generator?x=1", "/label-templates/print?x=1&tab=assets", "Asset ID range"],
    ["/label-templates/queue#here", "/label-templates/print?tab=queue#here", "Queue"],
  ] as const) {
    await page.goto(from);
    await expect(tab(page, name)).toHaveAttribute("aria-selected", "true");
    const { pathname, search, hash } = new URL(page.url());
    expect(pathname + search + hash).toBe(to);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Print labels");
  }
  await page.goto("/label-templates");
  await expect(page.getByRole("link", { name: "Print labels", exact: true })).toHaveAttribute(
    "href",
    "/label-templates/print"
  );
  // An empty queue is not worth a button.
  await expect(page.getByRole("link", { name: /^Queue/ })).toHaveCount(0);
});

test("a selection and a range outlive a look at another tab, and positions count from 1", async ({ page, request }) => {
  const account = await signIn(page, request);
  const shelf = await account.location("Shelf");
  await account.item("Bucket", shelf);
  await label(account, "Sheet label", { preset: "avery_5160" });
  // 66.7 x 25.4 mm, moved down by 25 mm: seven rows of two on a Letter page.
  const packed = await label(account, "Packed label", { offsetY: 25 });

  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: "Bucket", exact: true }).click();
  await page.getByRole("combobox", { name: "Choose a template" }).click();
  await page.getByRole("option", { name: /Sheet label/ }).click();
  await expect(page.getByText("1 label from 1 selected")).toBeVisible();
  const position = page.getByLabel("Start at label position").filter({ visible: true });
  await expect(position).toHaveValue("1");
  const preview = page.waitForRequest(r => r.url().endsWith("/render") && r.postDataJSON()?.skipLabels === 4);
  await position.fill("5");
  await preview;

  await tab(page, "Asset ID range").click();
  await expect(page).toHaveURL(/\/label-templates\/print\?tab=assets$/);
  await page.locator("#template").click();
  await page.getByRole("option", { name: /Packed label/ }).click();
  await expect(page.getByText("A Letter page has room for 14 of these labels.")).toBeVisible();
  await expect(position).toHaveValue("1");
  await page.getByLabel("First asset ID").fill("7");
  await position.fill("15");
  await expect(page.getByText("must be a whole number between 1 and 14")).toBeVisible();
  await expect(page.getByRole("button", { name: "Download PDF" })).toBeDisabled();
  await position.fill("14");
  const last = await page.getByLabel("Last asset ID").inputValue();

  await tab(page, "Items and locations").click();
  await expect(page.getByRole("checkbox", { name: "Bucket", exact: true })).toBeChecked();
  await expect(position).toHaveValue("5");
  await tab(page, "Asset ID range").click();
  // The other tab has a button of the same name.
  await expect(page.getByRole("checkbox", { name: "Bucket", exact: true })).toBeHidden();
  await expect(page.getByLabel("First asset ID")).toHaveValue("7");
  await expect(page.getByLabel("Last asset ID")).toHaveValue(last);
  const asked = page.waitForRequest(`**/label-templates/${packed.id}/render-assets`);
  const downloaded = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download PDF" }).click();
  expect((await asked).postDataJSON()).toMatchObject({ startAssetId: 7, endAssetId: Number(last), skipLabels: 13 });
  await downloaded;
});

test("nothing can be picked, and then lost, before the collection is known", async ({ page, request }) => {
  const account = await signIn(page, request);
  await label(account, "Bin label");
  await label(account, "Shelf label");
  const collections = Promise.withResolvers<void>();
  const asked = Promise.withResolvers<void>();
  await page.route("**/api/v1/groups/all", async route => {
    asked.resolve();
    await collections.promise;
    await route.continue().catch(() => undefined);
  });
  await page.goto("/label-templates/print?tab=assets");
  await asked.promise;
  const panel = page.getByRole("tabpanel", { name: "Asset ID range" });
  await expect(page.getByRole("status").filter({ hasText: "Loading…" })).toBeVisible();
  await page.waitForTimeout(500);
  await expect(panel.getByRole("combobox")).toHaveCount(0);
  collections.resolve();
  const template = panel.getByRole("combobox", { name: "Select template" });
  await template.click();
  await page.getByRole("option", { name: /Shelf label/ }).click();
  await page.waitForTimeout(500);
  await expect(template).toContainText("Shelf label");
  await expect(page.getByRole("status").filter({ hasText: "Loading…" })).toHaveCount(0);
});

test("nothing is downloaded or printed after the page was left", async ({ page }) => {
  await demo(page);
  const id = randomUUID();
  const updatedAt = "2026-06-01T12:00:00Z";
  await page.route("**/api/v1/label-templates", route =>
    route.fulfill({ json: [{ id, name: "Slow label", preset: "", width: 30, height: 20, updatedAt }] })
  );
  await page.route(`**/api/v1/label-templates/${id}`, route => route.fulfill({ json: { id, updatedAt } }));
  await page.route("**/api/v1/entities?*", route =>
    route.fulfill({
      json: {
        items: [{ id: randomUUID(), name: "Bucket", assetId: "000-001" }],
        page: 1,
        pageSize: 100,
        total: 1,
        totalPrice: 0,
      },
    })
  );
  // The preview is answered; what is asked for after it waits.
  let hold = undefined as PromiseWithResolvers<void> | undefined;
  const asked = Promise.withResolvers<void>();
  await page.route("**/render", async route => {
    if (hold) {
      asked.resolve();
      await hold.promise;
    }
    await route.fulfill({ contentType: "image/png", body: PIXEL }).catch(() => undefined);
  });
  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: "Bucket", exact: true }).click();
  await expect(page.locator("aside img")).toBeVisible();
  await page.getByRole("radio", { name: /Print in this browser/ }).click();
  hold = Promise.withResolvers<void>();
  const opened = page.waitForEvent("popup");
  await page.getByRole("button", { name: "Print 1 label" }).click();
  const popup = await opened;
  await asked.promise;
  const closed = popup.isClosed() ? Promise.resolve() : popup.waitForEvent("close");
  await page.getByRole("link", { name: "Back to Label templates" }).click();
  await expect(page).toHaveURL(/\/label-templates$/);
  await closed;
  hold.resolve();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Label templates");
  await expect(page.getByText(/Label sent to print|Failed to print/)).toHaveCount(0);
});

test("a sheet label waits for its preset, and a position that does not exist is not printed", async ({
  page,
  request,
}) => {
  const account = await signIn(page, request);
  const shelf = await account.location("Shelf");
  const bucket = await account.item("Bucket", shelf);
  await label(account, "Sheet label", { preset: "avery_5160" });
  let fail = true;
  await page.route("**/api/v1/label-templates/presets", route =>
    fail ? route.fulfill({ status: 500, json: { error: "made up" } }) : route.continue()
  );
  const renders: unknown[] = [];
  page.on("request", r => {
    if (r.url().endsWith("/render")) renders.push(r.postDataJSON());
  });
  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: "Bucket", exact: true }).click();
  const alert = page.getByRole("alert").filter({ hasText: "Could not load the selected template’s preset." });
  await expect(alert).toBeVisible();
  const go = page.getByRole("button", { name: /^Download (PNG|PDF)/ });
  await expect(go).toBeDisabled();
  await page.getByRole("spinbutton", { name: "Copies" }).fill("2");
  // Longer than the pause before a preview is asked for.
  await page.waitForTimeout(1000);
  expect(renders).toEqual([]);
  fail = false;
  await alert.getByRole("button", { name: "Retry" }).click();
  await expect(alert).toHaveCount(0);
  await expect(go).toHaveText(/Download PDF/);
  await expect(go).toBeEnabled();
  await expect(page.locator("aside img")).toBeVisible();
  // Two copies are a sheet with both, not one label.
  expect(renders).toEqual([expect.objectContaining({ skipLabels: 0, itemIds: [bucket, bucket] })]);
  await expect(page.getByText("First sheet · 30 per sheet · 1 sheet")).toBeVisible();

  const position = page.getByLabel("Start at label position").filter({ visible: true });
  for (const wrong of ["300", "", "0", "1.5"]) {
    await position.fill(wrong);
    await expect(page.getByText("must be a whole number between 1 and 30")).toBeVisible();
    await expect(position).toHaveAccessibleDescription(/between 1 and 30/);
    await expect(go).toBeDisabled();
  }
  await position.fill("30");
  await expect(go).toBeEnabled();
  const asked = page.waitForRequest(
    r => r.url().endsWith("/render") && r.postDataJSON()?.format === "pdf" && r.postDataJSON().skipLabels === 29
  );
  const downloaded = page.waitForEvent("download");
  await go.click();
  await asked;
  await downloaded;

  // The copies that are printed are the ones that are shown.
  const copies = page.getByRole("spinbutton", { name: "Copies" });
  for (const typed of ["300", "400"]) {
    await copies.fill(typed);
    await copies.blur();
    await expect(copies).toHaveValue("100");
  }
  await expect(page.getByText("100 labels from 1 selected")).toBeVisible();
});

test("a range uses its template as it is now, and says when that cannot be loaded", async ({ page, request }) => {
  const account = await signIn(page, request);
  const { id } = await label(account, "Sheet label", { preset: "avery_5160" });
  await label(account, "Other label");
  // The list is from before the template got the preset of a sheet.
  await page.route("**/api/v1/label-templates", async route => {
    const response = await route.fetch();
    const list = (await response.json()) as LabelTemplateOut[];
    await route.fulfill({ response, json: list.map(entry => ({ ...entry, preset: "", sheetLayout: null })) });
  });
  let fail = true;
  await page.route(`**/api/v1/label-templates/${id}`, route =>
    fail ? route.fulfill({ status: 500, json: { error: "made up" } }) : route.continue()
  );
  await page.goto("/label-templates/print?tab=assets");
  await page.locator("#template").click();
  await page.getByRole("option", { name: /Sheet label/ }).click();
  const alert = page.getByRole("alert").filter({ hasText: "Could not load the selected template." });
  await expect(alert).toBeVisible();
  const download = page.getByRole("button", { name: "Download PDF" }).filter({ visible: true });
  await expect(download).toBeDisabled();
  fail = false;
  await alert.getByRole("button", { name: "Retry" }).click();
  await expect(page.getByText("This template's sheet holds 30 labels.")).toBeVisible();
  await expect(alert).toHaveCount(0);
  await expect(download).toBeEnabled();
});

test("a sheet that was changed meanwhile is not printed at a position of the sheet before", async ({
  page,
  request,
}) => {
  const account = await signIn(page, request);
  await account.item("Bucket", await account.location("Shelf"));
  const stored = await label(account, "Sheet label", { preset: "avery_5160" });
  const renders: string[] = [];
  page.on("request", r => {
    if (/render(-assets)?$/.test(r.url()) && r.postDataJSON()?.format === "pdf") renders.push(r.url());
  });
  const position = page.getByLabel("Start at label position").filter({ visible: true });
  const go = page.getByRole("button", { name: /^Download PDF/ }).filter({ visible: true });
  const message = page.getByText("This template has changed. Check the settings, then try again.");

  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: "Bucket", exact: true }).click();
  await position.fill("11");
  await page.getByRole("tab", { name: "Asset ID range" }).click();
  await page.locator("#template").click();
  await page.getByRole("option", { name: /Sheet label/ }).click();
  await position.fill("11");
  await expect(go).toBeEnabled();
  // Somewhere else the template gets a sheet of two times five.
  const sheetLayout = {
    columns: 2,
    rows: 5,
    pageWidth: 215.9,
    pageHeight: 279.4,
    marginTop: 5,
    marginLeft: 5,
    gutterH: 2,
    gutterV: 2,
  };
  await account.call("put", `/label-templates/${stored.id}`, { ...stored, sheetLayout });
  await go.click();
  await expect(message).toBeVisible();
  await expect(page.getByText("must be a whole number between 1 and 10")).toBeVisible();
  await expect(go).toBeDisabled();
  await position.fill("10");
  await expect(go).toBeEnabled();

  await page.getByRole("tab", { name: "Items and locations" }).click();
  // The other tab knows of the new sheet as well, where position 11 does not exist.
  await expect(position).toHaveValue("1");
  expect(renders).toEqual([]);
  const downloaded = page.waitForEvent("download");
  await go.click();
  await downloaded;
  expect(renders).toHaveLength(1);
});

test("a batch prints what was chosen at the click, and shows the sheet again after a change", async ({
  page,
  request,
}) => {
  const account = await signIn(page, request);
  const bucket = await account.item("Bucket", await account.location("Shelf"));
  const sheetLayout = {
    columns: 2,
    rows: 3,
    pageWidth: 215.9,
    pageHeight: 279.4,
    marginTop: 5,
    marginLeft: 5,
    gutterH: 2,
    gutterV: 2,
  };
  const stored = await label(account, "Sheet label", { sheetLayout });
  let previews = 0;
  page.on("request", r => {
    if (r.url().endsWith("/render") && r.postDataJSON()?.format === "png") previews++;
  });
  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: "Bucket", exact: true }).click();
  const position = page.getByLabel("Start at label position");
  await position.fill("3");
  await expect(page.locator("aside img")).toBeVisible();
  await expect.poll(() => previews).toBeGreaterThan(0);

  // As many labels, at other places. Position 3 exists on both.
  const go = page.getByRole("button", { name: /^Download PDF/ });
  await account.call("put", `/label-templates/${stored.id}`, {
    ...stored,
    sheetLayout: { ...sheetLayout, columns: 3, rows: 2 },
  });
  const before = previews;
  await go.click();
  await expect(page.getByText("This template has changed. Check the settings, then try again.")).toBeVisible();
  await expect.poll(() => previews).toBeGreaterThan(before);
  await expect(position).toHaveValue("3");

  // The answer about the template is not there yet when another template takes the first place and the settings change.
  await label(account, "A first label");
  const check = `**/api/v1/label-templates/${stored.id}`;
  let answer = "fail" as "fail" | "wait";
  const hold = Promise.withResolvers<void>();
  const asked = Promise.withResolvers<void>();
  await page.route(check, async route => {
    expect(route.request().headers()["x-hb-network-only"]).toBe("1");
    if (answer === "fail") return route.fulfill({ status: 500, json: { error: "made up" } });
    asked.resolve();
    await hold.promise;
    await route.continue();
  });
  await go.click();
  await expect(page.getByText("Failed to render label")).toBeVisible();
  await expect(page.getByRole("checkbox", { name: "Bucket", exact: true })).toBeChecked();
  await expect(go).toBeEnabled();
  answer = "wait";
  const rendered = page.waitForRequest(r => r.url().endsWith("/render") && r.postDataJSON()?.format === "pdf");
  const downloaded = page.waitForEvent("download");
  await go.click();
  await asked.promise;
  await position.fill("5");
  await page.getByRole("spinbutton", { name: "Copies" }).fill("4");
  hold.resolve();
  const job = await rendered;
  expect(job.url()).toContain(stored.id);
  expect(job.postDataJSON()).toMatchObject({ skipLabels: 2, itemIds: [bucket] });
  await downloaded;

  // The list fails after a change, and the position is still there once it is loaded again.
  await page.unroute(check);
  await account.call("put", `/label-templates/${stored.id}`, { ...stored, name: "Sheet label", sheetLayout });
  let fail = true;
  await page.route("**/api/v1/label-templates", route =>
    fail ? route.fulfill({ status: 500, json: { error: "made up" } }) : route.continue()
  );
  await page.getByRole("button", { name: /^Download PDF/ }).click();
  const alert = page.getByRole("alert").filter({ hasText: "Could not load label templates." });
  await expect(alert).toBeVisible();
  fail = false;
  await alert.getByRole("button", { name: "Retry" }).click();
  await expect(position).toHaveValue("5");
  // Once it is deleted, it is not offered any more.
  await request.delete(`/api/v1/label-templates/${stored.id}`, { headers: account.headers });
  await page.getByRole("button", { name: /^Download PDF/ }).click();
  await expect(page.getByRole("combobox", { name: "Choose a template" })).toContainText("A first label");
});

test("a batch without its templates says so, and keeps the selection while they are loaded again", async ({
  page,
  request,
}) => {
  const account = await signIn(page, request);
  await account.item("Bucket", await account.location("Shelf"));
  await label(account, "Bin label");
  let fail = true;
  await page.route("**/api/v1/label-templates", route =>
    fail ? route.fulfill({ status: 500, json: { error: "made up" } }) : route.continue()
  );
  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: "Bucket", exact: true }).click();
  const alert = page.getByRole("alert").filter({ hasText: "Could not load label templates." });
  await expect(alert).toBeVisible();
  await expect(page.getByText("No templates available")).toHaveCount(0);
  fail = false;
  await alert.getByRole("button", { name: "Retry" }).click();
  await expect(page.getByText("1 label from 1 selected")).toBeVisible();
  await expect(page.getByRole("button", { name: "Download PNG" })).toBeEnabled();
});

test("a range is not printed when the page was left before its window showed it", async ({ page, request }) => {
  const account = await signIn(page, request);
  await label(account, "Bin label");
  // A window whose viewer takes its time to load the labels.
  await page.addInitScript(() => {
    const popup = {
      closed: false,
      printed: 0,
      location: { href: "about:blank", replace: (url: string) => void (popup.location.href = url) },
      close: () => void (popup.closed = true),
      print: () => void popup.printed++,
      addEventListener: () => undefined,
    };
    Object.assign(window, { popup });
    window.open = () => popup as unknown as Window;
  });
  const popup = () =>
    page.evaluate(() => {
      const { closed, printed, location } = (window as unknown as { popup: Window & { printed: number } }).popup;
      return { closed, printed, shows: location.href.split(":")[0] };
    });
  await page.goto("/label-templates/print?tab=assets");
  await page.locator("#template").click();
  await page.getByRole("option", { name: /Bin label/ }).click();
  await page.getByRole("button", { name: "Print", exact: true }).click();
  await expect.poll(popup).toEqual({ closed: false, printed: 0, shows: "blob" });
  await expect(page.getByRole("button", { name: "Print", exact: true })).toBeEnabled();
  await page.getByRole("link", { name: "Back to Label templates" }).click();
  await expect(page).toHaveURL(/\/label-templates$/);
  await page.evaluate(() => (window as unknown as { popup: Window }).popup.onload?.(new Event("load")));
  expect(await popup()).toEqual({ closed: true, printed: 0, shows: "blob" });
});

test.describe("a new label", () => {
  const size = (page: Page) => page.getByRole("dialog").getByRole("combobox", { name: "Label size" });
  async function open(page: Page) {
    await page.getByRole("button", { name: "Add template" }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
  }

  test("starts as the most common sheet label, and as nothing else once something is chosen", async ({ page }) => {
    await demo(page);
    // The page asks for them too, apart from the dialog.
    const hold = Promise.withResolvers<void>();
    await page.route("**/api/v1/label-templates/presets", async route => {
      await hold.promise;
      await route.continue();
    });
    await page.goto("/label-templates");
    await open(page);
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Template name").fill("Typed first");
    await expect(size(page)).toContainText("Custom dimensions");
    hold.resolve();
    // Late presets still count, as long as the size is untouched.
    await expect(size(page)).toContainText("Avery 5160/8160");
    await expect(dialog.getByLabel("Template name")).toHaveValue("Typed first");
    await expect(dialog.getByText("3 columns × 10 rows per page")).toBeVisible();

    await size(page).click();
    await page.getByRole("option", { name: "Custom dimensions" }).click();
    await expect(size(page)).toContainText("Custom dimensions");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toHaveCount(0);
    await open(page);
    await expect(size(page)).toContainText("Avery 5160/8160");
  });

  test("keeps a size that was typed while the presets were on their way, and works without them", async ({ page }) => {
    await demo(page);
    const hold = Promise.withResolvers<void>();
    let fail = false;
    await page.route("**/api/v1/label-templates/presets", async route => {
      if (fail) return route.fulfill({ status: 500, json: { error: "made up" } });
      await hold.promise;
      await route.continue();
    });
    await page.goto("/label-templates");
    await open(page);
    const width = page.getByRole("dialog").getByLabel("Width");
    await width.fill("3");
    await width.blur();
    const loaded = page.waitForResponse("**/api/v1/label-templates/presets");
    hold.resolve();
    await loaded;
    await size(page).click();
    await expect(page.getByRole("option", { name: /5160\/8160/ })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(size(page)).toContainText("Custom dimensions");
    await expect(width).toHaveValue("3");

    fail = true;
    await page.reload();
    await open(page);
    await expect(size(page)).toContainText("Custom dimensions");
    await expect(page.getByRole("dialog").getByRole("button", { name: "Add", exact: true })).toBeEnabled();
  });
});

test.describe("the label editor", () => {
  const text = {
    type: "Textbox",
    version: "6.0.0",
    left: 40,
    top: 30,
    width: 300,
    text: "{{item_name}}",
    fontSize: 28,
    fontFamily: "Arial",
    fill: "#000000",
  };

  test("says which preset a custom size matches, and takes it only when asked", async ({ page, request }) => {
    const account = await signIn(page, request);
    // The second object is off the canvas, as after a change of the size.
    // A border that is off keeps its values.
    const canvasData = {
      version: "6.0.0",
      objects: [text, { ...text, left: 4000, top: 3000 }],
      labelBorder: { enabled: false, width: 2, inset: 3, color: "#ff0000" },
      autoLength: false,
    };
    const { id } = await label(account, "Bin label", { canvasData });
    const get = () => account.call<LabelTemplateOut>("get", `/label-templates/${id}`);
    const save = async () => {
      const saved = page.waitForResponse(r => r.request().method() === "PUT" && r.url().endsWith(id));
      await page.getByRole("button", { name: "Save", exact: true }).click();
      expect((await saved).ok()).toBe(true);
    };
    await page.goto(`/label-templates/${id}/edit`);
    const header = page.getByRole("button", { name: /300 dpi/ });
    await expect(header).toContainText("Custom · same size as Avery 5160/8160");
    // The object is brought back for editing, but nothing was edited: what is stored stays as it is.
    await expect(page.getByRole("tab", { name: "Layers 2" })).toBeVisible();
    await expect(page.getByText("Unsaved changes")).toHaveCount(0);
    const { updatedAt: _first, ...before } = await get();
    expect(before.preset || "").toBe("");
    expect(before.canvasData).toEqual(canvasData);
    await save();
    const { updatedAt: _second, ...after } = await get();
    expect(after).toEqual(before);

    // An edit takes the object along to where it is shown.
    await page.getByRole("tab", { name: /^Layers/ }).click();
    await page.getByText("{{item_name}}", { exact: true }).first().click();
    await page.getByRole("button", { name: "Toggle bold" }).click();
    await expect(page.getByText("Unsaved changes")).toBeVisible();
    // Taking every edit back leads to what is stored.
    await page.getByRole("button", { name: "Undo" }).click();
    await expect(page.getByText("Unsaved changes")).toHaveCount(0);
    await save();
    expect((await get()).canvasData).toEqual(canvasData);
    await page.getByText("{{item_name}}", { exact: true }).first().click();
    await page.getByRole("button", { name: "Toggle bold" }).click();
    await expect(page.getByText("Unsaved changes")).toBeVisible();
    await save();
    const edited = (await get()).canvasData as typeof canvasData;
    expect(edited.labelBorder).toEqual(canvasData.labelBorder);
    expect(edited.objects).toHaveLength(2);
    expect(Math.max(...edited.objects.map(object => object.left))).toBeLessThan(300);

    await header.click();
    await expect(page.getByText("The preset also prints the labels where they are on that sheet.")).toBeVisible();
    await page.getByRole("button", { name: "Use Avery 5160/8160" }).click();
    await expect(header).toContainText(/^\s*Avery 5160\/8160/);
    await expect(page.getByRole("button", { name: "Use Avery 5160/8160" })).toHaveCount(0);
    expect((await get()).preset || "").toBe("");
    await save();
    expect((await get()).preset).toBe("avery_5160");
  });

  test("does not speak of a sheet for a label that comes on a roll", async ({ page, request }) => {
    const account = await signIn(page, request);
    const { id } = await label(account, "Address label", { width: 28.6, height: 89 });
    await page.goto(`/label-templates/${id}/edit`);
    const header = page.getByRole("button", { name: /300 dpi/ });
    await expect(header).toContainText("Custom · same size as Dymo 30252");
    await header.click();
    await expect(page.getByText("The preset keeps the dimensions fixed to that label.")).toBeVisible();
    await expect(page.getByText(/on that sheet/)).toHaveCount(0);
  });

  test("offers no preset to a label that is laid out by itself", async ({ page, request }) => {
    const account = await signIn(page, request);
    const { id } = await label(account, "Own sheet", {
      sheetLayout: {
        columns: 2,
        rows: 3,
        pageWidth: 215.9,
        pageHeight: 279.4,
        marginTop: 5,
        marginLeft: 5,
        gutterH: 2,
        gutterV: 2,
      },
    });
    await page.goto(`/label-templates/${id}/edit`);
    const header = page.getByRole("button", { name: /300 dpi/ });
    await expect(header).toContainText("Custom dimensions");
    await header.click();
    await expect(page.getByLabel("Template name").last()).toBeVisible();
    await expect(page.getByRole("button", { name: /^Use / })).toHaveCount(0);
  });

  for (const width of [1440, 820, 390])
    test(`keeps the design in place when the text tools appear, ${width} px wide`, async ({ page, request }) => {
      const account = await signIn(page, request);
      const { id } = await label(account, "Bin label", { canvasData: { version: "6.0.0", objects: [text] } });
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/label-templates/${id}/edit`);
      const canvas = page.locator("canvas").first();
      await expect(canvas).toBeVisible({ timeout: 15_000 });
      await page.getByRole("tab", { name: /^Layers/ }).click();
      // In the page, not in the window: a click can scroll.
      const top = () => canvas.evaluate(element => Math.round(element.getBoundingClientRect().top + window.scrollY));
      const before = await top();
      await expect(page.getByText("Select a text element")).toHaveCount(0);
      await page.getByText("{{item_name}}", { exact: true }).click();
      await expect(page.getByRole("button", { name: "Toggle bold" })).toBeVisible();
      expect(await top()).toBe(before);
      // Every tool has a name, and the last one can be reached.
      for (const name of ["Font size", "Text color", "Text width"])
        await expect(page.getByLabel(name, { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Auto-fit text" }).click();
      await expect(page.getByRole("checkbox", { name: "Auto-fit text" })).toBeInViewport();
    });

  test("fits its header on a phone, also with the name of a preset", async ({ page, request }) => {
    const account = await signIn(page, request);
    const { id } = await label(account, "Bin label");
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/label-templates/${id}/edit`);
    const header = page.getByRole("button", { name: /300 dpi/ });
    await expect(header).toContainText("same size as");
    const box = (await header.boundingBox())!;
    expect(box.x + box.width).toBeLessThanOrEqual(390 - 16);
  });
});
