import { expect, test, type APIRequestContext, type Locator, type Page } from "../playwright";
import { choose, offered, openList, pick } from "./form-controls";
import { addService, editServiceDetails, expandEditorSection, openServiceSetup, setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.setTimeout(90_000);

type Json = Record<string, unknown>;

const field = (root: Page | Locator, name: string) => root.getByRole("combobox", { name, exact: true });
const text = (root: Page | Locator, name: string) => root.getByLabel(name, { exact: true });
const button = (root: Page | Locator, name: string) => root.getByRole("button", { name, exact: true });
const box = (root: Page | Locator, name: string) => root.getByRole("checkbox", { name, exact: true });
const section = (page: Page, name: string) => expandEditorSection(page.locator("summary").filter({ hasText: name }));

async function vehicle(page: Page, request: APIRequestContext, name = "Service car") {
  const { session, headers } = await setupGarage(request, "UTC");
  await setSessionCookies(page, session);
  const requestKey = () => crypto.randomUUID();
  async function call(method: "get" | "post" | "put", path: string, data?: Json) {
    const response = await request[method](`/api/v1${path}`, { headers, data });
    expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBeTruthy();
    return response.json();
  }
  async function car(name: string) {
    const { id } = await call("post", "/entities", { name, quantity: 1 });
    await call("put", `/entities/${id}/vehicle`, {
      kind: "automobile",
      expectedRevision: 0,
      requestKey: requestKey(),
    });
    return id as string;
  }
  const id = await car(name);
  const root = `/entities/${id}`;
  const provider = await call("post", "/garage/providers", { name: "North Loop Auto", requestKey: requestKey() });
  return {
    id,
    root,
    call,
    car,
    provider: provider.id as string,
    post: (path: string, data: Json) => call("post", root + path, { requestKey: requestKey(), ...data }),
    async receipt() {
      const { attachments } = await call("post", `${root}/attachments/external`, {
        source_type: "link",
        external_id: "https://example.test/receipt",
        title: "Workshop receipt",
        attachment_type: "manual",
      });
      return attachments[0].id as string;
    },
    open: () => page.goto(`/item/${id}?tab=service`),
    async edit() {
      await page.goto(`/item/${id}?tab=service`);
      await button(page, "Service details").click();
      await editServiceDetails(page);
    },
  };
}

/** Saves and returns what the browser sent. */
async function saved(page: Page, name = "Save service record") {
  const writing = page.waitForResponse(
    r => r.request().method() !== "GET" && /\/(entities|garage)\//.test(new URL(r.url()).pathname)
  );
  await button(page, name).click();
  const response = await writing;
  expect(response.ok(), await response.text()).toBeTruthy();
  return response.request().postDataJSON();
}

/** A list or dialog that closed must not leave the page blocked. */
async function expectUsable(page: Page) {
  await expect(page.locator("body")).not.toHaveCSS("pointer-events", "none");
  await expect(page.locator("main")).toBeVisible();
  expect(await page.locator("main").evaluate(main => !!main.closest("[aria-hidden=true], [inert]"))).toBe(false);
}

test("a visit keeps every choice when only its title changes, and saves each new one", async ({ page, request }) => {
  const car = await vehicle(page, request);
  const meter = await car.post("/meters", {
    name: "Odometer",
    dimension: "distance",
    mode: "counter",
    displayUnit: "mi",
    primary: true,
  });
  const receipt = await car.receipt();
  const { id } = await car.post("/visits", {
    title: "Yearly service",
    date: "2025-03-01",
    notes: "As agreed",
    payer: "previous_owner",
    providerId: car.provider,
    invoiceNumber: "A-17",
    costKind: "actual",
    currency: "usd",
    totalMinor: 12050,
    lines: [],
    reading: {
      meterId: meter.id,
      observation: { at: { date: "2025-03-01", order: 1 }, rawValue: "1950", unit: "mi" },
    },
  });
  const path = `${car.root}/visits/${id}`;
  const before = await car.call("get", path);
  expect(before).toMatchObject({ payer: "previous_owner", providerId: car.provider, reading: { unit: "mi" } });

  await car.edit();
  await text(page, "Title").fill("Yearly service, corrected");
  expect((await saved(page)).reading).toEqual({ readingId: before.reading.id, confirmSameDay: false });
  const renamed = await car.call("get", path);
  expect(renamed).toEqual({ ...before, title: "Yearly service, corrected", revision: renamed.revision });

  await car.edit();
  await expect(field(page, "Who paid?")).toHaveText("Previous owner");
  await expect(field(page, "Cost status")).toHaveText("Actual paid amount");
  await choose(field(page, "Who paid?"), "current_owner");
  await choose(field(page, "Cost status"), "estimate");
  await section(page, "Provider and invoice");
  await expect(field(page, "Service provider")).toHaveText("North Loop Auto");
  await choose(field(page, "Service provider"), "");
  await section(page, "Meter reading");
  await expect(box(page, "Keep the linked reading")).toBeChecked();
  await box(page, "Keep the linked reading").press("Space");
  await expect(box(page, "Keep the linked reading")).not.toBeChecked();
  await section(page, "Evidence");
  await expect(button(page, "Link file")).toBeDisabled();
  await choose(field(page, "Existing attachment"), receipt);
  await choose(field(page, "Evidence type"), "service_history");
  await button(page, "Link file").click();
  await expect(field(page, "Existing attachment")).toHaveText("Choose…");
  const sent = await saved(page);
  expect(sent).not.toHaveProperty("providerId");
  expect(sent).not.toHaveProperty("reading");
  const after = await car.call("get", path);
  expect(after).toMatchObject({ payer: "current_owner", costKind: "estimate", totalMinor: 12050 });
  expect(after.providerId ?? null).toBeNull();
  expect(after.reading ?? null).toBeNull();
  expect(after.evidence).toEqual([expect.objectContaining({ attachmentId: receipt, kind: "service_history" })]);

  // A new reading and another currency, and the reload shows what was stored.
  await car.edit();
  await expect(field(page, "Who paid?")).toHaveText("Current owner");
  await expect(field(page, "Cost status")).toHaveText("Estimate");
  await expect(field(page, "Transaction currency")).toHaveText("USD");
  await choose(field(page, "Transaction currency"), "jpy");
  await text(page, "Total (JPY)").fill("1500");
  await section(page, "Meter reading");
  await expect(field(page, "Meter")).toHaveText("Unknown");
  await choose(field(page, "Meter"), { label: "Odometer" });
  await text(page, "Confirmed reading (mi)").fill("1960");
  await text(page, "Same-day order").fill("2");
  await box(page, "Confirm a separate same-day reading").check();
  expect(await saved(page)).toMatchObject({
    // A yen has no smaller unit.
    currency: "jpy",
    totalMinor: 1500,
    reading: {
      meterId: meter.id,
      confirmSameDay: true,
      observation: { at: { date: "2025-03-01", order: 2 }, rawValue: "1960", unit: "mi" },
    },
  });
  const last = await car.call("get", path);
  expect(last).toMatchObject({ currency: "jpy", currencyExponent: 0, totalMinor: 1500 });
  expect(last.reading).toMatchObject({ value: "1960", unit: "mi" });
  await car.edit();
  await expect(field(page, "Transaction currency")).toHaveText("JPY");
  await expect(text(page, "Total (JPY)")).toHaveValue("1500");
});

test("historical evidence saves its choices and shows them again", async ({ page, request }) => {
  const car = await vehicle(page, request);
  await car.open();
  await addService(page, "Add historical evidence");
  await text(page, "Title").fill("Seller's folder");
  await expect(field(page, "Date precision")).toHaveText("Unknown date");
  await expect(text(page, "Reported date")).toHaveCount(0);
  await choose(field(page, "Date precision"), "month");
  await text(page, "Reported date").fill("2019-06");
  await choose(field(page, "Date precision"), "range");
  await expect(text(page, "End date")).toHaveValue("");
  await expect(text(page, "Reported date")).toHaveValue("");
  await choose(field(page, "Date precision"), "month");
  await text(page, "Reported date").fill("2019-06");
  await choose(field(page, "Source"), "service_book");
  await choose(field(page, "Confidence"), "verified");
  await choose(field(page, "Who paid?"), "previous_owner");
  await section(page, "Provider and invoice");
  await choose(field(page, "Service provider"), car.provider);
  await section(page, "Meter reading");
  await text(page, "Reported reading").fill("54000");
  await choose(field(page, "Unit"), "km");
  await saved(page);
  const list = await car.call("get", `${car.root}/service-history`);
  const [record] = list.historical;
  expect(record).toMatchObject({
    precision: "month",
    dateFrom: "2019-06-01",
    provenance: "service_book",
    confidence: "verified",
    payer: "previous_owner",
    providerId: car.provider,
    reportedReading: "54000",
    readingUnit: "km",
  });

  await car.edit();
  for (const [name, shown] of [
    ["Date precision", "Month only"],
    ["Source", "Service book"],
    ["Confidence", "Verified"],
    ["Who paid?", "Previous owner"],
  ] as const)
    await expect(field(page, name)).toHaveText(shown);
  await section(page, "Meter reading");
  await expect(field(page, "Unit")).toHaveText("km");
  await section(page, "Provider and invoice");
  await choose(field(page, "Service provider"), { label: "None" });
  await saved(page);
  const after = await car.call("get", `${car.root}/historical-services/${record.id}`);
  expect({ ...after, providerId: undefined, providerName: undefined }).toEqual({
    ...record,
    providerId: undefined,
    providerName: undefined,
    revision: after.revision,
  });
  expect(after.providerId ?? null).toBeNull();
});

test("a cost status that would clear prices asks first, also with the keyboard", async ({ page, request }) => {
  const car = await vehicle(page, request);
  await car.post("/visits", {
    title: "Priced",
    date: "2025-03-01",
    payer: "current_owner",
    costKind: "actual",
    currency: "usd",
    totalMinor: 5000,
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1, amountMinor: 5000 }],
  });
  await car.edit();
  const cost = field(page, "Cost status");
  const dialog = page.getByRole("alertdialog");
  const keys: string[] = [];
  const isVisit = (url: URL) => url.pathname.includes(`${car.root}/visits/`);
  await page.route(isVisit, async route => {
    if (route.request().method() !== "PUT") return route.continue();
    keys.push(route.request().postDataJSON().requestKey);
    await route.fulfill({ status: 502, json: { error: "Lost answer" } });
  });
  const lose = async () => {
    const count = keys.length;
    await button(page, "Save service record").click();
    await expect.poll(() => keys.length).toBe(count + 1);
    await expect(page.getByRole("alert").filter({ hasText: "Lost answer" })).toBeVisible();
  };
  await lose();
  await cost.focus();
  // The first letter already picks an option, as in a native select.
  await page.keyboard.press("n");
  await expect(dialog).toContainText("Clear all operation prices");
  await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(cost).toHaveAttribute("data-value", "actual");
  await expectUsable(page);
  // Nothing changed, so a repeated save is still the same request.
  await lose();
  expect(keys[1]).toBe(keys[0]);

  // A dialog hides the rest of the page from roles, so keep the element.
  const element = (await cost.elementHandle())!;
  await pick(cost, "no_charge");
  await expect(dialog).toBeVisible();
  expect(await element.getAttribute("data-value")).toBe("actual");
  await dialog.getByRole("button", { name: "Clear prices", exact: true }).click();
  await expect(cost).toHaveAttribute("data-value", "no_charge");
  await expectUsable(page);
  await page.unroute(isVisit);
  const sent = await saved(page);
  expect(keys).not.toContain(sent.requestKey);
  expect(sent).toMatchObject({ costKind: "no_charge", totalMinor: 0 });
  expect(sent.lines[0].amountMinor ?? null).toBeNull();
});

