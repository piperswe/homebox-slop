import type { APIRequestContext, Page } from "@playwright/test";
import { addService, setupGarage } from "./garage-fixture";
import { expect, test } from "../playwright";
import { choose } from "./form-controls";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.slow();

type Headers = Record<string, string>;
type Settings = Record<string, unknown>;

/** Signs in to a new collection that uses these profile settings and this currency. */
async function signIn(page: Page, request: APIRequestContext, settings: Settings = {}, currency?: string) {
  const { session, headers, group } = await setupGarage(request);
  await setSessionCookies(page, session);
  const collection = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: currency ?? group.currency, cablesEnabled: true },
  });
  expect(collection.ok(), await collection.text()).toBeTruthy();
  const current = await (await request.get("/api/v1/users/self/settings", { headers })).json();
  const saved = await request.put("/api/v1/users/self/settings", { headers, data: { ...current.item, ...settings } });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  return headers;
}

async function create(request: APIRequestContext, headers: Headers, data: object, details?: object) {
  const created = await request.post("/api/v1/entities", { headers, data: { quantity: 1, ...data } });
  expect(created.ok(), await created.text()).toBeTruthy();
  const item = await created.json();
  if (details) {
    const url = `/api/v1/entities/${item.id}`;
    const { parent, tags: _tags, ...full } = await (await request.get(url, { headers })).json();
    const saved = await request.put(url, {
      headers,
      data: { ...full, parentId: parent?.id, tagIds: [], ...details },
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
  }
  return item.id as string;
}

async function newLocation(request: APIRequestContext, headers: Headers, name: string) {
  const types: { id: string; isLocation: boolean }[] = await (
    await request.get("/api/v1/entity-types", { headers })
  ).json();
  return create(request, headers, { name, entityTypeId: types.find(type => type.isLocation)!.id });
}

async function makeVehicle(request: APIRequestContext, headers: Headers, id: string) {
  const vehicle = await request.put(`/api/v1/entities/${id}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: crypto.randomUUID() },
  });
  expect(vehicle.ok(), await vehicle.text()).toBeTruthy();
}

/** A plain cable with a USB-C plug at each end. */
const cableProfile = () => ({
  kind: "cable",
  lengthEvidence: "unknown",
  endpoints: ["A", "B"].map(label => ({
    id: crypto.randomUUID(),
    label,
    subtype: "",
    details: "",
    role: "unknown",
    termination: "plug",
    connector: "usb.c",
  })),
});

test("every kind of item has the shared tabs first and old links open the same details", async ({ page, request }) => {
  const headers = await signIn(page, request);
  const drill = await create(request, headers, { name: "Drill" }, { purchaseFrom: "Hardware shop", purchasePrice: 80 });
  const cable = await create(request, headers, { name: "Patch cable" });
  const profile = await request.put(`/api/v1/entities/${cable}/cable-profile`, {
    headers,
    data: { expectedRevision: 0, requestKey: crypto.randomUUID(), profile: cableProfile() },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const car = await create(request, headers, { name: "Estate car" });
  await makeVehicle(request, headers, car);

  const shared = ["Overview", "Attachments", "Maintenance"];
  const selected = page.getByRole("tab", { selected: true }).first();

  const tabs = page.getByRole("tablist").first().getByRole("tab");
  await page.goto(`/item/${drill}`);
  await expect(tabs).toHaveText([...shared, "Ownership", "History"]);
  await page.goto(`/item/${cable}`);
  await expect(tabs).toHaveText([
    ...shared,
    "Issues",
    "Ownership",
    "Equipment",
    "Specifications",
    "Testing",
    "Compatibility",
    "History",
  ]);
  await page.goto(`/item/${car}`);
  await expect(tabs).toHaveText([...shared, "Issues", "Ownership", "Equipment", "Usage", "More", "History"]);

  for (const [id, query, name] of [
    [drill, "tab=financial", "Ownership"],
    [drill, "tab=attachments", "Attachments"],
    [drill, "tab=maintenance", "Maintenance"],
    [cable, "tab=files", "Attachments"],
    [cable, "tab=maintenance", "Maintenance"],
    [car, "tab=files", "Attachments"],
    [car, "tab=service", "Maintenance"],
    [car, "tab=financial", "Ownership"],
  ] as const) {
    await page.goto(`/item/${id}?${query}`);
    await expect(selected, `${name} for ?${query}`).toHaveText(name);
  }
  await page.goto(`/item/${drill}?tab=financial`);
  await expect(page.getByText("Hardware shop", { exact: true })).toBeVisible();
});

test("the ownership tab offers records for an item without a price", async ({ page, request }) => {
  const headers = await signIn(page, request);
  const id = await create(request, headers, { name: "Found chair" });
  await page.goto(`/item/${id}?tab=ownership`);
  await expect(page.getByRole("tab", { selected: true }).first()).toHaveText("Ownership");
  const records = page.getByRole("button", { name: "Warranties", exact: true });
  await expect(records).toBeVisible();
  await expect(records).toHaveAttribute("aria-pressed", "false");

  await page.goto(`/item/${id}?tab=ownership&section=warranties`);
  await expect(records).toHaveAttribute("aria-pressed", "true");
  await page.reload();
  await expect(records).toHaveAttribute("aria-pressed", "true");
});

test("a link to the ownership tab asks for the records, and the tab itself does not", async ({ page, request }) => {
  const headers = await signIn(page, request, { showEmptyItemFields: true });
  const empty = await create(request, headers, { name: "Found chair" });
  const priced = await create(request, headers, { name: "Bought chair" }, { purchasePrice: 30 });
  const records = page.getByRole("button", { name: "Warranties", exact: true });

  await page.goto(`/item/${priced}`);
  await page.getByRole("tab", { name: "Ownership", exact: true }).click();
  await expect(page.getByRole("tabpanel", { name: "Ownership" }).getByText("$30.00").first()).toBeVisible();
  await expect(page).toHaveURL(/tab=ownership&section=financial$/);
  await expect(records).toBeHidden();
  await page.reload();
  await expect(page.getByRole("tabpanel", { name: "Ownership" }).getByText("$30.00").first()).toBeVisible();
  await expect(records).toBeHidden();

  for (const id of [empty, priced]) {
    await page.goto(`/item/${id}?tab=ownership`);
    await expect(records).toBeVisible();
  }
});

test.describe("west of UTC", () => {
  test.use({ timezoneId: "America/Los_Angeles" });

  test("dates follow the setting and unknown prices are not zero", async ({ page, request }) => {
    const headers = await signIn(page, request, { dateFormat: "DD.MM.YYYY" });
    const room = await newLocation(request, headers, "Workshop");
    const bought = { purchaseDate: "2024-03-05" };
    const unknown = await create(request, headers, { name: "Old lamp", parentId: room }, bought);
    const gift = await create(
      request,
      headers,
      { name: "Gift vase", parentId: room },
      { ...bought, purchasePrice: 0, setPurchasePriceKnown: true }
    );

    await page.goto(`/item/${gift}?tab=financial`);
    const panel = page.getByRole("tabpanel", { name: "Ownership" });
    await expect(panel.getByText("05.03.2024")).toBeVisible();
    await expect(panel.getByText("$0.00").first()).toBeVisible();
    await page.goto(`/item/${unknown}?tab=financial`);
    await expect(panel.getByText("05.03.2024")).toBeVisible();
    await expect(panel.getByRole("link", { name: "Purchase price", exact: true })).toBeVisible();
    await expect(panel).not.toContainText("$0.00");

    await page.goto(`/location/${room}`);
    await page.getByRole("button", { name: "Table", exact: true }).click();
    const row = (name: string) => page.getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });
    await expect(row("Gift vase")).toContainText("$0.00");
    await expect(row("Old lamp")).toContainText("—");
    await expect(row("Old lamp")).not.toContainText("$0.00");

    await page.goto("/profile");
    const saved = page.waitForResponse(
      response =>
        response.request().method() === "PUT" && response.request().postDataJSON()?.dateFormat === "YYYY-MM-DD"
    );
    await choose(page.getByRole("combobox", { name: "Date format" }), { label: "YYYY-MM-DD" });
    expect((await saved).ok()).toBeTruthy();
    await page.goto(`/item/${gift}?tab=financial`);
    await expect(panel.getByText("2024-03-05")).toBeVisible();
  });

  test("saving an item unchanged keeps its price and dates with a decimal comma", async ({ page, request }) => {
    const headers = await signIn(page, request, { overrideFormatLocale: "de-DE", dateFormat: "DD.MM.YYYY" }, "EUR");
    const id = await create(
      request,
      headers,
      { name: "Cordless drill" },
      { purchasePrice: 1234.56, purchaseDate: "2024-03-05", warrantyExpires: "2027-01-01", soldTo: "Neighbour" }
    );
    const record = async () => {
      const { updatedAt: _updated, ...rest } = await (await request.get(`/api/v1/entities/${id}`, { headers })).json();
      return rest;
    };
    const before = await record();

    await page.goto(`/item/${id}?tab=financial`);
    await expect(page.getByText(/^1\.234,56\s€$/).first()).toBeVisible();
    await page.goto(`/item/${id}/edit`);
    await page.getByRole("button", { name: /^Purchase details/ }).click();
    await expect(page.getByLabel("Purchase price").first()).toHaveValue("1234.56");
    const saved = page.waitForResponse(
      response => response.request().method() === "PUT" && new URL(response.url()).pathname.includes(id)
    );
    await page.getByRole("button", { name: "Save", exact: true }).click();
    expect((await saved).ok()).toBeTruthy();
    expect(await record()).toEqual(before);
  });

  test("a currency without decimals shows whole amounts", async ({ page, request }) => {
    const headers = await signIn(page, request, {}, "JPY");
    const id = await create(request, headers, { name: "Rice cooker" }, { purchasePrice: 12000 });
    await page.goto(`/item/${id}?tab=financial`);
    await expect(page.getByText(/^[¥￥]12,000$/).first()).toBeVisible();
    await expect(page.getByRole("main")).not.toContainText("12,000.00");
  });
});

test("a service rule without an interval and maintenance without a date say what is missing", async ({
  page,
  request,
}) => {
  const headers = await signIn(page, request);
  const id = await create(request, headers, { name: "Generator" });
  await makeVehicle(request, headers, id);
  await page.goto(`/item/${id}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await addService(page, "Add plan");
  await panel.getByLabel("Name", { exact: true }).fill("Own plan");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("Own plan", { exact: true })).toBeVisible();
  await addService(page, "Add rule");
  await panel.getByLabel("Name", { exact: true }).fill("No interval");
  await choose(panel.getByLabel("Service operation"), "vehicle.inspect");
  const interval = panel.getByRole("group", { name: "Recurring interval" });
  await interval.getByRole("spinbutton", { name: "Months", exact: true }).fill("0");
  await panel.getByLabel("Confirm this rule and its thresholds").check();
  await panel.getByRole("button", { name: "Preview rule" }).click();
  await expect(panel.getByRole("alert")).toHaveText("Enter at least one interval: months, days or usage above 0.");

  const drill = await create(request, headers, { name: "Drill" });
  await page.goto(`/item/${drill}?tab=maintenance`);
  await page.getByRole("tabpanel", { name: "Maintenance" }).getByRole("button", { name: "Add", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog.getByText("Enter a completed date or a scheduled date.")).toBeVisible();
  await expect(dialog.getByText("Enter a name.")).toBeVisible();
});

test("a cable with tests says why its connectors cannot change", async ({ page, request }) => {
  const headers = await signIn(page, request);
  const id = await create(request, headers, { name: "Bench lead" });
  const url = `/api/v1/entities/${id}/cable-profile`;
  const saved = await request.put(url, {
    headers,
    data: {
      expectedRevision: 0,
      requestKey: crypto.randomUUID(),
      profile: cableProfile(),
    },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  const { revision } = await (await request.get(url, { headers })).json();
  const tested = await request.post(`/api/v1/entities/${id}/cable-tests`, {
    headers,
    data: {
      method: "Documented claim",
      tester: "",
      conditions: "",
      citation: "Datasheet",
      rawText: "",
      observedAt: new Date().toISOString(),
      expectedRevision: revision,
      requestKey: crypto.randomUUID(),
      preview: false,
      measurements: [
        {
          source: "manufacturer",
          property: "marker.state",
          status: "supported",
          outcome: "not_attempted",
          keyValue: "partial",
          unit: "",
          members: [],
          notes: "",
        },
      ],
    },
  });
  expect(tested.ok(), await tested.text()).toBeTruthy();

  await page.goto(`/item/${id}/edit?setup=cable`);
  const end1 = page.locator("[data-cable]").getByRole("group", { name: "Endpoint A", exact: true });
  await choose(end1.getByRole("combobox", { name: "Termination", exact: true }), "receptacle");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText(/^This cable has recorded tests, so its connectors/).first()).toBeVisible();
  await expect(page.getByText(/topology/i)).toHaveCount(0);
});

test("a field shows its limit only near the end, and says when a value is too short", async ({ page, request }) => {
  await signIn(page, request);
  await page.goto("/home");
  await page.getByRole("button", { name: "Add", exact: true }).first().click();
  await page.getByRole("menuitem", { name: /^Item/ }).click();
  const dialog = page.getByRole("dialog");
  const name = dialog.getByRole("textbox", { name: /^Item name/ });
  await name.fill("x".repeat(20));
  await expect(dialog.getByText(/\d+\/255/)).toHaveCount(0);
  await name.fill("x".repeat(240));
  await expect(dialog.getByText("240/255")).toBeVisible();

  await page.goto("/profile");
  await page.getByRole("button", { name: "Change password", exact: true }).click();
  const password = page.getByRole("dialog").getByLabel("New password", { exact: true });
  await expect(page.getByText(/^Enter at least/)).toHaveCount(0);
  await password.fill("abc");
  await expect(page.getByText("Enter at least 6 characters.", { exact: true })).toBeVisible();
  await password.fill("abcdefgh");
  await expect(page.getByText(/^Enter at least/)).toHaveCount(0);
});

test("the browser tab names the page, also after moving between pages", async ({ page, request }) => {
  const headers = await signIn(page, request);
  const room = await newLocation(request, headers, "Pantry");
  const id = await create(request, headers, { name: "Kettle", parentId: room });
  for (const [path, title] of [
    ["/home", "Home"],
    ["/search", "Search"],
    ["/collection", "Collection settings"],
    ["/collection/settings", "Collection settings"],
    ["/collection/entity-types", "Item types"],
    [`/item/${id}`, "Kettle"],
    [`/item/${id}/edit`, "Edit: Kettle"],
    ["/no-such-page", "Page not found"],
  ] as const) {
    await page.goto(path);
    await expect(page).toHaveTitle(`HomeBox | ${title}`);
  }
  await page.goto(`/item/${crypto.randomUUID()}`);
  await expect(page).toHaveTitle("HomeBox | Item not found");

  await page.goto(`/item/${id}`);
  await page.getByRole("link", { name: "Pantry", exact: true }).first().click();
  await expect(page).toHaveTitle("HomeBox | Pantry");
  await page.goBack();
  await expect(page).toHaveTitle("HomeBox | Kettle");
});

test("Diagnostics shows the version to a visitor and copes without a server", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByText(/Version|Build:/)).toHaveCount(0);
  await page.goto("/diagnostics");
  const card = page.getByText("Server version", { exact: true }).locator("xpath=..");
  await expect(card.locator("dd").first()).toHaveText(/\S/);
  await expect(card.locator("dd").first()).not.toHaveText("—");
  await page.route("**/api/v1/status*", route => route.abort());
  await page.reload();
  await expect(card.locator("dd").first()).toHaveText("—");
});

test("a vehicle sold on an unknown date does not show the day of the last edit as the sale", async ({
  page,
  request,
}) => {
  const headers = await signIn(page, request);
  const car = await create(request, headers, { name: "Sold car" });
  await makeVehicle(request, headers, car);
  const { updatedAt } = await (await request.get(`/api/v1/entities/${car}`, { headers })).json();
  const sold = await request.put(`/api/v1/entities/${car}/ownership-costs/disposition`, {
    headers,
    data: {
      kind: "sale",
      precision: "unknown",
      expectedUpdatedAt: updatedAt,
      requestKey: crypto.randomUUID(),
      reviewDisposition: true,
    },
  });
  expect(sold.ok(), await sold.text()).toBeTruthy();
  await page.goto(`/item/${car}`);
  await expect(page.getByRole("button", { name: /^Recent activity/ })).toHaveText(/ · Recorded \w{3} \d{1,2}, \d{4}$/);
  await page.goto(`/item/${car}?tab=activity`);
  await expect(page.locator("time").first()).toHaveText(/^Recorded \w{3} \d{1,2}, \d{4}$/);
});

test("Back returns to the warranties of a vehicle", async ({ page, request }) => {
  const headers = await signIn(page, request);
  const car = await create(request, headers, { name: "Estate car" });
  await makeVehicle(request, headers, car);
  await page.goto(`/item/${car}?tab=ownership&section=warranties`);
  const warranties = page.getByRole("button", { name: "Warranties", exact: true });
  await expect(warranties).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Registration and inspections", exact: true }).click();
  await expect(warranties).toHaveAttribute("aria-pressed", "false");
  await page.getByRole("tab", { name: "Overview", exact: true }).click();
  await expect(page).not.toHaveURL(/section=/);
  await page.goBack();
  await expect(warranties).toHaveAttribute("aria-pressed", "true");
});

test("reversing a cut shows the price that goes back to an empty spool", async ({ page, request }) => {
  const headers = await signIn(page, request);
  const id = await create(
    request,
    headers,
    { name: "Wire spool" },
    { purchasePrice: 10, estimatedMarketValue: 100, soldPrice: 20 }
  );
  const url = `/api/v1/entities/${id}`;
  const send = async (path: string, data: object) => {
    const response = await request.fetch(url + path, {
      method: path === "/cable-profile" ? "PUT" : "POST",
      headers,
      data: { requestKey: crypto.randomUUID(), ...data },
    });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const revision = async () => (await (await request.get(`${url}/wire-stock`, { headers })).json()).revision;
  await send("/cable-profile", {
    expectedRevision: 0,
    profile: { ...cableProfile(), kind: "bulk_wire_spool", endpoints: [] },
  });
  await send("/wire-stock", {
    expectedRevision: await revision(),
    restock: false,
    remainingMm: 1000,
    correctsId: null,
    source: "Tape",
  });
  const cut = {
    requestKey: crypto.randomUUID(),
    expectedRevision: await revision(),
    leadId: crypto.randomUUID(),
    reverseId: null,
    shareBps: null,
    name: "Lead",
    lengthMm: 1000,
    wasteMm: 0,
    source: "Ruler",
    confirm: null,
  };
  await send("/wire-cuts", { ...cut, confirm: await send("/wire-cuts", cut) });

  // An older cut left a 0 that nobody confirmed.
  const { parent: _parent, tags: _tags, ...full } = await (await request.get(url, { headers })).json();
  expect(full).toMatchObject({ purchasePrice: 0, purchasePriceKnown: true });
  const forgot = await request.put(url, { headers, data: { ...full, tagIds: [], setPurchasePriceKnown: false } });
  expect(forgot.ok(), await forgot.text()).toBeTruthy();

  await page.goto(`/item/${id}?tab=stock`);
  await page.getByText("Cut wire", { exact: true }).click();
  await page.getByText("Reverse the latest cut recorded in error").click();
  await page.getByLabel("Reason for reversal").fill("Never cut");
  await page.getByRole("button", { name: "Preview reversal" }).click();
  await expect(page.getByText(/Purchase price · lead \$0\.00 · spool \$10\.00/)).toBeVisible();
  await expect(page.getByText(/Market value · lead — · spool \$100\.00/)).toBeVisible();
  await expect(page.getByText(/Sold for · lead \$0\.00 · spool \$20\.00/)).toBeVisible();
});
