import { expect, test, type Page } from "../playwright";
import { signIn, type Account } from "./account";

test.use({ serviceWorkers: "block" });
test.describe.configure({ timeout: 120_000 });

const template = async (account: Account, name: string, values: Record<string, unknown> = {}) =>
  (
    await account.call<{ id: string }>("post", "/templates", {
      name,
      description: "",
      notes: "",
      defaultName: "",
      defaultDescription: "",
      defaultQuantity: 1,
      defaultInsured: false,
      defaultManufacturer: "",
      defaultModelNumber: "",
      defaultLifetimeWarranty: false,
      defaultWarrantyDetails: "",
      defaultLocationId: null,
      defaultTagIds: [],
      includeWarrantyFields: false,
      includePurchaseFields: false,
      includeSoldFields: false,
      fields: [],
      ...values,
    })
  ).id;
const card = (page: Page, name: string) => page.getByRole("main").getByRole("group", { name, exact: true });
const form = (page: Page) => page.getByRole("dialog", { name: "Add item" });
const remembered = (page: Page) => page.evaluate(() => localStorage.getItem("homebox:lastUsedTemplate"));

test("a template card names its actions and starts an item with the template", async ({ page, request }) => {
  const account = await signIn(page, request);
  await account.location("House");
  const drill = await template(account, "Power tool", { defaultName: "Cordless drill", defaultQuantity: 3 });
  await template(account, "Book");
  await page.goto("/templates");

  // Nothing on the card is only an icon, except the menu, which has a name.
  const tool = card(page, "Power tool");
  await expect(tool.getByRole("link", { name: "Power tool" })).toHaveAttribute("href", `/template/${drill}`);
  await expect(tool.getByRole("button", { name: "Add item" })).toHaveText("Add item");
  await expect(tool.getByRole("link", { name: "Edit" })).toHaveText("Edit");

  await tool.getByRole("button", { name: "Add item" }).click();
  await expect(form(page).getByText("Using template: Power tool")).toBeVisible();
  await expect(form(page).getByLabel(/^Item name/)).toHaveValue("Cordless drill");
  await expect(form(page).getByLabel("Item quantity")).toHaveValue("3");
  await page.keyboard.press("Escape");
  await expect(form(page)).toBeHidden();

  // It was for this item only: the next one starts without it.
  expect(await remembered(page)).toBeNull();
  await page.getByRole("button", { name: "Add", exact: true }).last().click();
  await expect(page.getByRole("dialog", { name: /template/i })).toBeVisible();
  await page.keyboard.press("Escape");
  await page.goto("/home");
  await expect(page.getByRole("main").getByRole("heading").first()).toBeVisible();
  await page.keyboard.press("Shift+Digit1");
  await expect(form(page)).toBeVisible();
  await expect(form(page).getByText(/^Using template/)).toHaveCount(0);
  await expect(form(page).getByLabel(/^Item name/)).toHaveValue("");
});

test("several items can be added from one template", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  await template(account, "Power tool", { defaultName: "Cordless drill", defaultLocationId: house });
  await page.goto("/templates");
  await card(page, "Power tool").getByRole("button", { name: "Add item" }).click();
  const name = form(page).getByLabel(/^Item name/);
  await expect(name).toHaveValue("Cordless drill");
  await name.fill("Drill 1");
  await form(page).getByRole("button", { name: "Add and start another" }).click();
  await expect(name).toHaveValue("Cordless drill");
  await expect(form(page).getByText("Using template: Power tool")).toBeVisible();
  await name.fill("Drill 2");
  await form(page).getByRole("button", { name: "Add", exact: true }).click();
  await expect(page).toHaveURL(/\/item\//);
  const { items } = await account.call<{ items: { name: string }[] }>("get", "/entities?isLocation=false");
  expect(items.map(item => item.name).sort()).toEqual(["Drill 1", "Drill 2"]);
});