test("an existing entry is enriched only when its date is confirmed", async ({ page, request }) => {
  const car = await vehicle(page, request);
  await car.call("post", `${car.root}/maintenance`, {
    name: "Old entry",
    description: "",
    cost: "0",
    completedDate: "2024-05-02",
  });
  await car.open();
  await button(page, "Add service details").click();
  const confirmed = box(page, "Confirm the actual completion date for this existing entry.");
  await expect(confirmed).not.toBeChecked();
  await page.getByText("Confirm the actual completion date for this existing entry.").click();
  await expect(confirmed).toBeChecked();
  // Another date than the entry has is only taken with the confirmation.
  await text(page, "Completed date").fill("2024-05-03");
  await confirmed.uncheck();
  const refused = page.waitForResponse(r => r.url().endsWith("/visits") && r.request().method() === "POST");
  await button(page, "Save service record").click();
  expect((await refused).ok()).toBe(false);
  await expect(page.getByText(/confirm the actual completed date for this entry/)).toBeVisible();
  await expect(confirmed).toBeEnabled();
  await confirmed.check();
  expect(await saved(page)).toMatchObject({ confirmLegacyDate: true, date: "2024-05-03" });
  await page.reload();
  await button(page, "Service details").click();
  await editServiceDetails(page);
  await expect(text(page, "Title")).toHaveValue("Old entry");
  await expect(text(page, "Completed date")).toHaveValue("2024-05-03");
});

