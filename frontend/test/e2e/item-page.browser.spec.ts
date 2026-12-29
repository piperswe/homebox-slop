import { expect, test } from "../playwright";
import type { APIRequestContext, Page } from "@playwright/test";
import { setUpItemAs, setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

// A two-tone picture, so a broken thumbnail cannot pass for a photo.
const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64"
);

type Entity = { id: string; updatedAt: string; parent?: { id: string } } & Record<string, unknown>;

async function setup(page: Page, request: APIRequestContext, options: { garage?: boolean; cables?: boolean } = {}) {
  const { session, headers, group } = await setupGarage(request);
  const configure = async (garage: boolean) => {
    const saved = await request.put("/api/v1/groups", {
      headers,
      data: {
        name: group.name,
        currency: "usd",
        cablesEnabled: options.cables ?? false,
        garage: { enabled: garage },
      },
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
  };
  await configure(options.garage ?? true);
  await setSessionCookies(page, session);
  const types = (await (await request.get("/api/v1/entity-types", { headers })).json()) as {
    id: string;
    isLocation: boolean;
  }[];
  const send = async (method: "post" | "put", path: string, data: unknown) => {
    const response = await request[method](`/api/v1${path}`, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const create = async (name: string, data: object = {}) =>
    (await send("post", "/entities", { name, quantity: 1, ...data })).id as string;
  const read = async (id: string) =>
    (await (await request.get(`/api/v1/entities/${id}`, { headers })).json()) as Entity;
  const update = async (id: string, data: object) => {
    const item = await read(id);
    return send("put", `/entities/${id}`, { ...item, parentId: item.parent?.id, tagIds: [], ...data });
  };
  return {
    headers,
    create,
    read,
    update,
    configure,
    location: (name: string) => create(name, { entityTypeId: types.find(type => type.isLocation)!.id }),
    vehicle: async (name: string, facts?: object) => {
      const id = await create(name);
      await send("put", `/entities/${id}/vehicle`, { kind: "automobile", requestKey: crypto.randomUUID() });
      if (facts) await update(id, facts);
      return id;
    },
    attach: async (id: string, name: string, type: string, mimeType = "image/png", buffer = PNG, primary = false) => {
      const response = await request.post(`/api/v1/entities/${id}/attachments`, {
        headers,
        multipart: { file: { name, mimeType, buffer }, name, type, ...(primary && { primary: "true" }) },
      });
      expect(response.ok(), await response.text()).toBeTruthy();
    },
    report: async (id: string) =>
      (await request.get(`/api/v1/entities/${id}/ownership-costs`, { headers })).json() as Promise<
        Record<string, never> & { dispositionRecorded: boolean; disposition?: Record<string, string> }
      >,
  };
}

const tabs = (page: Page) => page.getByRole("tablist").first().getByRole("tab");
const save = (page: Page) => page.getByRole("button", { name: "Save changes" }).click();
const edited = (page: Page, id: string) => expect(page).toHaveURL(new RegExp(`/(item|garage)/${id}(\\?[^#]*)?$`));

test("an ordinary item shows only its own tabs and turns into a vehicle or cable from one menu entry", async ({
  page,
  request,
}) => {
  const data = await setup(page, request, { cables: true });
  const id = await data.create("Camera");
  await page.goto(`/item/${id}`);
  await expect(tabs(page)).toHaveText(["Overview", "Attachments", "Maintenance"]);
  await expect(page.getByRole("link", { name: /^Set up/ })).toHaveCount(0);

  await setUpItemAs(page, "Vehicle");
  await expect(page).toHaveURL(`/item/${id}/edit?setup=vehicle`);
  await expect(page.getByRole("combobox", { name: "Vehicle type" })).toBeVisible();
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page).toHaveURL(`/item/${id}`);

  await setUpItemAs(page, "Cable or wire");
  await expect(page.locator("#cable-profile")).toBeInViewport();
  await expect(page.getByRole("combobox", { name: "Template" })).toBeVisible();

  await page.goto(`/item/${id}`);
  await setUpItemAs(page, "Issues");
  await expect(page.getByRole("tab", { name: "Issues" })).toHaveAttribute("aria-selected", "true");
  // Leaving the item and coming back forgets what was asked for but never used.
  await page.goto(`/item/${id}`);
  await expect(tabs(page)).toHaveText(["Overview", "Attachments", "Maintenance"]);
});

test("a lot splits into cables from the same menu with Garage off", async ({ page, request }) => {
  const data = await setup(page, request, { garage: false, cables: true });
  const id = await data.create("USB-C leads", { quantity: 3 });
  await page.goto(`/item/${id}`);
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Set up this item as" }).click();
  await expect(page.getByRole("dialog").getByRole("button", { name: /^(Vehicle|Wheel|Meters|Issues)/ })).toHaveCount(0);
  await page
    .getByRole("dialog")
    .getByRole("button", { name: /^Cable/ })
    .click();
  const panel = page.getByRole("region", { name: "Cable profile" });
  await panel.getByText("Batch creation and lot conversion").click();
  await panel.getByText("Prepare units").click();
  await panel.getByText("Preview batch").click();
  await panel.getByText("Confirm batch").click();
  await expect(panel.getByText("Edit cable profile")).toBeVisible();
  expect(await data.read(id)).toMatchObject({ quantity: 1 });
});

test("a tracked item keeps its equipment without cable and wheel forms until they are asked for", async ({
  page,
  request,
}) => {
  const data = await setup(page, request, { cables: true });
  const id = await data.create("Generator");
  const meter = await request.post(`/api/v1/entities/${id}/meters`, {
    headers: data.headers,
    data: {
      name: "Load",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(meter.ok(), await meter.text()).toBeTruthy();
  await page.goto(`/item/${id}`);
  await page.getByRole("tab", { name: "Equipment" }).click();
  await expect(page.getByRole("heading", { name: "Usage", exact: true })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Template" })).toHaveCount(0);
  await expect(page.locator("#item-wheels")).toHaveCount(0);
  await setUpItemAs(page, "Wheel or tire");
  await expect(page.locator("#item-wheels")).toBeInViewport();
  await setUpItemAs(page, "Cable or wire");
  await expect(page.getByRole("combobox", { name: "Template" })).toBeVisible();
});

test("the primary photo leads the overview and opens the full set past a filter", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Bookshelf");
  await page.goto(`/item/${id}`);
  await expect(page.getByRole("heading", { name: "Details" })).toBeVisible();
  await expect(page.getByTestId("item-photo")).toHaveCount(0);

  await data.attach(id, "side.png", "photo");
  await data.attach(id, "front.png", "photo", "image/png", PNG, true);
  await page.goto(`/item/${id}`);
  const photo = page.getByTestId("item-photo");
  const image = photo.getByRole("img", { name: "front.png" });
  await expect(image).toBeVisible();
  await expect.poll(() => image.evaluate(img => (img as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);

  await page.getByRole("tab", { name: "Attachments" }).click();
  await page.locator("summary", { hasText: "Search attachments" }).click();
  const photos = page
    .getByRole("tabpanel", { name: "Attachments" })
    .getByRole("button", { name: /^(side|front)\.png$/ });
  await expect(photos).toHaveCount(2);
  await page.getByRole("textbox", { name: "Search attachments" }).fill("side");
  await page.getByRole("button", { name: "Search attachments" }).click();
  await expect(photos).toHaveCount(1);
  await page.getByRole("tab", { name: "Overview" }).click();
  await photo.getByRole("button", { name: "All 2 photos" }).click();
  await expect(page.getByRole("tab", { name: "Attachments" })).toHaveAttribute("aria-selected", "true");
  await expect(photos).toHaveCount(2);
});

test("empty rows are named instead of listed and each opens its field", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Drill");
  await data.update(id, { modelNumber: "D-20" });
  await page.goto(`/item/${id}`);
  const rows = page.locator("dl").first();
  await expect(rows.getByText("Model Number", { exact: true })).toBeVisible();
  await expect(rows.getByText("Serial Number", { exact: true })).toHaveCount(0);

  // A label and its value share a baseline, with or without a copy button.
  const offsets = await rows.locator(":scope > div").evaluateAll(all =>
    all.map(row => {
      const bottom = (part: Element | null) => {
        const range = document.createRange();
        const text = document.createTreeWalker(part!, NodeFilter.SHOW_TEXT, node =>
          node.textContent!.trim() ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP
        );
        range.selectNodeContents(text.nextNode()!);
        return range.getBoundingClientRect().bottom;
      };
      return Math.abs(bottom(row.querySelector("dt")) - bottom(row.querySelector("dd")));
    })
  );
  expect(offsets.length).toBeGreaterThan(3);
  expect(Math.max(...offsets)).toBeLessThanOrEqual(1);

  const missing = page.getByTestId("missing-fields");
  await missing.getByRole("link", { name: "Serial Number" }).click();
  await expect(page).toHaveURL(`/item/${id}/edit#edit-serialNumber`);
  await expect(page.getByLabel("Serial Number")).toBeFocused();
  await page.getByLabel("Serial Number").fill("SN-1");
  await save(page);
  await edited(page, id);
  await expect(rows.getByText("SN-1")).toBeVisible();
  await expect(missing.getByRole("link", { name: "Serial Number" })).toHaveCount(0);

  // Sections of the form that hold nothing are named too, and open at the right place.
  await missing.getByRole("link", { name: "Warranty Details" }).click();
  await expect(page.locator("#warranty").getByRole("button", { name: /Warranty Details/ })).toHaveAttribute(
    "aria-expanded",
    "true"
  );
  await expect(page.locator("#purchase").getByRole("button", { name: /Purchase Details/ })).toHaveAttribute(
    "aria-expanded",
    "false"
  );
  await page.getByRole("button", { name: "Cancel", exact: true }).click();

  await page.getByRole("switch", { name: "Show Empty" }).click();
  await expect(rows.getByText("Manufacturer", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("switch", { name: "Show Empty" })).toBeChecked();
});

test("attachments lead with one button and offer filters only once there are files", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Router");
  await page.goto(`/item/${id}`);
  await page.getByRole("tab", { name: "Attachments" }).click();
  const panel = page.getByRole("tabpanel", { name: "Attachments" });
  await expect(panel.getByRole("button", { name: "Add file", exact: true })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Record video" })).toBeHidden();
  await expect(panel.locator("summary", { hasText: "Search attachments" })).toHaveCount(0);

  // Without a chosen category each file is filed by what it is.
  await panel.getByTestId("attach-file-input").setInputFiles([
    { name: "shelf.png", mimeType: "image/png", buffer: PNG },
    { name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("notes") },
  ]);
  await expect(panel.getByRole("heading", { name: "Photos" })).toBeVisible();
  await expect(panel.getByText("notes.txt")).toBeVisible();
  await expect(panel.locator("summary", { hasText: "Search attachments" })).toBeVisible();
  const kinds = async () =>
    Object.fromEntries(
      ((await data.read(id)).attachments as { title: string; type: string }[]).map(file => [file.title, file.type])
    );
  expect(await kinds()).toEqual({ "shelf.png": "photo", "notes.txt": "attachment" });

  // A category that was chosen applies to everything added next.
  await panel.getByText("More ways to add").click();
  await expect(panel.getByRole("button", { name: "Record video" })).toBeVisible();
  await panel.getByRole("combobox", { name: "Category" }).first().selectOption("receipt");
  await panel
    .getByTestId("attach-file-input")
    .setInputFiles([{ name: "receipt.txt", mimeType: "text/plain", buffer: Buffer.from("total 12.50") }]);
  await expect.poll(async () => (await kinds())["receipt.txt"]).toBe("receipt");
});

test("the edit form names its closed sections, opens the linked one and remembers the choice", async ({
  page,
  request,
}) => {
  const data = await setup(page, request);
  const id = await data.create("Desk");
  await data.update(id, { purchaseFrom: "Furniture shop", purchasePrice: 120 });
  await page.goto(`/item/${id}/edit`);
  const section = (name: string) => page.getByRole("group", { name }).getByRole("button", { expanded: false });
  for (const [name, state] of [
    ["Custom Fields", "Not filled in"],
    ["Purchase Details", "Filled in"],
    ["Estimated Market Value Details", "Not filled in"],
    ["Warranty Details", "Not filled in"],
    ["Sold Details", "Not filled in"],
  ] as const)
    await expect(section(name)).toContainText(state);
  await expect(page.getByLabel("Purchased From")).toBeHidden();

  // Closing a section keeps what was typed in it, and it is still saved.
  await section("Purchase Details").click();
  await page.getByLabel("Purchased From").fill("Second-hand shop");
  await page.getByRole("group", { name: "Purchase Details" }).getByRole("button", { expanded: true }).click();
  await expect(page.getByLabel("Purchased From")).toBeHidden();
  await save(page);
  await edited(page, id);
  expect(await data.read(id)).toMatchObject({ purchaseFrom: "Second-hand shop", purchasePrice: 120 });

  await page.goto(`/item/${id}/edit#sale`);
  await expect(page.getByLabel("Sold To")).toBeInViewport();
  await page.getByRole("button", { name: "Open all sections" }).click();
  await expect(page.locator("#edit-warrantyExpires")).toBeVisible();
  await page.goto(`/item/${id}/edit`);
  await expect(page.getByLabel("Purchased From")).toBeVisible();
  await page.getByRole("button", { name: "Close all sections" }).click();
  await expect(page.getByLabel("Purchased From")).toBeHidden();
});

test("files saved while editing stay apart from the form and leave it saveable", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Van", { warrantyExpires: "2031-01-01" });
  await page.goto(`/item/${id}/edit`);
  const form = page.getByRole("region", { name: "Edit Details" });
  const files = page.getByRole("region", { name: "Attachments" });
  await expect(files).toContainText("Files are saved right away");
  await expect(form.getByTestId("attach-file-input")).toHaveCount(0);
  // Panels that save on their own are not on this page.
  for (const heading of ["Usage", "Components", "Ownership records", "Ownership costs", "Service plans and events"])
    await expect(page.getByRole("heading", { name: heading, exact: true })).toHaveCount(0);

  const name = page.locator("#edit-name").getByRole("textbox");
  await name.fill("Camper van");
  await files.getByTestId("attach-file-input").setInputFiles({ name: "van.png", mimeType: "image/png", buffer: PNG });
  await expect(files.getByText("van.png")).toBeVisible();
  await expect(name).toHaveValue("Camper van");
  await save(page);
  await edited(page, id);
  expect(await data.read(id)).toMatchObject({ name: "Camper van", attachments: [{ title: "van.png" }] });
});

test("unfinished records survive a visit to the edit form", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Mower");
  await page.goto(`/item/${id}`);
  await setUpItemAs(page, "Ownership records");
  await page.getByRole("button", { name: "Warranties", exact: true }).click();
  await page.getByRole("button", { name: "Add warranty" }).click();
  await page.getByLabel("Warranty name").fill("Extended cover");
  await setUpItemAs(page, "Service plans");
  await page.getByRole("button", { name: "Add plan" }).click();
  const plan = page.getByTestId("service-schedules").getByLabel("Name", { exact: true });
  await plan.fill("Yearly service");

  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(page.locator("#edit-name").getByRole("textbox")).toBeVisible();
  await expect(page.getByLabel("Warranty name")).toBeHidden();
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await page.getByRole("tab", { name: "Maintenance" }).click();
  await expect(plan).toHaveValue("Yearly service");
  await page.getByRole("tab", { name: "Ownership" }).click();
  await expect(page.getByLabel("Warranty name")).toHaveValue("Extended cover");
});

test("the buyer belongs to the item and the sale to Ownership, and neither loses the other's facts", async ({
  page,
  request,
}) => {
  test.setTimeout(90_000);
  const data = await setup(page, request);
  const id = await data.vehicle("Coupe", {
    purchasePrice: 9000,
    purchaseDate: "2020-01-02",
    soldTo: "First buyer",
    soldPrice: 4000,
    soldDate: "2025-03-01",
    soldNotes: "Paid in cash",
  });
  const costs = page.getByRole("region", { name: "Ownership costs" });
  const openSale = async (button: string) => {
    await page.goto(`/item/${id}?tab=ownership&section=costs`);
    await costs.getByRole("button", { name: button }).click();
  };
  const review = async () => costs.getByRole("checkbox", { name: /retained parts/ }).check();

  // Correcting the buyer never turns an inventory sale into an explicit one.
  await page.goto(`/item/${id}/edit#sale`);
  await expect(page.locator("#edit-soldDate")).toHaveCount(0);
  await expect(page.getByTestId("garage-sale")).toContainText("Sold");
  await page.getByLabel("Sold To").fill("Corrected buyer");
  await save(page);
  await edited(page, id);
  expect(await data.read(id)).toMatchObject({ soldTo: "Corrected buyer", soldPrice: 4000, soldNotes: "Paid in cash" });
  expect((await data.report(id)).dispositionRecorded).toBe(false);

  // The sale becomes a gift with a month, and the buyer and sale notes stay.
  await openSale("Edit sale or disposal");
  await expect(costs.getByLabel("Source notes")).toHaveValue("");
  await costs.getByLabel("Date precision").selectOption("month");
  await costs.getByPlaceholder("YYYY-MM").fill("2025-03");
  await costs.getByLabel("Disposition type").selectOption("gift");
  await review();
  await costs.getByRole("button", { name: "Save", exact: true }).click();
  await expect(costs.getByText(/Gifted/).first()).toBeVisible();
  expect(await data.read(id)).toMatchObject({ soldTo: "Corrected buyer", soldNotes: "Paid in cash" });
  expect(await data.report(id)).toMatchObject({
    dispositionRecorded: true,
    disposition: { kind: "gift", date: "2025-03" },
  });

  // Clearing it returns the vehicle to use and still keeps the item's own facts.
  await openSale("Edit sale or disposal");
  await costs.getByRole("checkbox", { name: /clear this disposition/ }).check();
  await costs.getByRole("button", { name: "Clear disposition" }).click();
  await expect(costs.getByRole("button", { name: "Record sale or other disposal" })).toBeVisible();
  expect(await data.read(id)).toMatchObject({ soldTo: "Corrected buyer", soldNotes: "Paid in cash" });
});

test("undoing an inventory sale keeps its price, buyer and notes", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Scooter", {
    soldTo: "Neighbor",
    soldPrice: 350,
    soldDate: "2025-03-01",
    soldNotes: "With helmet",
  });
  await page.goto(`/item/${id}?tab=ownership&section=costs`);
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await costs.getByRole("button", { name: "Edit sale or disposal" }).click();
  await costs.getByRole("checkbox", { name: /undo this sale/ }).check();
  await costs.getByRole("button", { name: "Undo sale" }).click();
  await expect(costs.getByRole("button", { name: "Record sale or other disposal" })).toBeVisible();
  expect(await data.read(id)).toMatchObject({ soldTo: "Neighbor", soldPrice: 350, soldNotes: "With helmet" });
  // With no sale recorded the leftover price is an ordinary field again.
  await page.goto(`/item/${id}/edit#sale`);
  await expect(page.getByLabel("Sold Price")).toHaveValue("350");
  await expect(page.getByRole("link", { name: "Record the sale in Ownership" })).toBeVisible();
});

test("with Garage off the sale date returns to the edit form", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Trailer", { soldTo: "Friend", soldPrice: 80, soldDate: "2025-03-01" });
  await data.configure(false);
  await page.goto(`/item/${id}/edit#sale`);
  await expect(page.getByTestId("garage-sale")).toHaveCount(0);
  await expect(page.locator("#edit-soldDate")).toBeVisible();
  await expect(page.getByLabel("Sold Price")).toHaveValue("80");
});

test("ownership follows a purchase edited on the item without a refresh", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Pickup", { purchasePrice: 5000, purchaseDate: "2020-01-02" });
  await page.goto(`/item/${id}?tab=ownership&section=costs`);
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await expect(costs.getByText("$5,000.00").first()).toBeVisible();
  await costs.getByRole("link", { name: "Edit purchase" }).click();
  await page.getByLabel("Purchase Price").fill("5500.5");
  // Hold the re-read of the item: until it settles the old revision must not be acted on.
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  let saved = false;
  await page.route(new RegExp(`/api/v1/entities/${id}(\\?.*)?$`), async route => {
    if (route.request().method() === "PUT") saved = true;
    else if (saved) await held;
    await route.continue();
  });
  await save(page);
  const record = costs.getByRole("button", { name: "Record sale or other disposal" });
  await expect(record).toBeDisabled();
  release();
  await expect(costs.getByText("$5,500.50").first()).toBeVisible();
  await record.click();
  await costs.getByRole("checkbox", { name: /retained parts/ }).check();
  await costs.getByRole("textbox", { name: /^Proceeds/ }).fill("6000");
  await costs.getByRole("button", { name: "Save", exact: true }).click();
  await expect(costs.getByRole("button", { name: "Edit sale or disposal" })).toBeVisible();
  expect(await data.read(id)).toMatchObject({ purchasePrice: 5500.5, soldPrice: 6000 });
});

test("the item warranty is edited in one place and its renewal reaches the item", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Wagon", { warrantyExpires: "2031-05-06", warrantyDetails: "Powertrain" });
  await page.goto(`/item/${id}?tab=ownership`);
  const warranty = page.getByTestId("item-warranty");
  await expect(warranty).toContainText("Powertrain");
  await warranty.getByRole("link", { name: "Edit item warranty" }).click();
  await expect(page).toHaveURL(`/item/${id}/edit#warranty`);
  await page.locator("#edit-warrantyDetails").getByRole("textbox").fill("Powertrain and rust");
  await save(page);
  await expect(warranty).toContainText("Powertrain and rust");

  await warranty.getByRole("button", { name: "Link existing item warranty" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Link existing item warranty" }).click();
  await expect(warranty).toHaveCount(0);
  await page.getByRole("button", { name: "Renew", exact: true }).click();
  await page.getByLabel("Last covered day").fill("2033-05-06");
  await page.locator("form").getByRole("button", { name: "Save", exact: true }).click();
  await expect.poll(async () => (await data.read(id)).warrantyExpires).toBe("2033-05-06");
  // The item's own card follows without a refresh.
  await expect(page.locator("#warranty-details")).toContainText("2033");
});

test("an unrelated edit keeps a reminder on a warranty that never expires", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Pan");
  await data.update(id, { lifetimeWarranty: true, notifyWarrantyExpiration: true });
  const before = await data.read(id);
  await page.goto(`/item/${id}/edit`);
  await page.locator("#edit-name").getByRole("textbox").fill("Cast iron pan");
  await save(page);
  await edited(page, id);
  expect(await data.read(id)).toMatchObject({
    name: "Cast iron pan",
    lifetimeWarranty: true,
    notifyWarrantyExpiration: before.notifyWarrantyExpiration,
  });
});

test("creating an item never picks a location on its own", async ({ page, request }) => {
  const data = await setup(page, request);
  await data.location("Loft");
  const garage = await data.location("Garage shelf");
  const parent = await data.create("Toolbox", { parentId: garage });
  const dialog = page.getByRole("dialog");
  const location = dialog.getByRole("combobox", { name: "Parent Location" });
  const open = async () => {
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: /^Item/ }).first().click();
  };

  await page.goto("/items");
  await open();
  await expect(location).toHaveText("Select a Location");
  await dialog.getByLabel("Item Name").fill("Lamp");
  await dialog.getByRole("button", { name: "Create", exact: true }).click();
  await expect(location).toHaveAttribute("aria-invalid", "true");
  await expect(location).toBeFocused();
  await expect(dialog.getByLabel("Item Name")).toHaveValue("Lamp");
  // The menu that opened the dialog hands focus back late, which can close the list again.
  const loft = page.getByRole("option", { name: /Loft/ });
  await expect(async () => {
    if (!(await loft.isVisible())) await location.click();
    await loft.click({ timeout: 2000 });
  }).toPass();
  await expect(location).not.toHaveAttribute("aria-invalid", "true");
  // The chosen location stays for the next one, because that is what "another" means.
  await dialog.getByRole("button", { name: "Create and Add Another" }).click();
  await expect(dialog.getByLabel("Item Name")).toHaveValue("");
  await expect(location).toHaveText("Loft");

  await page.goto(`/location/${garage}`);
  await open();
  await expect(location).toHaveText("Garage shelf");

  await page.goto(`/item/${parent}`);
  await page.getByRole("button", { name: "Create Subitem" }).click();
  await expect(location).toHaveText("Garage shelf");
});
