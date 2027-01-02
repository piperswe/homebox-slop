import { expect, test } from "../playwright";
import type { APIRequestContext, Page } from "@playwright/test";
import { setUpItemAs, setupGarage } from "./garage-fixture";
import { choose } from "./form-controls";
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
const save = (page: Page) => page.getByRole("button", { name: "Save", exact: true }).click();
const edited = (page: Page, id: string) => expect(page).toHaveURL(new RegExp(`/(item|garage)/${id}(\\?[^#]*)?$`));

test("an ordinary item shows only its own tabs and turns into a vehicle or cable from one menu entry", async ({
  page,
  request,
}) => {
  const data = await setup(page, request, { cables: true });
  const id = await data.create("Camera");
  await page.goto(`/item/${id}`);
  await expect(tabs(page)).toHaveText(["Overview", "Attachments", "Maintenance", "History"]);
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
  await expect(tabs(page)).toHaveText(["Overview", "Attachments", "Maintenance", "History"]);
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
  // Nobody recorded a price, so no unit costs $0.00.
  await expect(panel.getByText(/purchase — · market value — · sold for —/)).toHaveCount(3);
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
  await expect(rows.getByText("Model number", { exact: true })).toBeVisible();
  await expect(rows.getByText("Serial number", { exact: true })).toHaveCount(0);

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
  await missing.getByRole("link", { name: "Serial number" }).click();
  await expect(page).toHaveURL(`/item/${id}/edit#edit-serialNumber`);
  await expect(page.getByLabel("Serial number")).toBeFocused();
  await page.getByLabel("Serial number").fill("SN-1");
  await save(page);
  await edited(page, id);
  await expect(rows.getByText("SN-1")).toBeVisible();
  await expect(missing.getByRole("link", { name: "Serial number" })).toHaveCount(0);

  // Sections of the form that hold nothing are named too, and open at the right place.
  await missing.getByRole("link", { name: "Warranty", exact: true }).click();
  await expect(page.locator("#warranty").getByRole("button", { name: /^Warranty/ })).toHaveAttribute(
    "aria-expanded",
    "true"
  );
  await expect(page.locator("#purchase").getByRole("button", { name: /Purchase details/ })).toHaveAttribute(
    "aria-expanded",
    "false"
  );
  await page.getByRole("button", { name: "Cancel", exact: true }).click();

  await page.getByRole("switch", { name: "Show empty" }).click();
  await expect(rows.getByText("Manufacturer", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("switch", { name: "Show empty" })).toBeChecked();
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
  await expect(panel.getByRole("heading", { name: "Photos", exact: true })).toBeVisible();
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
  await choose(panel.getByRole("combobox", { name: "Category" }).first(), "receipt");
  await panel
    .getByTestId("attach-file-input")
    .setInputFiles([{ name: "receipt.txt", mimeType: "text/plain", buffer: Buffer.from("total 12.50") }]);
  await expect.poll(async () => (await kinds())["receipt.txt"]).toBe("receipt");
  // The next upload can start once this one is done, not just stored.
  await expect(panel.getByRole("button", { name: "Take photo" })).toBeEnabled();
  await panel
    .getByTestId("add-photo-input")
    .setInputFiles([{ name: "till.png", mimeType: "image/png", buffer: Buffer.concat([PNG, Buffer.from("till")]) }]);
  await expect.poll(async () => (await kinds())["till.png"]).toBe("receipt");
});

for (const kind of ["item", "location"] as const) {
  test(`a pasted image on the ${kind} edit form goes to the chosen category`, async ({
    page,
    request,
    browserName,
  }) => {
    test.skip(browserName === "firefox", "Firefox drops files from a constructed paste event");
    const data = await setup(page, request);
    const id = kind === "item" ? await data.create("Lamp") : await data.location("Loft");
    await page.goto(`/${kind}/${id}/edit`);
    await page.getByText("More ways to add").click();
    await choose(page.getByRole("combobox", { name: "Category" }).first(), "receipt");
    const types = async () => ((await data.read(id)).attachments as { type: string }[]).map(file => file.type);
    await page.evaluate(async base64 => {
      const blob = await (await fetch(`data:image/png;base64,${base64}`)).blob();
      const transfer = new DataTransfer();
      transfer.items.add(new File([blob], "image.png", { type: "image/png" }));
      document.dispatchEvent(new ClipboardEvent("paste", { clipboardData: transfer, bubbles: true }));
    }, PNG.toString("base64"));
    await expect.poll(types).toEqual(["receipt"]);
  });
}

test("a file added while editing is not hidden by an earlier attachment search", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Switch");
  await data.attach(id, "manual.txt", "manual", "text/plain", Buffer.from("manual"));
  await data.attach(id, "invoice.txt", "receipt", "text/plain", Buffer.from("invoice"));
  await page.goto(`/item/${id}?tab=attachments`);
  const panel = page.getByRole("tabpanel", { name: "Attachments" });
  await panel.locator("summary", { hasText: "Search attachments" }).click();
  await panel.getByRole("textbox", { name: "Search attachments" }).fill("invoice");
  await panel.getByRole("button", { name: "Search attachments", exact: true }).click();
  await expect(panel.getByText("manual.txt")).toHaveCount(0);

  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await page
    .getByTestId("attach-file-input")
    .setInputFiles([{ name: "wiring.txt", mimeType: "text/plain", buffer: Buffer.from("wiring") }]);
  await expect(page.getByRole("listitem").filter({ hasText: "wiring.txt" })).toBeVisible();
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(panel.getByText("wiring.txt")).toBeVisible();
  await expect(panel.getByText("manual.txt")).toBeVisible();
});