test("a shared invoice asks before an item loses its operations, and needs every item", async ({ page, request }) => {
  const car = await vehicle(page, request);
  const second = await car.car("Second car");
  const third = await car.car("Third car");
  const receipt = await car.receipt();
  await car.open();
  await addService(page, "Add shared invoice");
  await choose(field(page, "Transaction currency"), "jpy");
  await text(page, "Total (JPY)").fill("50");
  await choose(field(page, "Service provider"), car.provider);
  const one = page.getByRole("group", { name: "Allocation 1", exact: true });
  const two = page.getByRole("group", { name: "Allocation 2", exact: true });
  await text(one, "Title").fill("First share");
  await text(one, "Amount").fill("20");
  await text(two, "Title").fill("Second share");
  await text(two, "Amount").fill("30");
  await choose(field(two, "Who paid?"), "previous_owner");

  // Closed again, so the form has to open it to show what is missing.
  const writes: string[] = [];
  page.on("request", r => {
    if (r.method() !== "GET" && r.url().includes("/service-invoices")) writes.push(r.url());
  });
  const item = field(two, "Item");
  const element = (await item.elementHandle())!;
  await element.evaluate(node => (node.closest("details")!.open = false));
  await button(page, "Save service record").click();
  await expect(item).toBeFocused();
  await expect(item).toHaveAttribute("aria-invalid", "true");
  expect(writes).toEqual([]);

  await choose(item, second);
  await expect(item).not.toHaveAttribute("aria-invalid");
  await button(two, "Add operation").click();
  await choose(field(two, "Operation"), "vehicle.inspect");
  const dialog = page.getByRole("alertdialog");
  await pick(item, third);
  await expect(dialog).toContainText("Change this item and clear the operations");
  await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(item).toHaveText("Second car");
  await expect(field(two, "Operation")).toHaveAttribute("data-value", "vehicle.inspect");
  await expectUsable(page);
  await pick(item, third);
  await dialog.getByRole("button", { name: "Change item", exact: true }).click();
  await expect(item).toHaveText("Third car");
  await expect(field(two, "Operation")).toHaveCount(0);
  await expectUsable(page);

  // Items that the search does not find stay chosen, with their operations.
  await button(two, "Add operation").click();
  await choose(field(two, "Operation"), "vehicle.inspect");
  await text(page, "Find an item").fill("nothing has this name");
  await expect.poll(() => offered(item)).toEqual(["", third]);
  await expect(item).toHaveText("Third car");
  await expect(field(one, "Item")).toHaveText("Service car");
  expect(await offered(field(one, "Item"))).toEqual(["", car.id]);
  await expect(field(two, "Operation")).toHaveAttribute("data-value", "vehicle.inspect");

  await expect(button(page, "Link file")).toBeDisabled();
  await choose(field(page, "Receipt"), receipt);
  await button(page, "Link file").click();
  // Once is enough.
  await expect(button(page, "Link file")).toBeDisabled();

  // The last one is for the whole invoice.
  await button(page, "Add charge or note").last().click();
  await choose(field(page, "Charge or note"), "receipt.authorization");
  await text(page, "Reference").fill("Lost with the kind");
  await choose(field(page, "Charge or note"), "receipt.verification_outcome");
  await expect(text(page, "Reference")).toHaveValue("");
  await expect(field(page, "Status")).toHaveText("Unknown");
  await choose(field(page, "Status"), "Still present");
  const creating = page.waitForResponse(r => r.url().endsWith("/service-invoices") && r.request().method() === "POST");
  const sent = await saved(page);
  expect(sent).toMatchObject({
    currency: "jpy",
    totalMinor: 50,
    evidence: [{ attachmentId: receipt, kind: "receipt" }],
  });
  expect(sent.items.map((row: Json) => row.itemId)).toEqual([car.id, third]);
  expect(sent.items[1].visit.lines).toHaveLength(1);
  expect(sent.details).toEqual([
    { key: "receipt.verification_outcome", notes: "", answers: { status: { value: "Still present" } } },
  ]);
  const { id } = await (await creating).json();
  const created = await car.call("get", `/garage/service-invoices/${id}`);
  expect(created).toMatchObject({ providerId: car.provider, currency: "jpy", totalMinor: 50 });
  expect(created.evidence).toEqual([expect.objectContaining({ attachmentId: receipt })]);
  expect(created.visits.map((visit: Json) => [visit.itemId, visit.payer]).sort()).toEqual(
    [
      [car.id, "current_owner"],
      [third, "previous_owner"],
    ].sort()
  );

  // Looking at the saved choices is not an edit, so the details are left out and stay.
  await car.edit();
  await expect(field(page, "Charge or note")).toHaveText("Verification outcome");
  await expect(field(page, "Status")).toHaveText("Still present");
  await expect(field(page, "Item")).toBeDisabled();
  await text(page, "Invoice number").fill("B-2");
  expect(await saved(page)).not.toHaveProperty("details");
  const after = await car.call("get", `/garage/service-invoices/${created.id}`);
  expect(after.details).toEqual(created.details);
  expect(after.visits.map((visit: Json) => visit.payer)).toEqual(created.visits.map((visit: Json) => visit.payer));
});

