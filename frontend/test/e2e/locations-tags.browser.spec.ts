import { expect, test, type Locator, type Page } from "../playwright";
import type { EntityOut } from "../../lib/api/types/data-contracts";
import { change, signIn } from "./account";

test.use({ serviceWorkers: "block" });
test.describe.configure({ timeout: 120_000 });

const wide = { width: 1440, height: 900 };
const phone = { width: 390, height: 844 };

const main = (page: Page) => page.getByRole("main");
const tagList = (page: Page) => main(page).getByRole("list", { name: "Tags", exact: true });
const box = async (locator: Locator) => (await locator.boundingBox())!;

test("a location shows its whole path, its child locations first, and its notes", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  const cellar = await account.location("Cellar", house);
  const rack = await account.location("Rack", cellar);
  for (let n = 1; n <= 14; n++) await account.location(`Shelf ${n}`, rack);
  await account.item("Drill", rack);
  await change(account, rack, { description: "Beside the door", notes: "The key is **under** the mat" });

  await page.setViewportSize(wide);
  await page.goto(`/location/${rack}`);
  await expect(page.getByRole("heading", { level: 1, name: "Rack" })).toBeVisible();
  const path = main(page).getByRole("navigation", { name: "breadcrumb" });
  await expect(path.getByRole("link")).toHaveText(["House", "Cellar"]);
  await expect(path.getByRole("link", { name: "House" })).toHaveAttribute("href", `/location/${house}`);

  // In sight without a tab, and no tab is left for them.
  const notes = page.getByRole("group", { name: "Notes" });
  await expect(notes).toContainText("The key is under the mat");
  await expect(page.getByRole("tab")).toHaveCount(0);

  const children = page.getByRole("region", { name: "Child locations" });
  const cards = children.getByRole("link");
  await expect(cards).toHaveCount(12);
  await expect(cards.last()).toContainText("Shelf 12");
  const items = page.getByRole("heading", { name: "Items", exact: true });
  expect((await box(children)).y).toBeLessThan((await box(items)).y);
  const all = children.getByRole("button", { name: "Show all 14 locations" });
  await expect(all).toHaveAttribute("aria-expanded", "false");
  // Safari does not focus a button that is clicked.
  await all.focus();
  await page.keyboard.press("Enter");
  await expect(cards).toHaveCount(14);
  const less = children.getByRole("button", { name: "Show less" });
  await expect(less).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(cards).toHaveCount(12);

  // Another location starts with its own.
  await path.getByRole("link", { name: "Cellar" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Cellar" })).toBeVisible();
  await expect(path.getByRole("link")).toHaveText(["House"]);
  await expect(notes).toHaveCount(0);
});

test("a location keeps its direct parent when its path cannot be loaded", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  const cellar = await account.location("Cellar", house);
  const rack = await account.location("Rack", cellar);
  await page.route(`**/api/v1/entities/${rack}/path`, route => route.fulfill({ status: 500, json: { error: "x" } }));
  const answered = page.waitForResponse(`**/api/v1/entities/${rack}/path`);
  await page.goto(`/location/${rack}`);
  await answered;
  await expect(main(page).getByRole("navigation", { name: "breadcrumb" }).getByRole("link")).toHaveText(["Cellar"]);
});