test("details take the whole width when the photo cannot be shown", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Clock");
  await data.attach(id, "clock.png", "photo", "image/png", PNG, true);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`/item/${id}`);
  await expect(page.getByTestId("item-photo")).toBeVisible();
  const width = async () => (await page.locator("dl").first().boundingBox())!.width;
  const beside = await width();
  await page.route(/\/attachments\/[\w-]+/, route => route.abort());
  await page.reload();
  await expect.poll(width).toBeGreaterThan(beside + 200);
  await expect(page.getByTestId("item-photo")).toHaveCount(0);
});

test("an invalid barcode is pointed at, not only announced", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Soap");
  await page.goto(`/item/${id}/edit`);
  const barcode = page.locator("#edit-barcode").getByRole("textbox");
  await barcode.fill("123");
  await save(page);
  await expect(barcode).toBeFocused();
  await expect(page).toHaveURL(/edit/);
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
    ["Custom fields", "Not filled in"],
    ["Purchase details", "Filled in"],
    ["Estimated market value details", "Not filled in"],
    ["Warranty", "Not filled in"],
    ["Sold details", "Not filled in"],
  ] as const)
    await expect(section(name)).toContainText(state);
  await expect(page.getByLabel("Purchased from")).toBeHidden();

  // Closing a section keeps what was typed in it, and it is still saved.
  await section("Purchase details").click();
  await page.getByLabel("Purchased from").fill("Second-hand shop");
  await page.getByRole("group", { name: "Purchase details" }).getByRole("button", { expanded: true }).click();
  await expect(page.getByLabel("Purchased from")).toBeHidden();
  await save(page);
  await edited(page, id);
  expect(await data.read(id)).toMatchObject({ purchaseFrom: "Second-hand shop", purchasePrice: 120 });

  await page.goto(`/item/${id}/edit#sale`);
  await expect(page.getByLabel("Sold to")).toBeInViewport();
  await page.getByRole("button", { name: "Open all sections" }).click();
  await expect(page.locator("#edit-warrantyExpires")).toBeVisible();
  await page.goto(`/item/${id}/edit`);
  await expect(page.getByLabel("Purchased from")).toBeVisible();
  await page.getByRole("button", { name: "Close all sections" }).click();
  await expect(page.getByLabel("Purchased from")).toBeHidden();
});