test("booked work is linked to the line that is chosen for it", async ({ page, request }) => {
  const car = await vehicle(page, request);
  const plan = await car.post("/schedules", { name: "Factory plan", basis: "manufacturer", enabled: true });
  await car.post(`/schedules/${plan.id}/rules`, {
    name: "Annual inspection",
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    operationRevision: 1,
    mode: "rolling",
    confirmed: true,
    baseline: { earliest: "2024-01-01", latest: "2024-01-01" },
    limits: [{ variant: "subsequent", months: 12 }],
  });
  await car.open();
  await addService(page, "Book service");
  const work = page.getByRole("group", { name: "Scheduled work" }).getByRole("checkbox");
  await expect(work).toHaveCount(1);
  await expect(work).not.toBeChecked();
  await page.getByRole("group", { name: "Scheduled work" }).getByText("Annual inspection").click();
  await expect(work).toBeChecked();
  await text(page, "Title").fill("Workshop");
  await page.getByLabel("Appointment date").fill("2098-01-10");
  const booking = page.waitForResponse(r => r.url().endsWith("/appointments") && r.request().method() === "POST");
  await page
    .locator("form")
    .filter({ has: work })
    .getByRole("button", { name: "Save appointment", exact: true })
    .click();
  expect((await booking).request().postDataJSON().targets).toHaveLength(1);

  await page.getByTestId("service-upcoming").getByRole("link", { name: "Complete", exact: true }).click();
  await button(page, "Add operation").click();
  await choose(field(page, "Operation"), "vehicle.inspect");
  await button(page, "Add operation").click();
  await choose(field(page, "Operation").last(), "vehicle.inspect");
  const performed = field(page, "Work performed");
  await expect(performed).toHaveText("Unperformed");
  const lines = (await offered(performed)).filter(Boolean);
  expect(lines).toHaveLength(2);
  // The choice replaces the select, whose list is still closing then.
  await pick(performed, lines[1]!);
  await expect(performed).toHaveCount(0);
  await expectUsable(page);
  await button(page, "Unlink booked work").click();
  await expect(performed).toHaveText("Unperformed");
  await pick(performed, lines[1]!);
  // The same work cannot be recorded twice. The link stays with the chosen line, not with its number.
  const other = page.locator(`[id="service-line-${lines[0]}"]`);
  await expandEditorSection(other.locator("summary").first());
  await button(other, "Remove line").click();
  await expect(page.getByText(/^Linked to /)).toBeVisible();
  const sent = await saved(page);
  expect(sent.visit.lines).toHaveLength(1);
  expect(sent.performed).toEqual([expect.objectContaining({ lineIndex: 0 })]);
});

