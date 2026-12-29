import { expect, test, type Locator, type Page } from "../playwright";
import { setSessionCookies } from "./session";

// Behind UTC, a stored midnight falls on the previous local day.
test.use({ timezoneId: "America/Chicago", testIdAttribute: "data-test-id" });

type Field = {
  name: string;
  type: string;
  textValue?: string;
  numberValue?: number;
  booleanValue?: boolean;
  timeValue?: string;
};

const instant = "2026-03-14T13:14:15.987654Z";
const typed: Field[] = [
  { name: "Shelf count", type: "number", numberValue: 3 },
  { name: "Calibrated", type: "boolean", booleanValue: true },
  { name: "Last inspected", type: "time", timeValue: "2026-03-14T00:00:00Z" },
  { name: "Finish", type: "text", textValue: "Matte black" },
];

async function collection(page: Page) {
  const email = `typed-fields-${crypto.randomUUID()}@example.com`;
  const password = "Typed field fixture password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Typed fields", email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

async function create(page: Page, kind: "item" | "location", fields: Field[]) {
  const types = await (await page.request.get("/api/v1/entity-types")).json();
  const created = await page.request.post("/api/v1/entities", {
    data: {
      name: `Typed ${kind}`,
      quantity: 1,
      entityTypeId: types.find((type: { isLocation: boolean }) => type.isLocation === (kind === "location")).id,
      fields,
    },
  });
  expect(created.status(), await created.text()).toBe(201);
  return (await created.json()).id as string;
}

async function stored(page: Page, id: string) {
  const response = await page.request.get(`/api/v1/entities/${id}`);
  expect(response.ok()).toBe(true);
  return Object.fromEntries(((await response.json()).fields as Field[]).map(field => [field.name, field]));
}

async function openEditor(page: Page, kind: string, id: string) {
  await page.goto(`/${kind}/${id}/edit`);
  // An item names the section and opens it; a location still hides it behind a switch.
  const item = kind === "item";
  const toggle = item
    ? page.getByRole("group", { name: "Custom Fields" }).getByRole("button", { name: /Custom Fields/ })
    : page.getByRole("switch", { name: "Advanced" });
  await expect(toggle).toBeVisible();
  if ((await toggle.getAttribute(item ? "aria-expanded" : "aria-checked")) !== "true") await toggle.click();
  await expect(page.getByRole("heading", { name: "Custom Fields" })).toBeVisible();
  return toggle;
}

const row = (page: Page, name: string) => page.getByRole("group", { name, exact: true });

const dateInput = (field: Locator) => field.getByTestId("dp-input");

async function pickDay(page: Page, field: Locator, day: string) {
  await dateInput(field).click();
  await field.getByTestId(`dp-${day}`).click();
  await field.getByTestId("select-button").click();
}

/** Saves the form and returns the fields it sent. */
async function save(page: Page, kind: string, id: string) {
  const sent = page.waitForRequest(request => request.method() === "PUT" && request.url().includes(id));
  await page.getByRole("button", { name: kind === "item" ? "Save changes" : "Save", exact: true }).click();
  const request = await sent;
  expect((await request.response())?.ok()).toBe(true);
  await expect(page).toHaveURL(url => url.pathname === `/${kind}/${id}`);
  const path = new URL(request.url()).pathname;
  expect(path).toBe(`/api/v1/entities/${id}${kind === "item" ? "/detail-edit" : ""}`);
  const body = request.postDataJSON();
  const fields = (kind === "item" ? body.item.fields : body.fields) as Field[];
  return Object.fromEntries(fields.map(field => [field.name, field]));
}

for (const kind of ["item", "location"] as const) {
  test(`${kind} shows and edits custom fields by type`, async ({ page }) => {
    await collection(page);
    const id = await create(page, kind, typed);
    const before = await stored(page, id);

    await page.goto(`/${kind}/${id}`);
    const value = (name: string) =>
      page
        .locator("dt")
        .filter({ hasText: new RegExp(`^\\s*${name}\\s*$`) })
        .locator("..")
        .locator("dd");
    // A location keeps its fields on a tab that is not open at first.
    const showDetails = async () => {
      if (kind === "location") await page.getByRole("tab", { name: "Details" }).click();
      await expect(value("Shelf count")).toBeVisible();
    };
    await showDetails();
    await expect(value("Shelf count")).toHaveText("3");
    await expect(value("Calibrated")).toHaveText("Yes");
    await expect(value("Last inspected")).toContainText("03/14/2026");
    await expect(value("Finish")).toHaveText("Matte black");

    // An unrelated edit keeps every stored value.
    await openEditor(page, kind, id);
    await page.getByLabel("Name", { exact: false }).first().fill(`Renamed ${kind}`);
    expect(await save(page, kind, id)).toMatchObject(before);
    expect(await stored(page, id)).toEqual(before);

    await openEditor(page, kind, id);
    const count = row(page, "Shelf count").getByRole("spinbutton", { name: "Value" });
    await expect(count).toHaveValue("3");
    const calibrated = row(page, "Calibrated").getByRole("checkbox", { name: "Value" });
    await expect(calibrated).toBeChecked();
    const inspected = row(page, "Last inspected");
    await expect(dateInput(inspected)).toHaveValue(/14/);

    // A cleared or fractional number is refused before anything is sent.
    let writes = 0;
    const countWrites = (request: { method(): string }) => {
      if (request.method() === "PUT") writes++;
    };
    page.on("request", countWrites);
    for (const invalid of ["", "2.5"]) {
      await count.fill(invalid);
      await page.getByRole("button", { name: /^Save/ }).click();
      const refusal = page.getByText('"Shelf count" needs a whole number.');
      await expect(refusal).toBeVisible();
      await expect(refusal).toHaveCount(0, { timeout: 10_000 });
    }
    expect(writes).toBe(0);
    page.off("request", countWrites);

    await count.fill("0");
    await calibrated.click();
    await pickDay(page, inspected, "2026-03-20");
    const changed = {
      "Shelf count": { type: "number", numberValue: 0 },
      Calibrated: { type: "boolean", booleanValue: false },
      "Last inspected": { type: "time", timeValue: "2026-03-20T00:00:00Z" },
      Finish: { type: "text", textValue: "Matte black" },
    };
    expect(await save(page, kind, id)).toMatchObject(changed);
    expect(await stored(page, id)).toMatchObject(changed);
    await showDetails();
    await expect(value("Shelf count")).toHaveText("0");
    await expect(value("Calibrated")).toHaveText("No");
    await expect(value("Last inspected")).toContainText("03/20/2026");
  });

  test(`${kind} keeps the stored time of day when a date is cleared and picked again`, async ({ page }) => {
    await collection(page);
    const id = await create(page, kind, [{ name: "Recorded at", type: "time", timeValue: instant }]);
    const toggle = await openEditor(page, kind, id);
    await row(page, "Recorded at").getByRole("button", { name: "Clear value" }).click();
    await expect(dateInput(row(page, "Recorded at"))).toHaveValue("");
    await toggle.click();
    await expect(row(page, "Recorded at")).toBeHidden();
    await toggle.click();
    // The empty picker opens on the current month, so go to the stored one.
    const field = row(page, "Recorded at");
    await dateInput(field).click();
    await field.getByTestId("year-toggle-overlay-0").click();
    await field.getByTestId("2026").click();
    await field.getByTestId("month-toggle-overlay-0").click();
    await field.getByTestId("Mar").click();
    await field.getByTestId("dp-2026-03-14").click();
    await field.getByTestId("select-button").click();
    expect((await save(page, kind, id))["Recorded at"]!.timeValue).toBe(instant);
    expect((await stored(page, id))["Recorded at"]!.timeValue).toBe(instant);
  });
}

test("text left in a typed field stays stored and is shown in the edit form", async ({ page }) => {
  await collection(page);
  const id = await create(page, "item", []);
  const item = await (await page.request.get(`/api/v1/entities/${id}`)).json();
  // What the old form stored when someone typed into a typed field's text box.
  const fields = [
    { name: "Shelf count", type: "number", textValue: "7", numberValue: 3 },
    { name: "Product Barcode", type: "number", textValue: "036000291452", numberValue: 5 },
  ];
  const seeded = await page.request.put(`/api/v1/entities/${id}`, { data: { ...item, tagIds: [], fields } });
  expect(seeded.ok(), await seeded.text()).toBe(true);

  await openEditor(page, "item", id);
  await expect(row(page, "Shelf count").getByText("Text entered here earlier: 7")).toBeVisible();
  for (const [name, value] of [
    ["Shelf count", "8"],
    ["Product Barcode", "9"],
  ] as const) {
    await row(page, name).getByRole("spinbutton", { name: "Value" }).fill(value);
  }
  await save(page, "item", id);
  expect(await stored(page, id)).toMatchObject({
    "Shelf count": { type: "number", numberValue: 8, textValue: "7" },
    "Product Barcode": { type: "number", numberValue: 9, textValue: "036000291452" },
  });
});

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 390, height: 844 },
]) {
  test(`a lone date field's calendar can be used at ${viewport.width}px`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await collection(page);
    const id = await create(page, "item", [{ name: "Recorded at", type: "time", timeValue: instant }]);
    await openEditor(page, "item", id);
    await pickDay(page, row(page, "Recorded at"), "2026-03-20");
    await save(page, "item", id);
    expect((await stored(page, id))["Recorded at"]!.timeValue).toBe("2026-03-20T13:14:15.987654Z");
  });
}