test("files saved while editing stay apart from the form and leave it saveable", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Van", { warrantyExpires: "2031-01-01" });
  await page.goto(`/item/${id}/edit`);
  const form = page.getByRole("region", { name: "Edit details" });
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

test("an unfinished port survives a visit to the edit form", async ({ page, request }) => {
  const data = await setup(page, request, { cables: true });
  const id = await data.create("Hub");
  await page.goto(`/item/${id}?tab=equipment`);
  await page.getByText("Device ports and connections").click();
  await page.getByRole("button", { name: "Add port" }).click();
  await page.getByLabel("Port label").fill("Front USB");
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(page.locator("#edit-name").getByRole("textbox")).toBeVisible();
  await expect(page.getByLabel("Port label")).toBeHidden();
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page.getByLabel("Port label")).toHaveValue("Front USB");
});

test("a cable lot is split by the quantity it has now", async ({ page, request }) => {
  const data = await setup(page, request, { garage: false, cables: true });
  const id = await data.create("Patch leads");
  await page.goto(`/item/${id}?tab=equipment&section=cable`);
  const panel = page.getByRole("region", { name: "Cable profile" });
  await expect(panel.getByRole("combobox", { name: "Template" })).toBeVisible();
  for (const quantity of [3, 4]) {
    await page.getByRole("link", { name: "Edit", exact: true }).click();
    await page.getByLabel("Quantity", { exact: true }).fill(String(quantity));
    await save(page);
    await edited(page, id);
    const batch = panel.getByLabel("Physical unit count");
    // The form starts over, closed, once the page has the new quantity.
    await expect(async () => {
      if (!(await batch.isVisible())) await panel.getByText("Batch creation and lot conversion").click();
      await expect(batch).toHaveValue(String(quantity), { timeout: 500 });
      await expect(batch).toBeVisible({ timeout: 500 });
    }).toPass({ timeout: 10_000 });
  }
  await panel.getByText("Prepare units").click();
  await panel.getByText("Preview batch").click();
  await panel.getByText("Confirm batch").click();
  await expect(panel.getByText("Edit cable profile")).toBeVisible();
  expect(await data.read(id)).toMatchObject({ quantity: 1 });
});

test("setup that an item cannot take is neither offered nor opened by a link", async ({ page, request }) => {
  const data = await setup(page, request, { cables: true });
  const unavailable = page.getByText("This section or record is unavailable.");
  const offers = async () => {
    await page.getByRole("button", { name: "More actions", exact: true }).click();
    await expect(page.getByRole("menuitem").first()).toBeVisible();
    const entry = page.getByRole("menuitem", { name: "Set up this item as" });
    if (!(await entry.count())) return [];
    await entry.click();
    const choices = page.getByRole("dialog").getByRole("button", { name: /^(Cable|Wheel|Service)/ });
    await expect(page.getByRole("dialog")).toBeVisible();
    return choices.allInnerTexts();
  };

  const archived = await data.create("Old rims");
  await data.update(archived, { archived: true });
  for (const link of ["tab=maintenance&section=plans", "tab=equipment&section=wheels"]) {
    await page.goto(`/item/${archived}?${link}`);
    await expect(unavailable).toBeVisible();
  }
  expect((await offers()).filter(text => /^(Wheel|Service)/.test(text.trim()))).toEqual([]);

  const oldLot = await data.create("Old leads", { quantity: 3 });
  await data.update(oldLot, { quantity: 3, archived: true });
  await page.goto(`/item/${oldLot}?tab=equipment&section=cable`);
  await expect(unavailable).toBeVisible();
  expect(await offers()).toEqual([]);

  // A lot splits into whole units, and at most 500 of them.
  for (const quantity of [2.5, 501]) {
    const lot = await data.create(`Lot of ${quantity}`);
    await data.update(lot, { quantity });
    await page.goto(`/item/${lot}?tab=equipment&section=cable`);
    await expect(unavailable).toBeVisible();
    expect(await offers()).toEqual([]);
  }

  // Services used a part of these, and refer to them.
  const last = await data.create("Last lead");
  await page.route(`**/api/v1/entities/${last}/detail-context`, async route => {
    const response = await route.fetch();
    const context = { ...(await response.json()), suppliedParts: true, canSetupCable: false };
    await route.fulfill({ response, json: context });
  });
  await page.goto(`/item/${last}?tab=equipment&section=cable`);
  await expect(unavailable).toBeVisible();
  await expect(page.getByRole("button", { name: /cable/i }).locator("visible=true")).toHaveCount(0);

  const used = await data.create("Leads in use", { quantity: 3 });
  let supplied = false;
  await page.route(`**/api/v1/entities/${used}/detail-context`, async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), suppliedParts: supplied } });
  });
  await page.goto(`/item/${used}`);
  expect((await offers()).map(text => text.trim().split("\n")[0])).toEqual(["Cable or wire"]);
  supplied = true;
  await page.goto(`/item/${used}?tab=equipment&section=cable`);
  await expect(unavailable).toBeVisible();
  expect(await offers()).toEqual([]);
});