test("custom fields have a tab of their own, and an old link to the details without them opens the contents", async ({
  page,
  request,
}) => {
  const account = await signIn(page, request);
  const plain = await account.location("Plain");
  await change(account, plain, { notes: "Only a note" });
  const measured = await account.location("Measured");
  const field = { name: "Width", type: "text", textValue: "80 cm", numberValue: 0, booleanValue: false };
  await change(account, measured, { fields: [field] });

  await page.goto(`/location/${plain}?tab=details`);
  await expect(page.getByRole("group", { name: "Notes" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Items", exact: true })).toBeVisible();
  await expect(page.getByRole("tab")).toHaveCount(0);
  await page.goto(`/location/${measured}?tab=details`);
  await expect(page.getByRole("tab", { name: "Custom fields" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tabpanel", { name: "Custom fields" })).toContainText("80 cm");
});

test("saving a location without a change keeps everything that is stored", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  const rack = await account.location("Rack", house);
  const tag = await account.tag("Heavy");
  const fields = [
    { name: "Width", type: "text", textValue: "80 cm", numberValue: 0, booleanValue: false },
    { name: "Shelves", type: "number", textValue: "", numberValue: 4, booleanValue: false },
    { name: "Locked", type: "boolean", textValue: "", numberValue: 0, booleanValue: true },
  ];
  await change(account, rack, {
    fields,
    description: "Beside the door ",
    notes: "One\n\n* two",
    tagIds: [tag],
    manufacturer: "Example",
    purchasePrice: 12.5,
    insured: true,
  });
  const stored = await account.get(rack);

  await page.goto(`/location/${rack}/edit`);
  await expect(page.getByLabel("Name", { exact: true }).first()).toHaveValue("Rack");
  // The fields are open because there are some, without a switch for it.
  await expect(page.getByRole("button", { name: /^Custom fields/ })).toHaveAttribute("aria-expanded", "true");
  await expect(page.getByRole("switch", { name: "Advanced" })).toHaveCount(0);
  await expect(page.getByRole("combobox", { name: "Type", exact: true })).toBeVisible();
  await expect(page.getByText("Item type", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/location/${rack}$`));
  const without = ({ updatedAt: _, ...rest }: EntityOut) => ({
    ...rest,
    fields: rest.fields.map(({ id: _id, ...field }) => field),
    parent: rest.parent?.id,
  });
  expect(without(await account.get(rack))).toEqual(without(stored));
});

test("leaving a changed location asks first, also for another collection", async ({ page, request }) => {
  const account = await signIn(page, request);
  const rack = await account.location("Rack");
  const second = await account.call<{ id: string }>("post", "/groups", { name: "Second collection" });
  const name = page.getByLabel("Name", { exact: true });
  const dialog = page.getByRole("alertdialog", { name: "Discard changes" });

  await page.goto(`/location/${rack}`);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(name).toHaveValue("Rack");
  // Nothing changed: no question.
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/location/${rack}$`));

  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await name.fill("Rack two");
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(name).toHaveValue("Rack two");

  await page.getByRole("combobox", { name: "Select collection" }).click();
  await page.getByRole("option", { name: "Second collection" }).click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(name).toHaveValue("Rack two");
  await expect(page.getByRole("combobox", { name: "Select collection" })).toContainText("Fixture");

  await page.getByRole("combobox", { name: "Select collection" }).click();
  await page.getByRole("option", { name: "Second collection" }).click();
  await dialog.getByRole("button", { name: /^(Discard changes|Confirm)$/ }).click();
  await expect(page.getByRole("combobox", { name: "Select collection" })).toContainText("Second collection");
  expect(second.id).toBeTruthy();
  expect((await account.get(rack)).name).toBe("Rack");
});

test("a file added to a location leaves the form alone, and a failed save keeps it", async ({ page, request }) => {
  const account = await signIn(page, request);
  const rack = await account.location("Rack");
  const saves: string[] = [];
  page.on("request", sent => {
    if (sent.method() === "PUT" && sent.url().endsWith(`/entities/${rack}`)) saves.push(sent.url());
  });
  await page.goto(`/location/${rack}/edit`);
  const name = page.getByLabel("Name", { exact: true });
  await expect(name).toHaveValue("Rack");
  // No empty list where there are no files.
  const attachments = page.getByRole("listitem").filter({ hasText: "manual.txt" });
  await expect(attachments).toHaveCount(0);
  await name.fill("Rack two");
  const chooser = page.waitForEvent("filechooser");
  await page.getByText("Drag and drop files here").click();
  await (await chooser).setFiles({ name: "manual.txt", mimeType: "text/plain", buffer: Buffer.from("Manual") });
  await expect(attachments).toHaveCount(1);
  await expect(page.getByText("Attachment uploaded")).toBeVisible();
  await expect(name).toHaveValue("Rack two");
  expect(saves).toEqual([]);
  expect((await account.get(rack)).name).toBe("Rack");

  await page.route(`**/api/v1/entities/${rack}`, route =>
    route.request().method() === "PUT" ? route.fulfill({ status: 500, json: { error: "x" } }) : route.fallback()
  );
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Could not save the location")).toBeVisible();
  await expect(name).toHaveValue("Rack two");
  await page.unroute(`**/api/v1/entities/${rack}`);
  await name.press("ControlOrMeta+s");
  await expect(page).toHaveURL(new RegExp(`/location/${rack}$`));
  const stored = await account.get(rack);
  expect(stored.name).toBe("Rack two");
  expect(stored.attachments).toHaveLength(1);
});

test("the preview of a Markdown field is a button that stays pressed", async ({ page, request }) => {
  const account = await signIn(page, request);
  const rack = await account.location("Rack");
  await page.goto(`/location/${rack}/edit`);
  await page.getByLabel("Notes", { exact: true }).fill("The key is **here**");
  const preview = page.getByRole("button", { name: "Preview: Notes" });
  await expect(preview).toHaveAttribute("aria-pressed", "false");
  await preview.click();
  await expect(preview).toHaveAttribute("aria-pressed", "true");
  await expect(page.locator("strong", { hasText: "here" })).toBeVisible();
  await preview.click();
  await expect(page.locator("strong", { hasText: "here" })).toHaveCount(0);
});

test("adding a location says so when its name is already there, and still adds it", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  await account.location("Shelf 1", house);
  const note = page.getByText("“Shelf 1” already exists here. You can still use this name.");

  await page.goto(`/location/${house}`);
  await expect(page.getByRole("heading", { level: 1, name: "House" })).toBeVisible();
  await page.keyboard.press("Shift+Digit2");
  const dialog = page.getByRole("dialog", { name: /^Add (location|item)$/ });
  await expect(dialog.getByRole("combobox", { name: "Type", exact: true })).toBeVisible();
  await expect(dialog.getByText("Item type")).toHaveCount(0);
  await expect(dialog.getByRole("combobox", { name: "Parent location" })).toContainText("House");
  const name = dialog.getByLabel("Location name");
  await name.fill("Shelf 2");
  await expect(note).toHaveCount(0);
  await name.fill(" shelf 1 ");
  await expect(note).toBeVisible();
  // An item is not a sibling of a location, and its type has its own label.
  await dialog.getByRole("combobox", { name: "Type", exact: true }).click();
  await page.getByRole("option", { name: "Item", exact: true }).click();
  await expect(dialog.getByRole("combobox", { name: "Item type" })).toBeVisible();
  await expect(note).toHaveCount(0);
  await dialog.getByRole("combobox", { name: "Item type" }).click();
  await page.getByRole("option", { name: "Location", exact: true }).click();
  await expect(note).toBeVisible();
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect.poll(async () => (await account.get(house)).children?.length).toBe(2);
});

test("a tag says so when its name is already beside it", async ({ page, request }) => {
  const account = await signIn(page, request);
  const parent = await account.tag("Tools parent");
  await account.tag("Sharp", parent);
  const other = await account.tag("Sharp tools", parent);
  const note = page.getByText("“Sharp” already exists here. You can still use this name.");

  await page.goto(`/tag/${other}`);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  const name = page.getByRole("dialog").getByLabel("Tag name");
  await expect(name).toHaveValue("Sharp tools");
  await expect(note).toHaveCount(0);
  await name.fill("SHARP");
  await expect(note).toBeVisible();
  await page.keyboard.press("Escape");

  // At the top there is none of that name.
  await page.goto("/tags");
  await expect(page.getByRole("link", { name: "Tools parent" })).toBeVisible();
  await page.keyboard.press("Shift+Digit3");
  const added = page.getByRole("dialog").getByLabel("Tag name");
  await added.fill("Sharp");
  await expect(note).toHaveCount(0);
  await added.fill("tools parent");
  await expect(page.getByText("“Tools parent” already exists here.")).toBeVisible();
});

test("the tree buttons keep their text, and counts stay whole, on a phone", async ({ page, request }) => {
  const account = await signIn(page, request);
  const long = await account.location("Storage unit 204 behind the workshop with the green door and the ramp");
  for (let n = 0; n < 12; n++) await account.item(`Thing ${n}`, long);
  await page.setViewportSize(phone);
  await page.goto("/locations");
  for (const name of ["Expand all", "Collapse all", "Show items"]) {
    const button = page.getByRole("button", { name, exact: true });
    await expect(button.getByText(name)).toBeVisible();
    const { x, width } = await box(button);
    expect(x).toBeGreaterThanOrEqual(0);
    expect(x + width).toBeLessThanOrEqual(phone.width);
  }
  const count = main(page).getByTestId("location-count").filter({ hasText: "12" });
  await expect(count).toBeVisible();
  expect((await box(count)).height).toBeLessThan(30);
  await page.goto("/tags");
  await expect(page.getByRole("button", { name: "Expand all" }).getByText("Expand all")).toBeVisible();
});

test("many tags take two rows until all are asked for", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  const tags: string[] = [];
  // Names of one width, so that the order of the tags does not count.
  for (let n = 10; n < 34; n++) tags.push(await account.tag(`Measure ${n}`));
  const many = await account.item("Calliper", house, tags);
  const few = await account.item("Ruler", house, tags.slice(0, 2));
  await change(account, house, { tagIds: tags });

  for (const [path, size] of [
    [`/item/${many}`, wide],
    [`/item/${many}`, phone],
    [`/location/${house}`, phone],
  ] as const) {
    await page.setViewportSize(size);
    await page.goto(path);
    const show = page.getByRole("button", { name: "Show all 24 tags" });
    await expect(show).toHaveAttribute("aria-expanded", "false");
    const chips = tagList(page).getByRole("link");
    const shown = await chips.count();
    expect(shown).toBeGreaterThan(1);
    expect(shown).toBeLessThan(24);
    const rows = new Set<number>();
    for (const chip of await chips.all()) rows.add(Math.round((await box(chip)).y));
    expect(rows.size).toBe(2);
    await show.focus();
    await page.keyboard.press("Enter");
    await expect(chips).toHaveCount(24);
    await expect(page.getByRole("button", { name: "Show fewer tags" })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(chips).toHaveCount(shown);
  }
  // The rows follow the width.
  const chips = tagList(page).getByRole("link");
  const narrow = await chips.count();
  await page.setViewportSize(wide);
  await expect.poll(() => chips.count()).toBeGreaterThan(narrow);

  await page.goto(`/item/${few}`);
  await expect(chips).toHaveCount(2);
  await expect(page.getByRole("button", { name: /^Show (all|fewer)/ })).toHaveCount(0);
});

test("the value of a tag says that it is a total", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  const tag = await account.tag("Heavy");
  const item = await account.item("Drill", house, [tag]);
  await change(account, item, { purchasePrice: 40, setPurchasePriceKnown: true });
  await page.goto(`/tag/${tag}`);
  await expect(main(page).getByText(/^Total value:\s*\$40\.00$/)).toBeVisible();
});