test("a plan saves its type and both switches, and work is snoozed until a reading", async ({ page, request }) => {
  const car = await vehicle(page, request);
  const meter = await car.post("/meters", {
    name: "Odometer",
    dimension: "distance",
    mode: "counter",
    displayUnit: "mi",
    primary: true,
  });
  await car.post(`/meters/${meter.id}/readings`, {
    at: { date: "2024-06-01", order: 1 },
    rawValue: "1950",
    unit: "mi",
  });
  await car.open();
  await addService(page, "Add plan");
  const setup = page.getByTestId("service-setup");
  await text(setup, "Name").fill("Weekend plan");
  expect(await offered(field(setup, "Plan type"))).toEqual(["manufacturer", "preventive", "track"]);
  await choose(field(setup, "Plan type"), "track");
  await expect(box(setup, "Enabled")).toBeChecked();
  await box(setup, "Enabled").uncheck();
  await box(setup, "Use severe-duty intervals").check();
  const creating = page.waitForResponse(r => r.url().endsWith("/schedules") && r.request().method() === "POST");
  await button(setup, "Save").click();
  const response = await creating;
  expect(response.ok(), await response.text()).toBeTruthy();
  const plan = await response.json();
  const plans = async () => (await car.call("get", `${car.root}/schedules`)).plans;
  expect(await plans()).toEqual([
    expect.objectContaining({ name: "Weekend plan", basis: "track", enabled: false, severeDuty: true }),
  ]);
  await page.reload();
  await openServiceSetup(page);
  await button(setup, "Edit").click();
  await expect(field(setup, "Plan type")).toHaveText("Track");
  await expect(box(setup, "Enabled")).not.toBeChecked();
  await expect(box(setup, "Use severe-duty intervals")).toBeChecked();
  await box(setup, "Enabled").check();
  await box(setup, "Use severe-duty intervals").uncheck();
  const changing = page.waitForResponse(
    r => r.url().endsWith(`/schedules/${plan.id}`) && r.request().method() === "PUT"
  );
  await button(setup, "Save").click();
  expect((await changing).ok()).toBe(true);
  expect(await plans()).toEqual([
    expect.objectContaining({ name: "Weekend plan", basis: "track", enabled: true, severeDuty: false }),
  ]);

  await car.post(`/schedules/${plan.id}/rules`, {
    name: "Annual inspection",
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    operationRevision: 1,
    mode: "rolling",
    confirmed: true,
    baseline: { earliest: "2024-01-01", latest: "2024-01-01" },
    limits: [{ variant: "subsequent", months: 12 }],
  });
  await page.reload();
  const filter = field(page, "Filter plans");
  expect(await offered(filter)).toEqual(["", "manufacturer", "preventive", "track"]);
  await choose(filter, "manufacturer");
  await expect(button(page, "Manage occurrence")).toHaveCount(0);
  await choose(filter, "");
  await button(page, "Manage occurrence").click();
  const action = field(page, "Occurrence action");
  await expect(action).toHaveText("Snooze");
  expect(await offered(action)).toEqual(["snooze", "skip", "clear"]);
  await choose(field(page, "Snooze until"), "reading");
  const until = field(page, "Meter");
  await expect(until).toHaveText("Select a meter");
  const list = await openList(until);
  await expect(list.getByRole("option", { name: "Select a meter" })).toBeDisabled();
  await page.keyboard.press("Escape");
  const form = page.locator("form").filter({ has: action });
  await button(form, "Save").click();
  await expect(until).toBeFocused();
  await expect(until).toHaveAttribute("aria-invalid", "true");
  await choose(until, meter.id);
  await text(form, "Accumulated usage (mi)").fill("2500");
  const deciding = page.waitForResponse(r => r.request().method() !== "GET" && r.url().includes(car.id));
  await button(form, "Save").click();
  const decided = await deciding;
  expect(decided.ok(), await decided.text()).toBeTruthy();
  expect(decided.request().postDataJSON()).toMatchObject({
    kind: "snooze",
    untilDate: "",
    untilReading: { meterId: meter.id, quantity: "2500", unit: "mi" },
  });
  const { statuses } = await car.call("get", `${car.root}/schedules`);
  // 2500 miles in kilometres.
  expect(statuses[0].decision).toMatchObject({
    kind: "snooze",
    untilUsage: { meterId: meter.id, quantity: "100584/25" },
  });
  await page.reload();
  await expect(page.getByTestId("service-upcoming").getByText(/ · Snooze$/)).toBeVisible();
});