test("service plans are offered only where they can be kept", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Filters", { quantity: 3 });
  await page.goto(`/item/${id}?tab=maintenance&section=plans`);
  await expect(page.getByText("This section or record is unavailable.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Add plan" })).toHaveCount(0);
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await expect(page.getByRole("menuitem").first()).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Set up this item as" })).toHaveCount(0);
});

test("a cable's service plans are unavailable only while Garage is off", async ({ page, request }) => {
  const data = await setup(page, request, { cables: true });
  const id = await data.create("Speaker wire");
  const saved = await request.put(`/api/v1/entities/${id}/cable-profile`, {
    headers: data.headers,
    data: {
      requestKey: crypto.randomUUID(),
      profile: { kind: "bulk_wire_spool", lengthMm: 1800, lengthEvidence: "marked" },
    },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  const unavailable = page.getByText("This section or record is unavailable.");
  await page.goto(`/item/${id}?tab=maintenance&section=plans`);
  await expect(page.getByTestId("service-schedules")).toBeVisible();
  await expect(unavailable).toHaveCount(0);
  await data.configure(false);
  await page.reload();
  await expect(unavailable).toBeVisible();
  await expect(page.getByRole("tab", { name: "Maintenance" })).toHaveAttribute("aria-selected", "true");
});

test("a link to an existing wheel is not called unavailable while the wheel loads", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Winter tire");
  const saved = await request.put(`/api/v1/entities/${id}/wheel-item`, {
    headers: data.headers,
    data: { kind: "tire", requestKey: crypto.randomUUID() },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  await data.configure(false);
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  let asked = false;
  await page.route(/\/api\/v1\/entities\/[^/]+\/wheel-item$/, async route => {
    asked = true;
    await held;
    await route.continue();
  });
  await page.goto(`/item/${id}?tab=equipment&section=wheels`);
  await expect.poll(() => asked).toBe(true);
  await expect(page.getByRole("tab", { name: "Equipment" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("This section or record is unavailable.")).toHaveCount(0);
  release();
  await expect(page.locator("#item-wheels")).toBeVisible();
  await expect(page.getByText("This section or record is unavailable.")).toHaveCount(0);
});

test("a vehicle's missing sale facts lead to Ownership, where they are entered", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Scooter", { soldTo: "Neighbor" });
  await page.goto(`/item/${id}?tab=ownership&section=financial`);
  const sold = page.locator("#sold-details");
  await expect(sold.getByRole("link", { name: "Record the sale in Ownership" })).toBeVisible();
  await expect(sold.getByRole("link", { name: "Sold notes" })).toHaveAttribute(
    "href",
    `/item/${id}/edit#edit-soldNotes`
  );
  await sold.getByRole("link", { name: "Sold price" }).click();
  await expect(page).toHaveURL(`/item/${id}?tab=ownership&section=costs`);
  await expect(page.getByRole("button", { name: "Record sale or other disposal" })).toBeEnabled();

  // The same link opens the costs again after they were hidden.
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await costs.getByRole("button", { name: "Hide costs" }).click();
  await expect(page).toHaveURL(`/item/${id}?tab=ownership`);
  await sold.getByRole("link", { name: "Sold price" }).click();
  await expect(costs.getByRole("button", { name: "Record sale or other disposal" })).toBeInViewport();

  // Without Garage these facts are the item's own again.
  await data.configure(false);
  await page.goto(`/item/${id}?tab=ownership&section=financial`);
  await expect(sold.getByRole("link", { name: "Sold price" })).toHaveAttribute(
    "href",
    `/item/${id}/edit#edit-soldPrice`
  );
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
  await page.getByLabel("Sold to").fill("Corrected buyer");
  await save(page);
  await edited(page, id);
  expect(await data.read(id)).toMatchObject({ soldTo: "Corrected buyer", soldPrice: 4000, soldNotes: "Paid in cash" });
  expect((await data.report(id)).dispositionRecorded).toBe(false);

  // The sale becomes a gift with a month, and the buyer and sale notes stay.
  await openSale("Edit sale or disposal");
  await expect(costs.getByLabel("Source notes")).toHaveValue("");
  await choose(costs.getByLabel("Date precision"), "month");
  await costs.getByPlaceholder("YYYY-MM").fill("2025-03");
  await choose(costs.getByLabel("Disposition type"), "gift");
  await review();
  await costs.getByRole("button", { name: "Save", exact: true }).click();
  await expect(costs.getByRole("button", { name: "Save", exact: true })).toHaveCount(0);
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

test("a stored sale price that no sale can have is replaced or removed, not kept", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Van", { soldPrice: -5 });
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await page.goto(`/item/${id}?tab=ownership&section=costs`);
  await costs.getByRole("button", { name: "Record sale or other disposal" }).click();
  await expect(costs.getByText("The recorded price is not a valid amount.")).toBeVisible();
  await costs.getByRole("checkbox", { name: /retained parts/ }).check();
  await costs.getByRole("button", { name: "Save", exact: true }).click();
  await expect(costs.getByRole("button", { name: "Edit sale or disposal" })).toBeVisible();
  expect(await data.read(id)).toMatchObject({ soldPrice: 0 });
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
  await expect(page.getByLabel("Sold price")).toHaveValue("350");
  await expect(page.getByRole("link", { name: "Record the sale in Ownership" })).toBeVisible();
});

test("with Garage off the sale date returns to the edit form", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Trailer", { soldTo: "Friend", soldPrice: 80, soldDate: "2025-03-01" });
  await data.configure(false);
  await page.goto(`/item/${id}/edit#sale`);
  await expect(page.getByTestId("garage-sale")).toHaveCount(0);
  await expect(page.locator("#edit-soldDate")).toBeVisible();
  await expect(page.getByLabel("Sold price")).toHaveValue("80");
});

test("ownership follows a purchase edited on the item without a refresh", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Pickup", { purchasePrice: 5000, purchaseDate: "2020-01-02" });
  await page.goto(`/item/${id}?tab=ownership&section=costs`);
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await expect(costs.getByText("$5,000.00").first()).toBeVisible();
  await costs.getByRole("link", { name: "Edit purchase" }).click();
  await page.getByLabel("Purchase price").fill("5500.5");
  // Hold the re-read of the item: until it settles the old revision must not be acted on.
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  let failing = true;
  await page.route(`**/api/v1/entities/${id}/detail-context`, async route => {
    await held;
    if (failing) await route.fulfill({ status: 500, json: { error: "Not now" } });
    else await route.continue();
  });
  const reading = page.waitForRequest(`**/api/v1/entities/${id}/detail-context`);
  await save(page);
  await reading;
  const record = costs.getByRole("button", { name: "Record sale or other disposal" });
  await expect(record).toBeDisabled();
  release();
  // A failed re-read changes nothing about that; trying again does.
  const retry = page.getByRole("button", { name: "Try again", exact: true }).first();
  await expect(retry).toBeVisible();
  await expect(record).toBeDisabled();
  failing = false;
  await retry.click();
  await expect(costs.getByText("$5,500.50").first()).toBeVisible();
  await record.click();
  await costs.getByRole("checkbox", { name: /retained parts/ }).check();
  await costs.getByRole("textbox", { name: /^Proceeds/ }).fill("6000");
  await costs.getByRole("button", { name: "Save", exact: true }).click();
  await expect(costs.getByRole("button", { name: "Edit sale or disposal" })).toBeVisible();
  expect(await data.read(id)).toMatchObject({ purchasePrice: 5500.5, soldPrice: 6000 });
});

test("a report asked for before an edit does not leave ownership waiting", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.vehicle("Van", { purchasePrice: 5000, purchaseDate: "2020-01-02" });
  await page.goto(`/item/${id}?tab=ownership&section=costs`);
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await expect(costs.getByText("$5,000.00").first()).toBeVisible();
  // The answer to this request is read before the edit and arrives after it.
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  let reports = 0;
  await page.route(new RegExp(`/api/v1/entities/${id}/ownership-costs`), async route => {
    if (reports++) return route.continue();
    const response = await route.fetch();
    await held;
    await route.fulfill({ response }).catch(() => undefined);
  });
  await costs.getByRole("button", { name: "Apply" }).click();
  await expect.poll(() => reports).toBe(1);
  await costs.getByRole("link", { name: "Edit purchase" }).click();
  await page.getByLabel("Purchase price").fill("6000");
  await save(page);
  await edited(page, id);
  release();
  await expect(costs.getByText("$6,000.00").first()).toBeVisible();
  await expect(costs.getByRole("button", { name: "Record sale or other disposal" })).toBeEnabled();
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
  const location = dialog.getByRole("combobox", { name: "Parent location" });
  const open = async () => {
    await page.getByRole("button", { name: "Add", exact: true }).first().click();
    await page.getByRole("menuitem", { name: /^Item/ }).first().click();
  };

  await page.goto("/items");
  await open();
  await expect(location).toHaveText("Select a location");
  await dialog.getByLabel("Item name").fill("Lamp");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(location).toHaveAttribute("aria-invalid", "true");
  await expect(location).toBeFocused();
  await expect(dialog.getByLabel("Item name")).toHaveValue("Lamp");
  // The menu that opened the dialog hands focus back late, which can close the list again.
  const loft = page.getByRole("option", { name: /Loft/ });
  await expect(async () => {
    if (!(await loft.isVisible())) await location.click();
    await loft.click({ timeout: 2000 });
  }).toPass();
  await expect(location).not.toHaveAttribute("aria-invalid", "true");
  // The chosen location stays for the next one, because that is what "another" means.
  await dialog.getByRole("button", { name: "Add and start another" }).click();
  await expect(dialog.getByLabel("Item name")).toHaveValue("");
  await expect(location).toHaveText("Loft");

  await page.goto(`/location/${garage}`);
  await open();
  await expect(location).toHaveText("Garage shelf");

  await page.goto(`/item/${parent}`);
  await page.getByRole("button", { name: "Add subitem" }).click();
  await expect(location).toHaveText("Garage shelf");

  // A parent without a place gives its subitem none, so one has to be chosen.
  const unplaced = await data.create("Loose kit");
  await page.goto(`/item/${unplaced}`);
  await page.getByRole("button", { name: "Add subitem" }).click();
  await dialog.getByLabel("Item name").fill("Loose part");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(location).toHaveAttribute("aria-invalid", "true");
});

test("default locations wait for the list and belong to the parent that is chosen by then", async ({
  page,
  request,
}) => {
  const data = await setup(page, request);
  const loft = await data.location("Loft");
  const cellar = await data.location("Cellar");
  const parent = await data.create("Toolbox", { parentId: loft });
  await data.create("Tool chest", { parentId: cellar });
  const saved = await request.post("/api/v1/templates", {
    headers: data.headers,
    data: { name: "Bottle", defaultQuantity: 1, defaultLocationId: cellar, defaultTagIds: [], fields: [] },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  const template = (await saved.json()) as { id: string };

  let release = () => {};
  let held = Promise.resolve();
  const hold = () => (held = new Promise<void>(resolve => (release = resolve)));
  await page.route(/\/api\/v1\/entities\?.*isLocation=true/, async route => {
    await held;
    await route.continue();
  });
  const dialog = page.getByRole("dialog");
  const location = dialog.getByRole("combobox", { name: "Parent location" });

  // Another parent chosen before the list arrives brings its own location.
  hold();
  await page.goto(`/item/${parent}`);
  await page.getByRole("button", { name: "Add subitem" }).click();
  const picker = dialog.getByRole("combobox", { name: "Parent item" });
  await expect(picker).toHaveText("Toolbox");
  await picker.click();
  await page.getByPlaceholder("Search").last().fill("Tool chest");
  await page.getByRole("option", { name: /Tool chest/ }).click();
  await expect(picker).toHaveText("Tool chest");
  release();
  await expect(location).toHaveText("Cellar");

  await page.evaluate(id => localStorage.setItem("homebox:lastUsedTemplate", id), template.id);
  hold();
  await page.goto("/profile");
  await page.getByRole("button", { name: "Add", exact: true }).first().click();
  await page.getByRole("menuitem", { name: /^Item/ }).first().click();
  await expect(dialog.getByText("Using template: Bottle")).toBeVisible();
  // "Add" waits for the place the template names, and then adds the item once.
  const created: Record<string, unknown>[] = [];
  page.on("request", call => {
    if (call.method() === "POST" && call.url().endsWith("/create-item")) created.push(call.postDataJSON());
  });
  await dialog.getByLabel(/^Item name/).fill("Water bottle");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog.getByText("Loading the defaults")).toBeVisible();
  expect(created).toEqual([]);
  release();
  await expect(page.getByRole("heading", { name: "Water bottle" })).toBeVisible();
  expect(created).toMatchObject([{ name: "Water bottle", parentId: cellar }]);

  // On a location page the page decides, also when another template is chosen
  // before the last used one has loaded.
  const other = await request.post("/api/v1/templates", {
    headers: data.headers,
    data: { name: "Jar", defaultQuantity: 1, defaultLocationId: cellar, defaultTagIds: [], fields: [] },
  });
  expect(other.ok(), await other.text()).toBeTruthy();
  let releaseTemplate = () => {};
  const templateHeld = new Promise<void>(resolve => (releaseTemplate = resolve));
  await page.route(`**/api/v1/templates/${template.id}`, async route => {
    await templateHeld;
    await route.continue();
  });
  await page.goto(`/location/${loft}`);
  const asked = page.waitForRequest(`**/api/v1/templates/${template.id}`);
  await page.getByRole("button", { name: "Add", exact: true }).first().click();
  await page.getByRole("menuitem", { name: /^Item/ }).first().click();
  await asked;
  const jar = page.getByRole("option", { name: /Jar/ });
  await expect(async () => {
    if (!(await jar.isVisible())) await dialog.getByRole("combobox", { name: "Apply a template" }).click();
    await jar.click({ timeout: 2000 });
  }).toPass();
  await expect(dialog.getByText("Using template: Jar")).toBeVisible();
  releaseTemplate();
  await expect(location).toHaveText("Loft");
});

test("quantity and copy buttons stay below their labels on narrow screens", async ({ page, request }) => {
  const data = await setup(page, request);
  const id = await data.create("Drill");
  const serialNumber = "Serial-".repeat(9);
  await data.update(id, { modelNumber: "X123", manufacturer: "Acme", serialNumber });
  await page.setViewportSize({ width: 360, height: 800 });
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async (text: string) => sessionStorage.setItem("copied", text) },
    });
  });
  await page.goto(`/item/${id}`);
  const rows = page.locator("dl").first();
  await expect(rows.getByText("X123")).toBeVisible();
  await page.addStyleTag({ content: "html { font-size: 125% !important }" });
  const quantity = rows.locator(":scope > div").filter({ hasText: "Quantity" });
  const controls = quantity.getByRole("button");
  await expect(controls).toHaveCount(2);
  const quantityLabel = (await quantity.locator("dt").boundingBox())!;
  for (const control of await controls.all()) {
    await expect(control).toBeVisible();
    expect((await control.boundingBox())!.y).toBeGreaterThanOrEqual(quantityLabel.y + quantityLabel.height);
  }
  for (const value of ["X123", "Acme", serialNumber]) {
    const row = rows.locator(":scope > div").filter({ hasText: value });
    const button = row.getByRole("button");
    const label = (await row.locator("dt").boundingBox())!;
    const target = (await button.boundingBox())!;
    expect(target.y).toBeGreaterThanOrEqual(label.y + label.height);
    expect(target.x + target.width).toBeLessThanOrEqual(360);
    await button.press("Enter");
    await expect.poll(() => page.evaluate(() => sessionStorage.getItem("copied"))).toBe(value);
  }
});
