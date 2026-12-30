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

test("nothing is downloaded or printed after the page was left", async ({ page }) => {
  await demo(page);
  const id = randomUUID();
  await page.route("**/api/v1/label-templates", route =>
    route.fulfill({ json: [{ id, name: "Slow label", preset: "", width: 30, height: 20 }] })
  );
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

test.describe("a new label", () => {
  const size = (page: Page) => page.getByRole("dialog").getByRole("combobox", { name: "Label size" });
  async function open(page: Page) {
    await page.getByRole("button", { name: "Add template" }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
  }

  test("starts as the most common sheet label, and as nothing else once something is chosen", async ({ page }) => {
    await demo(page);
    let release: (() => void) | undefined;
    await page.route("**/api/v1/label-templates/presets", async route => {
      await new Promise<void>(resolve => (release = resolve));
      await route.continue();
    });
    await page.goto("/label-templates");
    await open(page);
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Template name").fill("Typed first");
    await expect(size(page)).toContainText("Custom dimensions");
    await expect.poll(() => !!release).toBe(true);
    release!();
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
    const { id } = await label(account, "Bin label", {
      canvasData: { version: "6.0.0", objects: [text, { ...text, left: 4000, top: 3000 }] },
    });
    const get = () => account.call<LabelTemplateOut>("get", `/label-templates/${id}`);
    const save = async () => {
      const saved = page.waitForResponse(r => r.request().method() === "PUT" && r.url().endsWith(id));
      await page.getByRole("button", { name: "Save", exact: true }).click();
      expect((await saved).ok()).toBe(true);
    };
    await page.goto(`/label-templates/${id}/edit`);
    const header = page.getByRole("button", { name: /300 dpi/ });
    await expect(header).toContainText("Custom · same size as Avery 5160/8160");
    // The first save writes the design the way the editor writes every design. After that, saving changes nothing.
    await save();
    const { updatedAt: _first, ...before } = await get();
    expect(before.preset || "").toBe("");
    expect((before.canvasData as { objects: unknown[] }).objects).toHaveLength(2);
    await page.reload();
    await expect(header).toContainText("Custom · same size as Avery 5160/8160");
    await save();
    const { updatedAt: _second, ...after } = await get();
    expect(after).toEqual(before);

    await header.click();
    await page.getByRole("button", { name: "Use Avery 5160/8160" }).click();
    await expect(header).toContainText(/^\s*Avery 5160\/8160/);
    await expect(page.getByRole("button", { name: "Use Avery 5160/8160" })).toHaveCount(0);
    expect((await get()).preset || "").toBe("");
    await save();
    expect((await get()).preset).toBe("avery_5160");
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

  test("keeps the design in place when the text tools appear", async ({ page, request }) => {
    const account = await signIn(page, request);
    const { id } = await label(account, "Bin label", { canvasData: { version: "6.0.0", objects: [text] } });
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`/label-templates/${id}/edit`);
    const canvas = page.locator("canvas").first();
    await expect(canvas).toBeVisible();
    await page.getByRole("tab", { name: /^Layers/ }).click();
    const before = await canvas.boundingBox();
    await expect(page.getByText("Select a text element")).toHaveCount(0);
    await page.getByText("{{item_name}}", { exact: true }).click();
    await expect(page.getByRole("button", { name: "Bold" })).toBeVisible();
    expect(await canvas.boundingBox()).toEqual(before);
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