test("the catalog looks for the chosen operating conditions", async ({ page, request }) => {
  const car = await vehicle(page, request);
  await car.open();
  await addService(page, "Find recommendations");
  const duty = field(page, "Operating conditions");
  await expect(duty).toHaveText("Normal use");
  const matching = page.waitForRequest(r => r.method() === "POST" && r.url().includes("catalog"));
  await choose(duty, "severe");
  await button(page.getByTestId("garage-catalog"), "Check applicability").click();
  expect((await matching).postDataJSON()).toEqual({ duty: "severe", answers: {} });
});

test("the provider editor opens with the focus on its first field", async ({ page, request }) => {
  const car = await vehicle(page, request);
  await car.open();
  const setup = await openServiceSetup(page);
  await button(setup, "Providers, roles and operations").click();
  await expect(field(setup, "Service provider")).toBeFocused();
});

test("a list that is open while its form saves changes nothing", async ({ page, request }) => {
  const car = await vehicle(page, request);
  await car.open();
  await addService(page, "Log service visit");
  await text(page, "Title").fill("Saved slowly");
  await text(page, "Completed date").fill("2024-03-01");
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname.endsWith(`${car.root}/visits`),
    async route => {
      await release.promise;
      await route.continue();
    }
  );
  const payer = field(page, "Who paid?");
  const element = (await payer.elementHandle())!;
  const writing = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith(`${car.root}/visits`));
  const list = await openList(payer);
  await element.evaluate(node => (node as HTMLButtonElement).form!.requestSubmit());
  expect((await writing).postDataJSON().payer).toBe("current_owner");
  await list.getByRole("option", { name: "Previous owner", exact: true }).click();
  expect(await element.getAttribute("data-value")).toBe("current_owner");
  release.resolve();
  await expect(page.getByRole("heading", { name: "Saved slowly", exact: true })).toBeVisible();
  await expectUsable(page);
});