test("Edit on a card opens the editor of the template, once", async ({ page, request }) => {
  const account = await signIn(page, request);
  const id = await template(account, "Power tool");
  await page.goto("/templates");
  await card(page, "Power tool").getByRole("link", { name: "Edit" }).click();
  const editor = page.getByRole("dialog", { name: "Edit template" });
  await expect(editor.getByLabel("Template name")).toHaveValue("Power tool");
  await expect(page).toHaveURL(`/template/${id}`);
  await page.keyboard.press("Escape");
  await expect(editor).toBeHidden();
  await page.reload();
  await expect(page.getByRole("heading", { level: 1, name: "Power tool" })).toBeVisible();
  await expect(editor).toHaveCount(0);

  await page.getByRole("main").getByRole("button", { name: "Add item" }).click();
  await expect(form(page).getByText("Using template: Power tool")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(form(page)).toBeHidden();
  // Back goes to the list, not to an address that opens the editor again.
  await page.goBack();
  await expect(page).toHaveURL("/templates");
});

test("a card duplicates and deletes from its menu", async ({ page, request }) => {
  const account = await signIn(page, request);
  await template(account, "Power tool");
  await page.goto("/templates");
  await card(page, "Power tool").getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Duplicate" }).click();
  await card(page, "Power tool (Copy)").getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete template" }).click();
  await expect(card(page, "Power tool (Copy)")).toHaveCount(0);
  await expect(card(page, "Power tool")).toBeVisible();
});

test("a template that cannot be loaded leaves an ordinary form", async ({ page, request }) => {
  const account = await signIn(page, request);
  const id = await template(account, "Power tool", { defaultName: "Cordless drill" });
  await page.route(`**/api/v1/templates/${id}`, route => route.fulfill({ status: 500, json: { error: "x" } }));
  await page.goto("/templates");
  await card(page, "Power tool").getByRole("button", { name: "Add item" }).click();
  await expect(page.getByText("Failed to load template details")).toBeVisible();
  await expect(form(page).getByLabel(/^Item name/)).toHaveValue("");
  await expect(form(page).getByText(/^Using template/)).toHaveCount(0);
  await expect(form(page).getByLabel(/^Item name/)).toBeEditable();
});

test("a chosen template that comes late is kept when the item type changes meanwhile", async ({ page, request }) => {
  const account = await signIn(page, request);
  const id = await template(account, "Power tool", { defaultName: "Cordless drill" });
  const other = await template(account, "Book", { defaultName: "Novel" });
  await account.call("post", "/entity-types", { name: "Reading", isLocation: false, defaultTemplateId: other });
  const release = Promise.withResolvers<void>();
  await page.route(`**/api/v1/templates/${id}`, async route => {
    await release.promise;
    await route.continue();
  });
  await page.goto("/templates");
  await card(page, "Power tool").getByRole("button", { name: "Add item" }).click();
  await form(page).getByRole("combobox", { name: "Item type" }).click();
  await page.getByRole("option", { name: "Reading" }).click();
  release.resolve();
  await expect(form(page).getByText("Using template: Power tool")).toBeVisible();
  await expect(form(page).getByLabel(/^Reading name/)).toHaveValue("Cordless drill");
  await expect(form(page).getByRole("combobox", { name: "Item type" })).toHaveText(/Reading/);
});

test("a chosen template survives entering a barcode before anything was loaded", async ({ page, request }) => {
  const account = await signIn(page, request);
  await template(account, "Power tool", { defaultName: "Cordless drill", defaultQuantity: 3 });
  const release = Promise.withResolvers<void>();
  await page.route("**/api/v1/entity-types*", async route => {
    await release.promise;
    await route.continue();
  });
  await page.goto("/templates");
  await card(page, "Power tool").getByRole("button", { name: "Add item" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Enter barcode", exact: true }).click();
  const lookup = page.getByRole("dialog", { name: "Import product" });
  await lookup.getByLabel("Product's barcode").fill("4006381333931");
  await lookup.getByRole("button", { name: "Use barcode only" }).click();
  release.resolve();
  await expect(form(page).getByText("Using template: Power tool")).toBeVisible();
  await expect(form(page).getByLabel(/^Item name/)).toHaveValue("Cordless drill");
  await expect(form(page).getByLabel("Item quantity")).toHaveValue("3");
  expect(await remembered(page)).toBeNull();
});

test("a template whose answer broke off is not used", async ({ page, request }) => {
  const account = await signIn(page, request);
  const id = await template(account, "Power tool", { defaultName: "Cordless drill" });
  await page.route(`**/api/v1/templates/${id}`, route =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"id":' })
  );
  await page.goto("/templates");
  await card(page, "Power tool").getByRole("button", { name: "Add item" }).click();
  await expect(page.getByText("Failed to load template details")).toBeVisible();
  await expect(form(page).getByText(/^Using template/)).toHaveCount(0);
  await expect(form(page).getByLabel("Item quantity")).toHaveValue("1");
});