test("a template preview shows the typed values its item gets", async ({ page }) => {
  await collection(page);
  const created = await page.request.post("/api/v1/templates", {
    data: {
      name: "Typed preview",
      defaultQuantity: 1,
      defaultName: "Item from typed preview",
      fields: [
        ...typed,
        { name: "East of UTC", type: "time", timeValue: "2026-03-14T00:00:00+10:00" },
        { name: "West of UTC", type: "time", timeValue: "2026-03-14T23:00:00-06:00" },
      ],
    },
  });
  expect(created.ok(), await created.text()).toBe(true);
  await page.goto("/home");
  await page.getByRole("button", { name: "Create", exact: true }).first().click();
  await page.getByRole("menuitem", { name: /Item/ }).first().click();
  const dialog = page.getByRole("dialog", { name: "Create" });
  // The dialog focuses its name field as it opens, which can close the list again.
  const option = page.getByRole("option", { name: "Typed preview" });
  await expect(async () => {
    if (!(await option.isVisible())) await dialog.getByRole("combobox", { name: "Apply a template" }).click();
    await option.click({ timeout: 2000 });
  }).toPass();
  await dialog.getByRole("button", { name: "Show defaults" }).click();
  const shown = (name: string) => dialog.locator("li").filter({ hasText: `${name}:` });
  await expect(shown("Shelf count")).toContainText("3");
  await expect(shown("Calibrated")).toContainText("Yes");
  await expect(shown("Last inspected")).toContainText("March 14th, 2026");
  await expect(shown("East of UTC")).toContainText("March 13th, 2026");
  await expect(shown("West of UTC")).toContainText("March 15th, 2026");

  await dialog.getByRole("combobox", { name: "Parent Location" }).click();
  await page.getByRole("option").first().click();
  await dialog.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page).toHaveURL(/\/item\//);
  const id = new URL(page.url()).pathname.split("/")[2]!;
  await expect(page.locator("dt", { hasText: "East of UTC" }).locator("..")).toContainText("03/13/2026");
  await expect(page.locator("dt", { hasText: "West of UTC" }).locator("..")).toContainText("03/15/2026");
  await openEditor(page, "item", id);
  await expect(dateInput(row(page, "East of UTC"))).toHaveValue("March 13th, 2026");
  await expect(dateInput(row(page, "West of UTC"))).toHaveValue("March 15th, 2026");
});
