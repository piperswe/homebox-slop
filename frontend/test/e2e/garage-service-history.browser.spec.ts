import { expect, test, type APIRequestContext, type Page } from "../playwright";
import { choose, offered } from "./form-controls";
import { addService, setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

// The worker would answer from its cache where these tests take the server away.
test.use({ serviceWorkers: "block" });

type Fields = Record<string, unknown>;
type Fixture = Awaited<ReturnType<typeof vehicle>>;

async function vehicle(request: APIRequestContext, withProfile = true, timeZone = "UTC") {
  const { session, headers, group } = await setupGarage(request, timeZone);
  async function send(method: "post" | "put" | "delete", path: string, data?: Fields) {
    const response = await request[method](path, { headers, data });
    expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBeTruthy();
    return response.status() === 204 ? undefined : response.json();
  }
  async function read(path: string) {
    const response = await request.get(path, { headers });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  }
  const item = await send("post", "/api/v1/entities", { name: "History car", quantity: 1 });
  const root = `/api/v1/entities/${item.id}`;
  const requestKey = () => crypto.randomUUID();
  if (withProfile)
    await send("put", `${root}/vehicle`, { kind: "automobile", expectedRevision: 0, requestKey: requestKey() });
  return {
    session,
    group,
    itemId: item.id as string,
    root,
    send,
    read,
    post: (path: string, data: Fields) => send("post", root + path, { requestKey: requestKey(), ...data }),
    visit: (data: Fields) =>
      send("post", `${root}/visits`, {
        requestKey: requestKey(),
        payer: "current_owner",
        costKind: "unknown",
        lines: [],
        ...data,
      }),
    evidence: (data: Fields) =>
      send("post", `${root}/historical-services`, {
        requestKey: requestKey(),
        payer: "unknown",
        costKind: "unknown",
        confidence: "reported",
        provenance: "seller",
        lines: [],
        ...data,
      }),
    task: (data: Fields) => send("post", `${root}/maintenance`, { cost: "0", description: "", ...data }),
    async plan(names: string[] = ["Factory plan"]) {
      const plans = [];
      for (const name of names)
        plans.push(
          await send("post", `${root}/schedules`, {
            name,
            basis: "manufacturer",
            enabled: true,
            requestKey: requestKey(),
          })
        );
      return plans;
    },
    rule: (plan: string, name: string, target = { operation: "vehicle.inspect", effect: "inspection_recorded" }) =>
      send("post", `${root}/schedules/${plan}/rules`, {
        name,
        target,
        operationRevision: 1,
        mode: "rolling",
        confirmed: true,
        baseline: { earliest: "2024-01-01", latest: "2024-01-01" },
        limits: [{ variant: "subsequent", months: 12 }],
        requestKey: requestKey(),
      }),
  };
}

const operation = (operationKey: string) => ({ operationKey, operationRevision: 1, answers: {} });

async function open(page: Page, fixture: Fixture) {
  await setSessionCookies(page, fixture.session);
  await page.goto(`/item/${fixture.itemId}?tab=service`);
}

const historyOf = (page: Page) => page.getByTestId("service-history");
const upcomingOf = (page: Page) => page.getByTestId("service-upcoming");
const rowsOf = (page: Page) => historyOf(page).locator("ol > li");
const rowOf = (page: Page, title: string) =>
  rowsOf(page).filter({ has: page.getByRole("heading", { name: title, exact: true }) });
const titlesOf = (page: Page) => rowsOf(page).getByRole("heading");

/** Reports the page hidden and visible again, as when the user returns to an installed app. */
async function returnToPage(page: Page) {
  for (const state of ["hidden", "visible"])
    await page.evaluate(value => {
      Object.defineProperty(document, "visibilityState", { configurable: true, value });
      document.dispatchEvent(new Event("visibilitychange"));
    }, state);
}

test("lists completed visits and evidence in one history, newest first, without inventing facts", async ({
  page,
  request,
}) => {
  test.setTimeout(90_000);
  const car = await vehicle(request);
  const provider = await car.send("post", "/api/v1/garage/providers", {
    name: "North Loop Auto",
    requestKey: crypto.randomUUID(),
  });
  await car.visit({
    title: "Major service",
    date: "2025-06-14",
    providerId: provider.id,
    costKind: "actual",
    currency: "usd",
    totalMinor: 18500,
    lines: [operation("engine_oil.replace")],
  });
  await car.evidence({
    title: "State inspection",
    precision: "day",
    dateFrom: "2025-03-20",
    dateTo: "2025-03-20",
    confidence: "verified",
    provenance: "invoice",
    payer: "current_owner",
    costKind: "actual",
    currency: "usd",
    totalMinor: 4500,
    reportedReading: "57310",
    readingUnit: "mi",
    lines: [operation("vehicle.inspect")],
  });
  await car.task({ name: "Wash", completedDate: "2025-01-04" });
  await car.evidence({
    title: "Tires rotated",
    precision: "month",
    dateFrom: "2024-08-01",
    dateTo: "2024-08-31",
    provenance: "service_book",
    payer: "previous_owner",
  });
  await car.visit({ title: "Brake check", date: "2024-08-01" });
  const coolant = await car.evidence({
    title: "Coolant flush",
    precision: "month",
    dateFrom: "2024-02-01",
    dateTo: "2024-02-29",
    confidence: "verified",
    payer: "current_owner",
    costKind: "actual",
    currency: "usd",
    totalMinor: 12000,
    lines: [operation("coolant.replace")],
  });
  await car.post(`/historical-services/${coolant.id}/reconcile`, {
    date: "2024-02-18",
    expectedRevision: coolant.revision,
  });
  await car.evidence({ title: "Struts", precision: "year", dateFrom: "2023-01-01", dateTo: "2023-12-31" });
  await car.evidence({
    title: "Gearbox oil",
    precision: "unknown",
    confidence: "uncertain",
    provenance: "recollection",
  });
  await car.task({ name: "Replace wipers", scheduledDate: "2099-01-01" });
  const [plan] = await car.plan();
  await car.rule(plan.id, "Annual inspection");
  await car.rule(plan.id, "Coolant", { operation: "coolant.replace", effect: "fluid_exchanged" });
  const accounts = async () => {
    const { totals } = await car.read(`${car.root}/ownership-costs`);
    const { statuses } = await car.read(`${car.root}/schedules`);
    const { state, baseline, baselineId, baselineSource, window } = statuses.find(
      (status: { ruleName: string }) => status.ruleName === "Coolant"
    );
    return { totals, coolant: { state, baseline, baselineId, baselineSource, window } };
  };
  const reconciled = await accounts();
  const exact = { earliest: "2024-02-18", latest: "2024-02-18" };
  expect(reconciled).toMatchObject({
    totals: { amounts: [{ currency: "usd", amount: "350.00" }] },
    coolant: { baseline: exact, baselineSource: { kind: "visit", title: "Coolant flush" } },
  });

  await open(page, car);
  await expect(titlesOf(page)).toHaveCount(8);
  // The two of 1 Aug 2024 are ordered by their random ids.
  expect(
    (await titlesOf(page).allTextContents()).filter(title => !["Tires rotated", "Brake check"].includes(title))
  ).toEqual(["Major service", "State inspection", "Wash", "Coolant flush", "Struts", "Gearbox oil"]);

  const major = rowOf(page, "Major service");
  await expect(major).toContainText("Confirmed visit");
  await expect(major).toContainText(/Jun 14, 2025 · North Loop Auto · Current owner · \$185\.00 paid/);
  await expect(major.getByRole("listitem")).toHaveCount(1);
  const inspection = rowOf(page, "State inspection");
  await expect(inspection).toContainText("Verified evidence");
  await expect(inspection).toContainText("Invoice · 57,310 mi reported · Current owner · $45.00 paid");
  await expect(rowOf(page, "Wash")).toContainText("Completed task");
  await expect(rowOf(page, "Tires rotated")).toContainText("Reported evidence");
  await expect(rowOf(page, "Tires rotated")).toContainText("Aug 2024 · Service book · Previous owner · Unknown cost");
  await expect(rowOf(page, "Struts")).toContainText(/2023 · Seller report · Unknown payer · Unknown cost/);
  await expect(rowOf(page, "Struts")).not.toContainText("January");
  const gearbox = rowOf(page, "Gearbox oil");
  await expect(gearbox).toContainText("Uncertain evidence");
  await expect(gearbox).toContainText("Unknown date · Recollection · Unknown payer · Unknown cost");
  await expect(historyOf(page)).not.toContainText("$0.00");

  // An unfinished task is planned work, not history.
  await expect(historyOf(page).getByText("Replace wipers")).toHaveCount(0);
  await expect(upcomingOf(page).getByText("Replace wipers", { exact: true })).toBeVisible();

  const stats = page.getByTestId("service-history-stats");
  await expect(stats).toContainText("8");
  await expect(stats).toContainText("4 completed, 4 historical");
  await expect(stats).toContainText("$350.00");
  await expect(stats).toContainText("From 3 of 8 records");
  await expect(stats).toContainText("$116.67");
  // Two known costs are too few for an average.
  await historyOf(page).getByText("Service filters", { exact: true }).click();
  await page.getByLabel("From date").fill("2025-01-01");
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect(stats).toContainText("From 2 of 3 records");
  await expect(stats).not.toContainText("Average");
  await page.getByRole("button", { name: "Clear filters" }).click();
  await expect(titlesOf(page)).toHaveCount(8);

  // Unreconciled evidence can be reconciled; a reconciled one is only its visit, and leads to its source.
  await expect(gearbox.getByRole("button", { name: "Turn into a dated visit" })).toBeVisible();
  await expect(major.getByRole("button", { name: "Turn into a dated visit" })).toHaveCount(0);
  const flush = rowOf(page, "Coolant flush");
  await expect(flush).toHaveCount(1);
  await expect(flush).toContainText("Confirmed visit");
  await flush.getByRole("button", { name: "From a historical record" }).click();
  const dialog = page.getByRole("dialog", { name: "Coolant flush" });
  await expect(dialog.getByText("Historical service evidence")).toBeVisible();
  await dialog.getByRole("button", { name: "Back to service visit" }).click();
  await dialog.getByRole("button", { name: "Turn back into a historical record" }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Turn back into a historical record", exact: true })
    .click();
  await expect(flush).toContainText("Verified evidence");
  await expect(flush).toContainText("Feb 2024");
  await expect(titlesOf(page)).toHaveCount(8);
  await expect(stats).toContainText("$350.00");
  // The cost still counts once, and the interval starts from what the evidence knows.
  const undone = await accounts();
  // A month is not an exact day, which the ledger reports.
  expect(undone.totals).toEqual({ ...reconciled.totals, dateGaps: 1 });
  expect(undone.coolant).toMatchObject({
    baseline: { earliest: "2024-02-01", latest: "2024-02-29" },
    baselineSource: { recordId: coolant.id, title: "Coolant flush" },
  });

  await flush.getByRole("button", { name: "Turn into a dated visit" }).click();
  await expect(page.getByLabel("Exact completed date")).toBeFocused();
  await page.getByLabel("Exact completed date").fill("2024-02-18");
  await historyOf(page).locator("form").getByRole("button", { name: "Turn into a dated visit" }).click();
  await expect(flush).toContainText("Confirmed visit");
  await expect(titlesOf(page)).toHaveCount(8);

  await expect(stats).toContainText("$350.00");
  const again = await accounts();
  expect(again.totals).toEqual(reconciled.totals);
  expect(again.coolant).toMatchObject({
    state: reconciled.coolant.state,
    baseline: exact,
    baselineSource: { kind: "visit", title: "Coolant flush" },
  });

  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});

test("shows changes made elsewhere once, and keeps an unsaved draft", async ({ page, request }) => {
  const car = await vehicle(request);
  const event = await car.evidence({ title: "Belt", precision: "day", dateFrom: "2024-02-01", dateTo: "2024-02-01" });
  await open(page, car);
  await expect(rowOf(page, "Belt")).toContainText("Reported evidence");
  await addService(page, "Log service visit");
  const title = page.getByLabel("Title", { exact: true });
  await title.fill("Unsaved draft");

  await car.post(`/historical-services/${event.id}/reconcile`, {
    date: "2024-02-01",
    expectedRevision: event.revision,
  });
  await returnToPage(page);
  await expect(rowOf(page, "Belt")).toContainText("Confirmed visit");
  await expect(rowsOf(page)).toHaveCount(1);
  await expect(title).toHaveValue("Unsaved draft");

  const source = await car.read(`${car.root}/historical-services/${event.id}`);
  await car.post(`/historical-services/${event.id}/undo-reconciliation`, { expectedRevision: source.revision });
  await returnToPage(page);
  await expect(rowOf(page, "Belt")).toContainText("Reported evidence");
  await expect(rowsOf(page)).toHaveCount(1);
  await expect(title).toHaveValue("Unsaved draft");
});

test("follows a reconciliation that is answered after the user went on to another record", async ({
  page,
  request,
}) => {
  const car = await vehicle(request);
  const event = await car.evidence({ title: "Belt", precision: "day", dateFrom: "2024-02-01", dateTo: "2024-02-01" });
  await car.evidence({ title: "Clutch", precision: "day", dateFrom: "2024-03-01", dateTo: "2024-03-01" });
  await open(page, car);
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === `${car.root}/historical-services/${event.id}/reconcile`,
    async route => {
      const response = await route.fetch();
      await release.promise;
      await route.fulfill({ response });
    }
  );
  await rowOf(page, "Belt").getByRole("button", { name: "Turn into a dated visit" }).click();
  await expect(page.getByLabel("Exact completed date")).toHaveValue("2024-02-01");
  await historyOf(page).locator("form").getByRole("button", { name: "Turn into a dated visit" }).click();

  // The menu waits for the answer.
  await page.getByRole("button", { name: "Add to service", exact: true }).click();
  const visit = page.getByRole("menuitem", { name: "Log service visit", exact: true });
  await expect(visit).toHaveAttribute("aria-disabled", "true");
  await expect(visit).toHaveAccessibleDescription("Not available until the last action is done.");
  await page.keyboard.press("Escape");
  await expect(visit).toHaveCount(0);

  await rowOf(page, "Clutch").getByRole("button", { name: "Turn into a dated visit" }).click();
  await expect(page.getByLabel("Exact completed date")).toHaveValue("2024-03-01");
  release.resolve();
  await expect(rowOf(page, "Belt")).toContainText("Confirmed visit");
  await expect(rowsOf(page)).toHaveCount(2);
  await expect(page.getByLabel("Exact completed date")).toHaveValue("2024-03-01");
});

test("keeps a form that is saving, and lists its record", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Earlier visit", date: "2024-02-01" });
  await open(page, car);
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === `${car.root}/visits`,
    async route => {
      const response = await route.fetch();
      await release.promise;
      await route.fulfill({ response });
    }
  );
  const details = rowOf(page, "Earlier visit").getByRole("button", { name: "Service details" });
  await addService(page, "Log service visit");
  await page.getByLabel("Title", { exact: true }).fill("Saved slowly");
  await page.getByLabel("Completed date", { exact: true }).fill("2024-03-01");
  await expect(details).toBeEnabled();
  await page.getByRole("button", { name: "Save service record" }).click();
  await expect(details).toBeDisabled();
  release.resolve();
  await expect(titlesOf(page)).toHaveText(["Saved slowly", "Earlier visit"]);
  await expect(details).toBeEnabled();
});

/** Keeps the answers of a path back until they are released. */
async function holdAnswers(page: Page, car: Fixture, path: string) {
  const asked = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const isPath = (url: URL) => url.pathname === `${car.root}/${path}`;
  await page.route(isPath, async route => {
    asked.resolve();
    await release.promise;
    await route.continue();
  });
  return { asked: asked.promise, release: release.resolve, stop: () => page.unroute(isPath) };
}

/** Presses a button of the history before the panel above has its last answer after a save, and releases it afterwards. */
async function expectHeldButton(page: Page, car: Fixture, path: string) {
  const details = rowOf(page, "Earlier visit").getByRole("button", { name: "Service details" });
  const status = upcomingOf(page).getByRole("status");
  // The history reads its records at the same address, so the panel's own read is the one after the schedule.
  const afterSchedule = path === "service-history";
  let held = await holdAnswers(page, car, afterSchedule ? "schedules" : path);
  await addService(page, "Log service visit");
  await page.getByLabel("Title", { exact: true }).fill(`Saved before ${path}`);
  await page.getByLabel("Completed date", { exact: true }).fill("2024-01-01");
  await page.getByRole("button", { name: "Save service record" }).click();
  await expect(rowOf(page, `Saved before ${path}`)).toBeVisible();
  await held.asked;
  if (afterSchedule) {
    const schedule = held;
    held = await holdAnswers(page, car, path);
    schedule.release();
    await held.asked;
    await schedule.stop();
  }
  await expect(status.first()).toHaveText(/^Loading/);
  await expect(details).toBeEnabled();
  await details.hover();
  await page.mouse.down();
  const top = (await details.boundingBox())!.y;
  held.release();
  await expect(status).toHaveCount(0);
  expect((await details.boundingBox())!.y).toBeCloseTo(top, 0);
  await page.mouse.up();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "Earlier visit" })).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  await held.stop();
}

test("does not move a button away while it is pressed", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Earlier visit", date: "2024-02-01" });
  const [plan] = await car.plan();
  await car.rule(plan.id, "Annual inspection");
  const { statuses } = await car.read(`${car.root}/schedules`);
  await car.post("/appointments", {
    name: "Workshop",
    notes: "",
    scheduledDate: "2098-01-10",
    expectedRevision: 0,
    targets: [statuses[0].occurrence],
  });
  await open(page, car);
  const details = rowOf(page, "Earlier visit").getByRole("button", { name: "Service details" });
  await expect(details).toBeEnabled();
  await expect(upcomingOf(page).getByText("Workshop", { exact: true })).toBeVisible();
  await expect(upcomingOf(page).getByRole("status")).toHaveCount(0);

  await expectHeldButton(page, car, "schedules");
  await expectHeldButton(page, car, "appointments");
});

test("does not move a button away while the work to link is read again", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Earlier visit", date: "2024-02-01" });
  // More than one page, so that older work can be asked for.
  for (let index = 1; index <= 30; index++) await car.visit({ title: `Old visit ${index}`, date: "2023-01-01" });
  const { id } = await car.post("/schedules", { name: "Track plan", basis: "track", enabled: true });
  await car.post(`/schedules/${id}/rules`, {
    name: "Track inspection",
    mode: "preparation",
    confirmed: true,
    operationRevision: 1,
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    taskDays: 7,
  });
  const { today } = await car.read(`${car.root}/schedules`);
  await car.post("/schedules/events", { name: "Track weekend", kind: "track", date: today, timeZone: "UTC" });
  await open(page, car);
  const upcoming = upcomingOf(page);
  await upcoming.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(upcoming.getByRole("combobox", { name: "What to do" }), "complete");
  await expect(upcoming.getByRole("button", { name: "Load older service records" })).toBeEnabled();
  await expectHeldButton(page, car, "service-history");

  // Before the first answer the list says that it is loading.
  const held = await holdAnswers(page, car, "service-history");
  await page.reload();
  await upcoming.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(upcoming.getByRole("combobox", { name: "What to do" }), "complete");
  const work = upcoming.getByRole("combobox", { name: "Qualifying service line" });
  await expect(work).toHaveText(/^Loading/);
  held.release();
  await expect(work).toHaveText("Select completed work");
});

for (const [currency, shown] of [
  ["iqd", /IQD\s0\.125/],
  ["slsh", /0\.13 SLSH/],
] as const)
  test(`shows known costs in ${currency} although the history cannot be read`, async ({ page, request }) => {
    const car = await vehicle(request);
    await car.send("put", "/api/v1/groups", {
      name: car.group.name,
      currency,
      garage: { enabled: true, timeZone: "UTC" },
    });
    await car.task({ name: "Known cost", completedDate: "2024-01-01", cost: "0.125" });
    await page.route(
      url => url.pathname === `${car.root}/service-history` && url.searchParams.has("limit"),
      route => route.fulfill({ status: 503, json: { error: "Test unavailable" } })
    );
    await open(page, car);
    await expect(rowOf(page, "Known cost")).toContainText(shown);
  });

test("shows totals with the digits of the collection's currency", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.send("put", "/api/v1/groups", {
    name: car.group.name,
    currency: "iqd",
    garage: { enabled: true, timeZone: "UTC" },
  });
  const paid = { payer: "current_owner", costKind: "actual", currency: "iqd" };
  for (const [date, totalMinor] of [
    ["2024-01-01", 250],
    ["2024-02-01", 125],
    ["2024-03-01", 375],
  ] as const)
    await car.visit({ title: date, date, totalMinor, ...paid });
  await open(page, car);
  await expect(page.getByTestId("service-history-stats")).toContainText(/IQD\s0\.750/);
  await expect(page.getByTestId("service-history-stats")).toContainText(/average.*IQD\s0\.250/);
});

test("filters only the history, and tasks can still be completed and deleted", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Old service", date: "2023-01-01" });
  await car.evidence({ title: "New evidence", precision: "month", dateFrom: "2025-05-01", dateTo: "2025-05-31" });
  await car.evidence({ title: "Undated evidence", precision: "unknown" });
  await car.task({ name: "Finish me", scheduledDate: "2099-01-01" });
  await car.task({ name: "Delete me", scheduledDate: "2099-01-02" });
  await open(page, car);
  await expect(rowsOf(page)).toHaveCount(3);

  await historyOf(page).getByText("Service filters", { exact: true }).click();
  await page.getByLabel("From date").fill("2025-05-20");
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect(titlesOf(page)).toHaveText(["New evidence"]);
  await expect(page.getByTestId("service-history-stats")).toContainText("0 completed, 1 historical");

  await page.getByLabel("Minimum miles").fill("lots");
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect(historyOf(page).getByRole("alert")).toContainText("Check the filters");
  await expect(titlesOf(page)).toHaveText(["New evidence"]);

  // The form still shows what is applied after the connection was lost.
  await page.context().setOffline(true);
  await expect(page.getByLabel("From date")).toBeHidden();
  await page.context().setOffline(false);
  await expect(page.getByLabel("From date")).toHaveValue("2025-05-20");
  await expect(page.getByLabel("Minimum miles")).toHaveValue("lots");
  await expect(titlesOf(page)).toHaveText(["New evidence"]);

  const task = (name: string) =>
    upcomingOf(page)
      .getByTestId(/^maintenance-entry-/)
      .filter({ hasText: name });
  await task("Finish me").getByRole("button", { name: "Complete", exact: true }).click();
  await expect(task("Finish me")).toHaveCount(0);
  await task("Delete me").getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete maintenance entry", exact: true }).click();
  await expect(task("Delete me")).toHaveCount(0);
  await expect(upcomingOf(page).getByText("No tasks planned.")).toBeVisible();

  await page.getByRole("button", { name: "Clear filters" }).click();
  await expect(rowsOf(page)).toHaveCount(4);
  await expect(rowOf(page, "Finish me")).toContainText("Completed task");
});

test("opens a visit that a new time zone puts in the future", async ({ page, request }) => {
  // These two are never on the same day.
  const car = await vehicle(request, true, "Pacific/Kiritimati");
  const date = new Date().toLocaleDateString("en-CA", { timeZone: "Pacific/Kiritimati" });
  const paid = { payer: "current_owner", costKind: "actual", currency: "usd", totalMinor: 1000 };
  await car.visit({ title: "Ahead of its day", date, ...paid });
  await car.evidence({ title: "Evidence ahead", precision: "day", dateFrom: date, dateTo: date, ...paid });
  await car.send("put", "/api/v1/groups", {
    name: car.group.name,
    currency: car.group.currency,
    garage: { enabled: true, timeZone: "Pacific/Pago_Pago" },
  });
  await open(page, car);
  await expect(titlesOf(page)).toHaveText(["Evidence ahead"]);
  const { totals } = await car.read(`${car.root}/ownership-costs`);
  expect(totals.amounts).toEqual([]);
  await expect(page.getByTestId("service-history-stats")).toContainText("0 completed, 1 historical");
  await expect(page.getByTestId("service-history-stats")).not.toContainText("$10.00");
  const task = upcomingOf(page)
    .getByTestId(/^maintenance-entry-/)
    .filter({ hasText: "Ahead of its day" });
  await task.getByRole("button", { name: "Service details" }).click();
  await expect(page.getByRole("dialog", { name: "Ahead of its day" })).toBeVisible();
});

test("reads more than a page of each kind in order, and recovers from a failed page", async ({ page, request }) => {
  test.setTimeout(120_000);
  const car = await vehicle(request);
  const day = (index: number) => new Date(Date.UTC(2024, 0, 1 - index)).toISOString().slice(0, 10);
  const expected = Array.from({ length: 212 }, (_, index) => `Record ${index}`);
  let linked = "";
  for (const [index, title] of expected.entries()) {
    const date = day(index);
    if (index % 2) linked = (await car.visit({ title, date })).id;
    else await car.evidence({ title, precision: "day", dateFrom: date, dateTo: date });
  }

  let fail = true;
  const later = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === `${car.root}/service-history` && url.searchParams.has("limit"),
    async route => {
      const cursors = ["cursor", "historicalCursor"].map(name => new URL(route.request().url()).searchParams.get(name));
      if (!fail || !cursors.some(cursor => cursor && !cursor.startsWith("ffffffff"))) return route.continue();
      await later.promise;
      await route.fulfill({ status: 503, json: { error: "Test unavailable" } });
    }
  );
  await setSessionCookies(page, car.session);
  // The linked record opens although the rest of the history is still loading.
  await page.goto(`/item/${car.itemId}?tab=service&visit=${linked}`);
  await expect(page.getByRole("dialog", { name: "Record 211" })).toBeVisible();
  await expect(rowsOf(page)).toHaveCount(0);
  later.resolve();
  await page.getByRole("dialog").getByRole("button", { name: "Close", exact: true }).click();

  const problem = page.getByRole("alert").filter({ hasText: "history and its totals are incomplete" });
  await expect(problem).toBeVisible();
  await expect(page.getByTestId("service-history-stats")).toContainText("—");
  await expect(page.getByTestId("service-history-stats")).not.toContainText("completed,");

  fail = false;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(problem).toHaveCount(0);
  await expect(rowsOf(page)).toHaveCount(212);
  expect(await titlesOf(page).allTextContents()).toEqual(expected);
  await expect(page.getByTestId("service-history-stats")).toContainText("106 completed, 106 historical");
  await expect(historyOf(page).getByRole("button", { name: "Load more" })).toHaveCount(0);

  // A failed reload keeps the complete list.
  fail = true;
  await returnToPage(page);
  await expect(page.getByRole("alert").filter({ hasText: "could not be refreshed" })).toBeVisible();
  await expect(rowsOf(page)).toHaveCount(212);
});

test("does not claim that there is no work when the evidence cannot be read", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.evidence({ title: "Unread evidence", precision: "day", dateFrom: "2025-05-01", dateTo: "2025-05-01" });
  await page.route(
    url => url.pathname === `${car.root}/service-history` && !url.searchParams.get("historicalCursor"),
    route =>
      new URL(route.request().url()).searchParams.has("limit")
        ? route.fulfill({ status: 503, json: { error: "Test unavailable" } })
        : route.continue()
  );
  await open(page, car);
  await expect(page.getByRole("alert").filter({ hasText: "history and its totals are incomplete" })).toBeVisible();
  await expect(historyOf(page)).not.toContainText("No completed work yet.");
  await car.visit({ title: "Read visit", date: "2024-02-01" });
  await returnToPage(page);
  // Nor that nothing matches, because the unread record can.
  await expect(titlesOf(page)).toHaveText(["Read visit"]);
  await historyOf(page).getByText("Service filters", { exact: true }).click();
  await page.getByLabel("From date").fill("2025-01-01");
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect(rowsOf(page)).toHaveCount(0);
  await expect(historyOf(page)).not.toContainText("No record matches these filters");
});

test("keeps the history readable when its record metadata or the schedule is unavailable", async ({
  page,
  request,
}) => {
  const car = await vehicle(request);
  const visit = await car.visit({ title: "Readable visit", date: "2024-02-01" });
  // Without a schedule, only the records panel asks for history without a limit.
  let metadata = false;
  await page.route(
    url => url.pathname === `${car.root}/schedules`,
    route => route.fulfill({ status: 404, json: { error: "Not found" } })
  );
  await page.route(
    url => url.pathname === `${car.root}/service-history` && !url.searchParams.has("limit"),
    route => (metadata ? route.continue() : route.fulfill({ status: 503, json: { error: "Test unavailable" } }))
  );
  await setSessionCookies(page, car.session);
  await page.goto(`/item/${car.itemId}?tab=service&visit=${visit.id}`);
  const row = rowOf(page, "Readable visit");
  await expect(row).toBeVisible();
  await expect(row.getByRole("button", { name: "Service details" })).toBeDisabled();
  await expect(historyOf(page).getByRole("alert")).toContainText("Service records could not be loaded.");

  metadata = true;
  await historyOf(page).getByRole("button", { name: "Retry", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Readable visit" })).toBeVisible();
});

test("shows the history with Garage off, and reloads it after a lost connection", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Kept visit", date: "2024-02-01" });
  await car.evidence({ title: "Kept evidence", precision: "unknown" });
  await car.send("put", "/api/v1/groups", {
    name: car.group.name,
    currency: car.group.currency,
    garage: { enabled: false, timeZone: "UTC" },
  });
  await open(page, car);
  await expect(titlesOf(page)).toHaveText(["Kept visit", "Kept evidence"]);
  await expect(page.getByRole("button", { name: "Turn into a dated visit" })).toHaveCount(0);
  await expect(page.getByTestId("service-setup")).toHaveCount(0);

  // Before the page goes offline: Firefox can take it back online at any moment.
  await car.task({ name: "Added meanwhile", completedDate: "2025-02-01" });
  await page.context().setOffline(true);
  await expect(historyOf(page).getByText("Service records require an online connection.")).toBeVisible();
  await page.context().setOffline(false);
  await expect(titlesOf(page)).toHaveText(["Added meanwhile", "Kept visit", "Kept evidence"], { timeout: 30_000 });
});

test("keeps setup closed, and starts everything from one described menu", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 390, height: 500 });
  const car = await vehicle(request);
  await open(page, car);
  const setup = page.getByTestId("service-setup");
  await expect(setup).toBeVisible();
  await expect(setup.getByText("Condition reports", { exact: true })).toBeHidden();
  await expect(page.getByRole("button", { name: "Add plan" })).toHaveCount(0);

  const add = page.getByRole("button", { name: "Add to service", exact: true });
  await add.click();
  const items = page.getByRole("menuitem");
  await expect(items).toHaveCount(10);
  await expect(
    page.getByRole("menuitem", { name: "Add historical evidence", exact: true })
  ).toHaveAccessibleDescription(/The date can be approximate/);
  for (const item of await items.all()) await expect(item).toHaveAccessibleDescription(/\S+ \S+/);
  // A choice that cannot be used says why, and choosing it does nothing.
  const rule = page.getByRole("menuitem", { name: "Add rule", exact: true });
  await expect(rule).toHaveAttribute("aria-disabled", "true");
  await expect(rule).toHaveAccessibleDescription("Add a plan first.");
  await page.keyboard.press("End");
  await expect(rule).toBeFocused();
  await expect(rule).toBeInViewport();
  await page.keyboard.press("Enter");
  await expect(rule).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(add).toBeFocused();

  await addService(page, "Add plan");
  await expect(setup.getByLabel("Name", { exact: true })).toBeFocused();
  await setup.getByLabel("Name", { exact: true }).fill("Factory plan");
  await setup.getByRole("button", { name: "Save", exact: true }).click();
  await expect(setup.getByText("Factory plan", { exact: true })).toBeVisible();
  await addService(page, "Add rule");
  await expect(setup.getByLabel("Plan for this rule")).toBeFocused();
  const controls = setup.locator("[data-setup-editor]").getByRole("combobox");
  await expect.poll(() => controls.count()).toBeGreaterThan(3);
  const right = await controls.evaluateAll(all => all.map(el => el.getBoundingClientRect().right));
  expect(Math.max(...right)).toBeLessThan(390);
  await addService(page, "Add event or storage period");
  await expect(setup.getByLabel("Start date")).toBeVisible();
  await addService(page, "Record condition");
  await expect(setup.getByLabel("Observed on")).toBeVisible();
  // The same choice again leads back to the draft, also when its list was closed.
  await setup.getByLabel("Condition or measurement name").fill("Unsaved signal");
  await setup.getByText("Condition reports", { exact: true }).click();
  await expect(setup.getByLabel("Condition or measurement name")).toBeHidden();
  await addService(page, "Record condition");
  await expect(setup.getByLabel("Condition or measurement name")).toBeVisible();
  await expect(setup.getByLabel("Condition or measurement name")).toHaveValue("Unsaved signal");
  await addService(page, "Find recommendations");
  await expect(page.getByTestId("garage-catalog")).toBeFocused();
  // The recommendations stay open, above the editor.
  await addService(page, "Add plan");
  await expect(setup.getByLabel("Name", { exact: true })).toBeFocused();

  for (const [choice, editor] of [
    ["Log service visit", "Service visit"],
    ["Add historical evidence", "Historical service evidence"],
    ["Add shared invoice", "Shared invoice"],
  ] as const) {
    await addService(page, choice);
    await expect(historyOf(page).getByRole("heading", { name: editor, exact: true })).toBeVisible();
    await expect(historyOf(page).locator("form :focus")).toBeInViewport();
    // The same choice again leads back to the draft.
    const title = historyOf(page).locator("form").getByRole("textbox").first();
    await title.fill("Unsaved record");
    await addService(page, choice);
    await expect(historyOf(page).locator("form :focus")).toBeInViewport();
    await expect(title).toHaveValue("Unsaved record");
    await historyOf(page).getByRole("button", { name: "Cancel", exact: true }).first().click();
  }
  await page.getByRole("button", { name: "Add to service", exact: true }).click();
  // A task without a date is refused.
  await expect(page.getByRole("menuitem", { name: "Add task", exact: true })).toHaveAccessibleDescription(
    "A simple reminder or to-do for a date you choose."
  );
  await page.getByRole("menuitem", { name: "Add task", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Add entry" })).toBeVisible();
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: "Providers, roles and operations" }).click();
  await expect(setup.getByRole("button", { name: "Component roles", exact: true })).toBeVisible();
});

test("still finds recommendations for an archived vehicle, which cannot be changed", async ({ page, request }) => {
  const car = await vehicle(request);
  const item = await car.read(car.root);
  await car.send("put", car.root, { ...item, archived: true, entityTypeId: item.entityType.id });
  await open(page, car);
  await page.getByRole("button", { name: "Add to service", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Add plan", exact: true })).toHaveAttribute("aria-disabled", "true");
  await page.getByRole("menuitem", { name: "Find recommendations", exact: true }).click();
  await expect(page.getByTestId("garage-catalog")).toBeFocused();
});

test("keeps a plan that is started while another one is saved", async ({ page, request }) => {
  const car = await vehicle(request);
  await open(page, car);
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === `${car.root}/schedules`,
    async route => {
      if (route.request().method() !== "POST") return route.continue();
      const response = await route.fetch();
      await release.promise;
      await route.fulfill({ response });
    }
  );
  const setup = page.getByTestId("service-setup");
  await addService(page, "Add plan");
  await setup.getByLabel("Name", { exact: true }).fill("First plan");
  const sent = page.waitForRequest(request => request.method() === "POST" && request.url().endsWith("/schedules"));
  await setup.getByRole("button", { name: "Save", exact: true }).click();
  await sent;
  // What is typed now would not be saved.
  const editor = setup.locator("[data-setup-editor]");
  await expect(editor).toHaveAttribute("inert");
  await addService(page, "Add plan");
  await expect(editor).not.toHaveAttribute("inert");
  await expect(setup.getByLabel("Name", { exact: true })).toHaveValue("");
  await setup.getByLabel("Name", { exact: true }).fill("Second plan");
  await addService(page, "Add plan");
  await expect(setup.getByLabel("Name", { exact: true })).toBeFocused();
  await expect(setup.getByLabel("Name", { exact: true })).toHaveValue("Second plan");
  release.resolve();
  await expect(setup.getByText("First plan", { exact: true })).toBeVisible();
  await expect(setup.getByLabel("Name", { exact: true })).toHaveValue("Second plan");
});

test("keeps a new plan's draft when another plan is deleted", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.plan(["Old plan"]);
  await open(page, car);
  const setup = page.getByTestId("service-setup");
  await addService(page, "Add plan");
  const name = setup.getByLabel("Name", { exact: true });
  await name.fill("Unsaved plan");
  const old = setup.locator("article").filter({ hasText: "Old plan" });
  await old.getByRole("button", { name: "Delete", exact: true }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: /^Delete/ })
    .click();
  await expect(old).toHaveCount(0);
  await expect(name).toHaveValue("Unsaved plan");
});

test("keeps drafts while a skip is undone and while a plan is paused over the limit", async ({ page, request }) => {
  const car = await vehicle(request);
  const [plan] = await car.plan(["Yearly plan"]);
  await car.rule(plan.id, "Annual inspection");
  const { statuses, today } = await car.read(`${car.root}/schedules`);
  await car.post("/schedules/decisions", { occurrence: statuses[0].occurrence, kind: "skip", reason: "Sold soon" });
  await car.post("/schedules/events", { name: "Track weekend", kind: "track", date: today, timeZone: "UTC" });
  let limited = false;
  await page.route(
    url => url.pathname === `${car.root}/schedules`,
    async route => {
      const response = await route.fetch();
      const json = await response.json();
      await route.fulfill({
        response,
        json: limited ? { ...json, projectionLimited: true, statuses: [], upcoming: [] } : json,
      });
    }
  );
  await open(page, car);
  const setup = page.getByTestId("service-setup");
  const name = setup.locator("form").getByLabel("Name", { exact: true });
  await addService(page, "Add plan");
  await name.fill("Unsaved plan");
  const undo = page.getByRole("button", { name: /^Undo skip/ });
  await undo.click();
  await expect(undo).toHaveCount(0);
  await expect(name).toHaveValue("Unsaved plan");

  limited = true;
  await page.reload();
  await setup
    .getByRole("listitem")
    .filter({ hasText: "Track weekend" })
    .getByRole("button", { name: "Edit", exact: true })
    .click();
  await name.fill("Unsaved event");
  const pause = setup.getByRole("button", { name: "Pause plan", exact: true });
  await pause.click();
  await expect(pause).toHaveCount(0);
  await expect(name).toHaveValue("Unsaved event");
});

test("shows the recorded month where another calendar is usual", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.evidence({ title: "Spring", precision: "month", dateFrom: "2024-03-01", dateTo: "2024-03-31" });
  await car.send("put", "/api/v1/users/self/settings", { overrideFormatLocale: "fa-IR" });
  await open(page, car);
  const month = new Intl.DateTimeFormat("fa-IR", { calendar: "gregory", year: "numeric", month: "long" });
  await expect(rowOf(page, "Spring")).toContainText(month.format(new Date(2024, 2, 15)));
});

test("shows a date before the year 1000", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Old visit", date: "0999-06-01" });
  await car.evidence({ title: "Old event", precision: "day", dateFrom: "0900-01-01", dateTo: "0900-01-01" });
  await open(page, car);
  await expect(titlesOf(page)).toHaveText(["Old visit", "Old event"]);
  await expect(rowOf(page, "Old visit")).toContainText("0999-06-01");
  await expect(rowOf(page, "Old event")).toContainText("0900-01-01");
});

test("reconciles evidence of today although the tab was opened yesterday", async ({ page, request }) => {
  const car = await vehicle(request);
  const date = new Date().toISOString().slice(0, 10);
  const yesterday = new Date(Date.now() - 86_400_000).toISOString().slice(0, 10);
  const isHistory = (url: URL) => url.pathname === `${car.root}/service-history`;
  await page.route(isHistory, async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), today: yesterday } });
  });
  await open(page, car);
  await expect(historyOf(page).getByText("No completed work yet.")).toBeVisible();
  await car.evidence({ title: "Wipers", precision: "day", dateFrom: date, dateTo: date });
  await page.unrouteAll({ behavior: "wait" });
  await returnToPage(page);
  await rowOf(page, "Wipers").getByRole("button", { name: "Turn into a dated visit" }).click();
  await historyOf(page).locator("form").getByRole("button", { name: "Turn into a dated visit" }).click();
  await expect(rowOf(page, "Wipers")).toContainText("Confirmed visit");
});

test("keeps a rule locked while it is saved, although a reload ends", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.plan(["First plan", "Other plan"]);
  await open(page, car);
  const setup = page.getByTestId("service-setup");
  await addService(page, "Add rule");
  await setup.getByLabel("Name", { exact: true }).fill("Yearly check");
  await choose(setup.getByLabel("Service operation"), "vehicle.inspect");
  await setup
    .getByRole("group", { name: "Recurring interval" })
    .getByRole("spinbutton", { name: "Months", exact: true })
    .fill("12");
  await setup.getByLabel("Confirm this rule and its thresholds").check();

  const reload = Promise.withResolvers<void>();
  const save = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === `${car.root}/schedules`,
    async route => {
      await reload.promise;
      await route.continue();
    }
  );
  await page.route(
    url => url.pathname.endsWith("/rules"),
    async route => {
      await save.promise;
      await route.continue();
    }
  );
  const other = setup.locator("article").filter({ hasText: "Other plan" });
  const reading = page.waitForRequest(request => new URL(request.url()).pathname === `${car.root}/schedules`);
  await other.getByRole("button", { name: "Delete", exact: true }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: /^Delete/ })
    .click();
  await reading;
  const editor = setup.locator("[data-setup-editor]");
  await setup.getByRole("button", { name: "Save", exact: true }).click();
  await expect(editor).toHaveAttribute("inert");
  reload.resolve();
  await expect(other).toHaveCount(0);
  await expect(page.getByTestId("service-schedules").getByRole("status")).toHaveCount(0);
  await expect(editor).toHaveAttribute("inert");
  save.resolve();
  await expect(editor).toHaveCount(0);
  await expect(setup.locator("article").filter({ hasText: "First plan" })).toContainText("Yearly check");
});

test("asks which plan a new rule is for, and drops the other plan's preview", async ({ page, request }) => {
  const car = await vehicle(request);
  const [first, second] = await car.plan(["First plan", "Second plan"]);
  await open(page, car);
  await addService(page, "Add rule");
  const setup = page.getByTestId("service-setup");
  const plan = setup.getByLabel("Plan for this rule");
  await expect(plan).toHaveAttribute("data-value", first.id);
  await setup.getByLabel("Name", { exact: true }).fill("Yearly check");
  await choose(setup.getByLabel("Service operation"), "vehicle.inspect");
  await setup
    .getByRole("group", { name: "Recurring interval" })
    .getByRole("spinbutton", { name: "Months", exact: true })
    .fill("12");
  await setup.getByLabel("Confirm this rule and its thresholds").check();
  await setup.getByRole("button", { name: "Preview rule" }).click();
  const preview = setup.locator('section[aria-live="polite"]');
  await expect(preview).toContainText("First plan");
  await choose(plan, second.id);
  await expect(preview).toHaveCount(0);
  await setup.getByRole("button", { name: "Save", exact: true }).click();
  await expect(setup.locator("article").filter({ hasText: "Second plan" })).toContainText("Yearly check");
  await expect(setup.locator("article").filter({ hasText: "First plan" })).not.toContainText("Yearly check");
});

test("tells plans of one name apart, and asks again when the chosen one is deleted", async ({ page, request }) => {
  const car = await vehicle(request);
  const [kept] = await car.plan(["Annual"]);
  const other = await car.send("post", `${car.root}/schedules`, {
    name: "Annual",
    basis: "preventive",
    enabled: false,
    requestKey: crypto.randomUUID(),
  });
  await open(page, car);
  await addService(page, "Add rule");
  const setup = page.getByTestId("service-setup");
  const plan = setup.getByLabel("Plan for this rule");
  await expect(plan).toHaveText("Annual · Manufacturer · Enabled");
  expect((await offered(plan, "label")).sort()).toEqual([
    "Annual · Manufacturer · Enabled",
    "Annual · Personal preventive · Paused",
  ]);
  await expect(plan).toHaveAttribute("data-value", kept.id);
  await setup.getByLabel("Name", { exact: true }).fill("Yearly check");
  await choose(setup.getByLabel("Service operation"), "vehicle.inspect");
  await setup
    .getByRole("group", { name: "Recurring interval" })
    .getByRole("spinbutton", { name: "Months", exact: true })
    .fill("12");
  await setup.getByLabel("Confirm this rule and its thresholds").check();

  // The deleted plan can still be chosen until the schedule is read again.
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === `${car.root}/schedules`,
    async route => {
      await release.promise;
      await route.continue();
    }
  );
  const reading = page.waitForRequest(request => new URL(request.url()).pathname === `${car.root}/schedules`);
  const card = setup.locator("article").filter({ hasText: "Personal preventive" });
  await card.getByRole("button", { name: "Delete", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete service plan", exact: true }).click();
  await reading;
  await choose(plan, other.id);
  release.resolve();
  await expect(card).toHaveCount(0);
  await expect(plan).toHaveText("");
  await choose(plan, kept.id);
  await setup.getByRole("button", { name: "Save", exact: true }).click();
  await expect(setup.locator("article")).toContainText("Yearly check");
});

test("does not keep a filter that has no form when Garage is turned off", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Old service", date: "2023-01-01" });
  await car.visit({ title: "New service", date: "2025-01-01" });
  await open(page, car);
  await historyOf(page).getByText("Service filters", { exact: true }).click();
  await page.getByLabel("From date").fill("2024-01-01");
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect(titlesOf(page)).toHaveText(["New service"]);
  await car.send("put", "/api/v1/groups", {
    name: car.group.name,
    currency: car.group.currency,
    garage: { enabled: false, timeZone: "UTC" },
  });
  // The page reads the setting again when its connection comes back.
  await page.context().setOffline(true);
  await expect(historyOf(page).getByText("Service records require an online connection.")).toBeVisible();
  await page.context().setOffline(false);
  await expect(historyOf(page).getByText("Service filters", { exact: true })).toHaveCount(0, { timeout: 30_000 });
  await expect(titlesOf(page)).toHaveText(["New service", "Old service"]);
});

test("offers to try again after an answer that is cut short", async ({ page, request }) => {
  const car = await vehicle(request);
  await car.visit({ title: "Whole again", date: "2024-02-01" });
  let cut = true;
  await page.route(
    url => url.pathname === `${car.root}/maintenance`,
    route => (cut ? route.fulfill({ contentType: "application/json", body: "[" }) : route.continue())
  );
  await open(page, car);
  await expect(page.getByRole("button", { name: "Retry", exact: true })).toBeEnabled();
  cut = false;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(titlesOf(page)).toHaveText(["Whole again"]);
});

test.describe("bookings", () => {
  async function booked(request: APIRequestContext) {
    const car = await vehicle(request);
    const [plan] = await car.plan();
    await car.rule(plan.id, "Annual inspection");
    const { statuses } = await car.read(`${car.root}/schedules`);
    const targets = [statuses[0].occurrence];
    const booking = await car.post("/appointments", {
      name: "Workshop",
      notes: "Bring the key",
      scheduledDate: "2098-01-10",
      expectedRevision: 0,
      targets,
    });
    const reschedule = (scheduledDate: string) =>
      car.send("put", `${car.root}/appointments/${booking.id}`, {
        name: "Workshop",
        notes: "Bring the key",
        scheduledDate,
        expectedRevision: booking.revision,
        requestKey: crypto.randomUUID(),
        targets,
      });
    return { car, booking, reschedule };
  }
  type Booking = { id: string; revision: number; targets: { id: string }[] };
  const complete = (car: Fixture, booking: Booking, performed: Fields[] = [], lines = [operation("vehicle.inspect")]) =>
    car.post(`/appointments/${booking.id}/complete`, {
      expectedRevision: booking.revision,
      performed,
      visit: {
        requestKey: crypto.randomUUID(),
        title: "Workshop done",
        date: "2025-01-10",
        payer: "current_owner",
        costKind: "unknown",
        lines,
      },
    });
  const unavailable = { status: 503, json: { error: "Unavailable" } };
  const isBookings = (root: string) => (url: URL) => url.pathname === `${root}/appointments`;
  const isSchedule = (root: string) => (url: URL) => url.pathname === `${root}/schedules`;
  /** Adds other available work to a booking that was made for one inspection, and completes both. */
  async function completeWithMore(car: Fixture, booking: Booking) {
    const { statuses } = await car.read(`${car.root}/schedules`);
    const more = await car.send("put", `${car.root}/appointments/${booking.id}`, {
      name: "Workshop",
      notes: "Bring the key",
      scheduledDate: "2098-01-10",
      expectedRevision: booking.revision,
      requestKey: crypto.randomUUID(),
      targets: statuses.map((status: Fields) => status.occurrence),
    });
    const lines = [operation("vehicle.inspect"), operation("engine_oil.replace")];
    const lineOf = (target: { occurrence: { revisionId: string } }) => {
      const { ruleName } = statuses.find(
        (status: { occurrence: { revisionId: string } }) =>
          status.occurrence.revisionId === target.occurrence.revisionId
      );
      return ruleName === "Engine oil" ? 1 : 0;
    };
    const performed = more.targets.map((target: { id: string; occurrence: { revisionId: string } }) => ({
      targetId: target.id,
      lineIndex: lineOf(target),
    }));
    expect(performed).toHaveLength(2);
    await complete(car, more, performed, lines);
  }
  async function bookedWithOil(request: APIRequestContext) {
    const made = await booked(request);
    const [plan] = await made.car.plan(["Second plan"]);
    await made.car.rule(plan.id, "Engine oil", { operation: "engine_oil.replace", effect: "fluid_exchanged" });
    return made;
  }

  test("follows a booking that is moved and then cancelled elsewhere", async ({ page, request }) => {
    const { car, booking, reschedule } = await booked(request);
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByText("Workshop", { exact: true })).toHaveCount(1);
    await expect(upcoming.getByText("Bring the key")).toHaveCount(1);
    await expect(upcoming.getByText("Jan 10, 2098")).toBeVisible();

    const moved = await reschedule("2098-02-20");
    await returnToPage(page);
    await expect(upcoming.getByText("Feb 20, 2098")).toBeVisible();
    await expect(upcoming.getByText("Jan 10, 2098")).toHaveCount(0);
    await expect(upcoming.getByText("Workshop", { exact: true })).toHaveCount(1);

    await car.post(`/appointments/${booking.id}/cancel`, { expectedRevision: moved.revision });
    await returnToPage(page);
    await expect(upcoming.getByText("Past appointments (1)")).toBeVisible();
    await expect(upcoming.getByText("Feb 20, 2098")).toBeHidden();
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toHaveCount(0);
  });

  test("manages a booking made elsewhere, also when the bookings answer late", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    await car.post(`/appointments/${booking.id}/cancel`, { expectedRevision: booking.revision });
    const old = await car.read(`${car.root}/appointments`);
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByText("No tasks planned.")).toBeVisible();
    await expect(upcoming.getByText("Past appointments (1)")).toBeVisible();
    const book = (name: string, rule: string) =>
      car.read(`${car.root}/schedules`).then(({ statuses }) =>
        car.post("/appointments", {
          name,
          scheduledDate: "2098-03-01",
          expectedRevision: 0,
          targets: statuses
            .filter((status: { ruleName: string }) => status.ruleName === rule)
            .map((status: { occurrence: unknown }) => status.occurrence),
        })
      );
    await book("Booked elsewhere", "Annual inspection");
    await returnToPage(page);
    await expect(upcoming.getByText("Booked elsewhere", { exact: true })).toHaveCount(1);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toHaveCount(1);

    // The schedule of the open page does not know a rule that was also added elsewhere.
    const [plan] = await car.plan(["Second plan"]);
    await car.rule(plan.id, "Engine oil", { operation: "engine_oil.replace", effect: "fluid_exchanged" });
    await book("Oil booked elsewhere", "Engine oil");
    await returnToPage(page);
    // While it is read again, a loading line moves the buttons.
    await expect(upcoming.getByText(/Second plan$/)).toBeVisible();
    await expect(upcoming.getByRole("status")).toHaveCount(0);
    await upcoming
      .getByRole("listitem")
      .filter({ hasText: "Oil booked elsewhere" })
      .getByRole("button", { name: "Reschedule" })
      .click();
    await expect(upcoming.getByRole("checkbox", { name: /Engine oil/ })).toBeChecked();
    await expect(upcoming.getByRole("button", { name: "Save appointment" })).toBeEnabled();

    // A new booking does not take the place of an unsaved change.
    await upcoming.getByLabel("Title").fill("Unsaved change");
    await page.getByRole("button", { name: "Add to service", exact: true }).click();
    const choice = page.getByRole("menuitem", { name: "Book service", exact: true });
    await expect(choice).toHaveAccessibleDescription("Save or cancel the rescheduling first.");
    await page.keyboard.press("Escape");
    await expect(upcoming.getByLabel("Title")).toHaveValue("Unsaved change");

    // The first answer is from before the bookings, and comes after a log that has them.
    await car.rule(plan.id, "Coolant", { operation: "coolant.replace", effect: "fluid_exchanged" });
    const release = Promise.withResolvers<void>();
    let requests = 0;
    await page.route(isBookings(car.root), async route => {
      if (requests++) return route.continue();
      await release.promise;
      await route.fulfill({ json: old });
    });
    await page.reload();
    await expect(upcoming.getByText("Booked elsewhere", { exact: true })).toBeVisible();
    await expect.poll(() => requests).toBe(1);
    await book("Also booked elsewhere", "Coolant");
    await returnToPage(page);
    await upcoming.getByRole("button", { name: "Show 1 more task" }).click();
    await expect(upcoming.getByText("Also booked elsewhere", { exact: true })).toBeVisible();
    release.resolve();
    await upcoming.getByRole("button", { name: "Show 2 more appointments" }).click();
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toHaveCount(3);
    await expect(upcoming.getByRole("button", { name: "Cancel appointment" })).toHaveCount(3);
    await expect(upcoming.getByText("Also booked elsewhere", { exact: true })).toHaveCount(1);
    expect(requests).toBe(2);
  });

  test("shows a booking that is newer than the log", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    await car.post(`/appointments/${booking.id}/cancel`, { expectedRevision: booking.revision });
    let fail = true;
    await page.route(
      url => url.pathname === `${car.root}/schedules`,
      route => (fail ? route.fulfill({ status: 503, json: { error: "Unavailable" } }) : route.continue())
    );
    await open(page, car);
    await expect(historyOf(page).getByText("No completed work yet.")).toBeVisible();
    const { statuses } = await car.read(`${car.root}/schedules`);
    await car.post("/appointments", {
      name: "After the log",
      scheduledDate: "2098-03-01",
      expectedRevision: 0,
      targets: [statuses[0].occurrence],
    });
    fail = false;
    await page.getByRole("button", { name: "Try again", exact: true }).click();
    const bookings = page.getByTestId("service-appointments");
    await expect(bookings.getByText("After the log", { exact: true })).toBeVisible();
    await expect(bookings.getByRole("button", { name: "Reschedule" })).toHaveCount(1);
    await expect(upcomingOf(page).getByText("After the log", { exact: true })).toHaveCount(1);
  });

  test("shows a booking that is newer than the log although the bookings cannot be read twice", async ({
    page,
    request,
  }) => {
    const { car, booking } = await booked(request);
    await car.post(`/appointments/${booking.id}/cancel`, { expectedRevision: booking.revision });
    const release = Promise.withResolvers<void>();
    await page.route(
      url => url.pathname === `${car.root}/schedules`,
      async route => {
        await release.promise;
        await route.continue();
      }
    );
    let reads = 0;
    await page.route(isBookings(car.root), route =>
      reads++ ? route.fulfill({ status: 503, json: { error: "Unavailable" } }) : route.continue()
    );
    await open(page, car);
    await expect(historyOf(page).getByText("No completed work yet.")).toBeVisible();
    const { statuses } = await car.read(`${car.root}/schedules`);
    await car.post("/appointments", {
      name: "Read once",
      scheduledDate: "2098-03-01",
      expectedRevision: 0,
      targets: [statuses[0].occurrence],
    });
    release.resolve();
    await expect(upcomingOf(page).getByText("Read once", { exact: true })).toHaveCount(1);

    // The failed read can be tried again, and then the booking can be changed.
    await expect(upcomingOf(page).getByText("Could not load service appointments.")).toBeVisible();
    reads = 0;
    await upcomingOf(page).getByRole("button", { name: "Try again", exact: true }).click();
    await upcomingOf(page).getByRole("button", { name: "Reschedule" }).click();
    await expect(upcomingOf(page).getByRole("button", { name: "Save appointment" })).toBeEnabled();
  });

  test("keeps a booking when a later answer is cut short, and recovers", async ({ page, request }) => {
    const { car } = await booked(request);
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
    let cut = true;
    await page.route(isBookings(car.root), route =>
      cut ? route.fulfill({ contentType: "application/json", body: "[" }) : route.continue()
    );
    await returnToPage(page);
    await expect(upcoming.getByText("Could not load service appointments.")).toBeVisible();
    await expect(upcoming.getByText("Workshop", { exact: true })).toHaveCount(1);
    cut = false;
    await returnToPage(page);
    await expect(upcoming.getByText("Could not load service appointments.")).toHaveCount(0);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
  });

  test("stops reading bookings when a page leads back to itself", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    const { items } = await car.read(`${car.root}/appointments`);
    const past = {
      ...items[0],
      id: crypto.randomUUID(),
      entryId: crypto.randomUUID(),
      state: "cancelled",
      name: "Past booking",
    };
    let reads = 0;
    await page.route(isBookings(car.root), route => {
      reads++;
      return route.fulfill({ json: { items: [past], bookedTargets: [], nextCursor: booking.id } });
    });
    await open(page, car);
    await expect(upcomingOf(page).getByText("Past appointments (1)")).toBeVisible();
    // The booking that is on no page is still shown from the log.
    await expect(upcomingOf(page).getByText("Workshop", { exact: true })).toBeVisible();
    await page.waitForLoadState("networkidle");
    expect(reads).toBeLessThanOrEqual(3);
    // The bookings are not complete, so the panel does not say that there are none.
    await expect(upcomingOf(page).getByText("No service appointments planned.")).toHaveCount(0);
    await expect(upcomingOf(page).getByRole("button", { name: "Try again", exact: true })).toBeEnabled();
  });

  test("offers to try again until the first page of bookings is read", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    const { items, bookedTargets } = await car.read(`${car.root}/appointments`);
    const past = {
      ...items[0],
      id: crypto.randomUUID(),
      entryId: crypto.randomUUID(),
      state: "cancelled",
      name: "Past booking",
    };
    let fail = false;
    await page.route(isBookings(car.root), route => {
      if (new URL(route.request().url()).searchParams.has("cursor"))
        return route.fulfill({ json: { items: [past], bookedTargets: [] } });
      return fail
        ? route.fulfill({ status: 503, json: { error: "Unavailable" } })
        : route.fulfill({ json: { items, bookedTargets, nextCursor: booking.id } });
    });
    await open(page, car);
    const upcoming = upcomingOf(page);
    const more = upcoming.getByRole("button", { name: "Load more", exact: true });
    await expect(more).toBeEnabled();
    fail = true;
    await returnToPage(page);
    await expect(upcoming.getByText("Could not load service appointments.")).toBeVisible();
    await more.click();
    await expect(upcoming.getByText("Past appointments (1)")).toBeVisible();
    fail = false;
    await upcoming.getByRole("button", { name: "Try again", exact: true }).click();
    await expect(upcoming.getByText("Could not load service appointments.")).toHaveCount(0);
    await upcoming.getByRole("button", { name: "Reschedule" }).click();
    await expect(upcoming.getByRole("button", { name: "Save appointment" })).toBeEnabled();
  });

  test("lists a saved visit although its form was left while saving", async ({ page, request }) => {
    const { car } = await booked(request);
    await open(page, car);
    const release = Promise.withResolvers<void>();
    await page.route(
      url => url.pathname === `${car.root}/visits`,
      async route => {
        const response = await route.fetch();
        await release.promise;
        await route.fulfill({ response });
      }
    );
    await addService(page, "Log service visit");
    await page.getByLabel("Title", { exact: true }).fill("Left while saving");
    await page.getByLabel("Completed date", { exact: true }).fill("2024-03-01");
    const sent = page.waitForRequest(request => request.method() === "POST" && request.url().endsWith("/visits"));
    await page.getByRole("button", { name: "Save service record" }).click();
    await sent;
    await upcomingOf(page).getByRole("link", { name: "Complete", exact: true }).click();
    await expect(page.getByLabel("Title", { exact: true })).toHaveValue("Workshop");
    release.resolve();
    await expect(titlesOf(page)).toHaveText(["Left while saving"]);
    await expect(page.getByLabel("Title", { exact: true })).toHaveValue("Workshop");
  });

  test("shows the visit of a booking that was completed after the log was read", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    let fail = true;
    await page.route(
      url => url.pathname === `${car.root}/schedules`,
      route => (fail ? route.fulfill({ status: 503, json: { error: "Unavailable" } }) : route.continue())
    );
    await open(page, car);
    await expect(upcomingOf(page).getByText("Workshop", { exact: true })).toBeVisible();
    await complete(car, booking);
    fail = false;
    await page.getByRole("button", { name: "Try again", exact: true }).click();
    await expect(titlesOf(page)).toHaveText(["Workshop done"]);
    await expect(upcomingOf(page).getByText("Past appointments (1)")).toBeVisible();
    await expect(upcomingOf(page).getByText("No tasks planned.")).toBeVisible();
  });

  test("does not offer work for booking that was done elsewhere", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
    // The log and the bookings must agree first, or they are still being read when the booking is completed.
    await expect(upcoming.getByText("No tasks planned.")).toBeVisible();
    await expect(upcoming.getByRole("status")).toHaveCount(0);
    const before = await car.read(`${car.root}/schedules`);
    await complete(car, booking, [{ targetId: booking.targets[0].id, lineIndex: 0 }]);
    const after = await car.read(`${car.root}/schedules`);
    expect(after.statuses[0].occurrence).not.toEqual(before.statuses[0].occurrence);
    const schedules = isSchedule(car.root);
    let reads = 0;
    await page.route(schedules, route => {
      reads++;
      return route.fulfill(unavailable);
    });
    await returnToPage(page);
    await expect(titlesOf(page)).toHaveText(["Workshop done"]);

    // The schedule still has the work, but it is not known to be left to do.
    await expect(page.getByRole("button", { name: "Try again", exact: true })).toBeVisible();
    await addService(page, "Book service");
    const work = upcoming.getByRole("checkbox", { name: /Annual inspection/ });
    await expect(work).toBeDisabled();
    expect(reads).toBe(1);

    // What is offered now can be booked.
    await page.unroute(schedules);
    await page.getByRole("button", { name: "Try again", exact: true }).click();
    await expect(work).toBeEnabled();
    await upcoming.getByLabel("Title").fill("Next inspection");
    await work.check();
    await upcoming.getByRole("button", { name: "Save appointment" }).click();
    await expect(upcoming.getByText("Next inspection", { exact: true })).toBeVisible();
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
  });

  test("does not offer work that was added to a booking and done elsewhere", async ({ page, request }) => {
    const { car, booking } = await bookedWithOil(request);
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
    await completeWithMore(car, booking);
    await page.route(isSchedule(car.root), route => route.fulfill(unavailable));
    await returnToPage(page);
    await expect(titlesOf(page)).toHaveText(["Workshop done"]);
    await expect(page.getByRole("button", { name: "Try again", exact: true })).toBeVisible();
    await addService(page, "Book service");
    await expect(upcoming.getByRole("checkbox", { name: /Annual inspection/ })).toBeDisabled();
    await expect(upcoming.getByRole("checkbox", { name: /Engine oil/ })).toBeDisabled();
  });

  test("does not offer work that was done before the first bookings were read, without a log", async ({
    page,
    request,
  }) => {
    const { car, booking } = await bookedWithOil(request);
    const release = Promise.withResolvers<void>();
    await page.route(
      url => url.pathname === `${car.root}/maintenance`,
      route => route.fulfill(unavailable)
    );
    await page.route(isBookings(car.root), async route => {
      await release.promise;
      await route.continue();
    });
    await open(page, car);
    const upcoming = upcomingOf(page);
    await addService(page, "Book service");
    const works = upcoming.getByRole("checkbox", { name: /Annual inspection|Engine oil/ });
    await expect(works).toHaveCount(2);
    await completeWithMore(car, booking);
    const refresh = Promise.withResolvers<void>();
    let reads = 0;
    await page.route(isSchedule(car.root), async route => {
      reads++;
      await refresh.promise;
      await route.continue();
    });
    release.resolve();
    await expect(upcoming.getByText("Past appointments (1)")).toBeVisible();
    for (const work of await works.all()) await expect(work).toBeDisabled();
    await expect.poll(() => reads).toBe(1);

    // The next work of each rule is offered as soon as the schedule has it.
    refresh.resolve();
    for (const work of await works.all()) await expect(work).toBeEnabled();
    expect(reads).toBe(1);
  });

  test("reads the schedule once after a booking is completed here", async ({ page, request }) => {
    const { car } = await booked(request);
    await open(page, car);
    const upcoming = upcomingOf(page);
    // The list moves down when the tasks are read, and a click must not fall between.
    await expect(upcoming.getByText("No tasks planned.")).toBeVisible();
    await upcoming.getByRole("link", { name: "Complete", exact: true }).click();
    await expect(page.getByLabel("Title", { exact: true })).toHaveValue("Workshop");
    await page.getByLabel("Completed date", { exact: true }).fill("2025-01-10");
    await page.getByRole("button", { name: "Add actual work", exact: true }).click();

    // The bookings answer first, then the log, and the schedule last.
    const log = Promise.withResolvers<void>();
    const schedule = Promise.withResolvers<void>();
    let reads = 0;
    await page.route(
      url => url.pathname === `${car.root}/maintenance`,
      async route => {
        await log.promise;
        await route.continue();
      }
    );
    await page.route(isSchedule(car.root), async route => {
      reads++;
      const response = await route.fetch();
      await schedule.promise;
      await route.fulfill({ response });
    });
    await page.getByRole("button", { name: "Save service record" }).click();
    await expect.poll(() => reads).toBe(1);
    await expect(upcoming.getByText("Past appointments (1)")).toBeVisible();
    const reread = page.waitForResponse(response => isBookings(car.root)(new URL(response.url())));
    log.resolve();
    await expect(titlesOf(page)).toHaveText(["Workshop"]);
    await reread;
    schedule.resolve();
    await addService(page, "Book service");
    await expect(upcoming.getByRole("checkbox", { name: /Annual inspection/ })).toBeEnabled();
    expect(reads).toBe(1);
  });

  test("reads the schedule once after work is taken off a booking here", async ({ page, request }) => {
    const { car } = await booked(request);
    await open(page, car);
    const upcoming = upcomingOf(page);
    const [plan] = await car.plan(["Second plan"]);
    await car.rule(plan.id, "Engine oil", { operation: "engine_oil.replace", effect: "fluid_exchanged" });
    await page.reload();
    // The list moves down when the tasks are read, and a click must not fall between.
    await expect(upcoming.getByText("No tasks planned.")).toBeVisible();
    await upcoming.getByRole("button", { name: "Reschedule" }).click();
    await upcoming.getByRole("checkbox", { name: /Engine oil/ }).check();
    await upcoming.getByRole("checkbox", { name: /Annual inspection/ }).uncheck();

    const schedule = Promise.withResolvers<void>();
    let reads = 0;
    await page.route(isSchedule(car.root), async route => {
      reads++;
      const response = await route.fetch();
      await schedule.promise;
      await route.fulfill({ response });
    });
    const bookings = page.waitForResponse(
      response => response.request().method() === "GET" && isBookings(car.root)(new URL(response.url()))
    );
    await upcoming.getByRole("button", { name: "Save appointment" }).click();
    await bookings;
    schedule.resolve();
    await addService(page, "Book service");
    const work = upcoming.getByRole("checkbox", { name: /Annual inspection/ });
    await expect(work).toBeEnabled();
    expect(reads).toBe(1);
  });

  test("follows a booking whose work alone was changed elsewhere", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    const [plan] = await car.plan(["Second plan"]);
    await car.rule(plan.id, "Engine oil", { operation: "engine_oil.replace", effect: "fluid_exchanged" });
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
    const { statuses } = await car.read(`${car.root}/schedules`);
    const oil = statuses.find((status: { ruleName: string }) => status.ruleName === "Engine oil");
    await car.send("put", `${car.root}/appointments/${booking.id}`, {
      name: "Workshop",
      notes: "Bring the key",
      scheduledDate: "2098-01-10",
      expectedRevision: booking.revision,
      requestKey: crypto.randomUUID(),
      targets: [oil.occurrence],
    });
    const reread = page.waitForResponse(response => isBookings(car.root)(new URL(response.url())));
    await returnToPage(page);
    await reread;
    await upcoming.getByRole("button", { name: "Cancel appointment" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Cancel appointment", exact: true }).click();
    await expect(upcoming.getByText("Past appointments (1)")).toBeVisible();
  });

  test("shows a booking as overdue although the schedule was read on an earlier day", async ({ page, request }) => {
    const { car, reschedule } = await booked(request);
    const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10);
    await reschedule(day(-1));
    await page.route(
      url => url.pathname === `${car.root}/schedules`,
      async route => {
        const response = await route.fetch();
        await route.fulfill({ response, json: { ...(await response.json()), today: day(-3) } });
      }
    );
    await open(page, car);
    const row = page.getByTestId("service-appointments").getByRole("listitem").filter({ hasText: "Workshop" });
    await expect(row).toContainText("Overdue");
  });

  test("does not show an outdated booking when its reload fails or answers late", async ({ page, request }) => {
    const { car, reschedule } = await booked(request);
    // The first answer is read before the booking is moved, and comes after a log that has it moved.
    const first = Promise.withResolvers<void>();
    const second = Promise.withResolvers<void>();
    let requests = 0;
    await page.route(isBookings(car.root), async route => {
      requests++;
      if (requests > 1) {
        await second.promise;
        return route.continue();
      }
      const response = await route.fetch();
      await first.promise;
      await route.fulfill({ response });
    });
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByText("Jan 10, 2098")).toBeVisible();
    await expect.poll(() => requests).toBe(1);
    await reschedule("2098-02-20");
    await returnToPage(page);
    await expect(upcoming.getByText("Feb 20, 2098")).toBeVisible();
    first.resolve();
    await expect.poll(() => requests).toBe(2);
    await expect(upcoming.getByText("Jan 10, 2098")).toHaveCount(0);
    await expect(upcoming.getByText("Workshop", { exact: true })).toHaveCount(1);
    second.resolve();
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
    await expect(upcoming.getByText("Feb 20, 2098")).toBeVisible();

    await page.unroute(isBookings(car.root));
    await page.route(isBookings(car.root), route => route.fulfill({ status: 503, json: { error: "Unavailable" } }));
    await returnToPage(page);
    await expect(upcoming.getByText("Could not load service appointments.")).toBeVisible();
    await expect(upcoming.getByText("Feb 20, 2098")).toBeVisible();
    await expect(upcoming.getByText("Workshop", { exact: true })).toHaveCount(1);
  });

  test("shows a new booking although the log cannot be read again", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    await car.post(`/appointments/${booking.id}/cancel`, { expectedRevision: booking.revision });
    let fail = true;
    await page.route(
      url => url.pathname === `${car.root}/schedules`,
      route => (fail ? route.fulfill({ status: 503, json: { error: "Unavailable" } }) : route.continue())
    );
    await open(page, car);
    await expect(historyOf(page).getByText("No completed work yet.")).toBeVisible();
    const { statuses } = await car.read(`${car.root}/schedules`);
    await car.post("/appointments", {
      name: "After the log",
      scheduledDate: "2098-03-01",
      expectedRevision: 0,
      targets: [statuses[0].occurrence],
    });
    await page.route(
      url => url.pathname === `${car.root}/maintenance`,
      route => route.fulfill({ status: 503, json: { error: "Unavailable" } })
    );
    fail = false;
    await page.getByRole("button", { name: "Try again", exact: true }).click();
    await expect(page.getByText("Service records could not be refreshed.")).toBeVisible();
    const bookings = page.getByTestId("service-appointments");
    await expect(bookings.getByText("After the log", { exact: true })).toBeVisible();
    await expect(bookings.getByRole("button", { name: "Reschedule" })).toBeVisible();
    await expect(bookings.getByRole("button", { name: "Cancel appointment" })).toBeVisible();
    await expect(bookings.getByText("No service appointments planned.")).toHaveCount(0);
  });

  test("does not show a booking as pending when the log has it completed", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    const release = Promise.withResolvers<void>();
    await page.route(
      url => url.pathname === `${car.root}/service-history`,
      async route => {
        await release.promise;
        await route.continue();
      }
    );
    let reads = 0;
    await page.route(isBookings(car.root), route => (reads++ ? route.fulfill(unavailable) : route.continue()));
    await open(page, car);
    const bookings = page.getByTestId("service-appointments");
    await expect(bookings.getByRole("button", { name: "Reschedule" })).toBeVisible();
    await complete(car, booking);
    release.resolve();
    await expect(titlesOf(page)).toHaveText(["Workshop done"]);
    await expect(bookings.getByText("Could not load service appointments.")).toBeVisible();
    await expect(bookings.getByText("Workshop", { exact: true })).toHaveCount(0);
    await expect(upcomingOf(page).getByRole("button", { name: "Reschedule" })).toHaveCount(0);
  });

  test("does not take a booking for newer than a log that was read after it", async ({ page, request }) => {
    const { car, reschedule } = await booked(request);
    const release = Promise.withResolvers<void>();
    let logs = 0;
    await page.route(
      url => url.pathname === `${car.root}/service-history`,
      async route => {
        await release.promise;
        await route.continue();
      }
    );
    await page.route(
      url => url.pathname === `${car.root}/maintenance`,
      route => (logs++ ? route.fulfill(unavailable) : route.continue())
    );
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByText("Jan 10, 2098")).toBeVisible();
    await reschedule("2098-02-20");
    release.resolve();
    await expect(historyOf(page).getByText("No completed work yet.")).toBeVisible();
    await expect(upcoming.getByText("Feb 20, 2098")).toBeVisible();
    await expect(upcoming.getByText("Jan 10, 2098")).toHaveCount(0);
    await expect(upcoming.getByText("Workshop", { exact: true })).toHaveCount(1);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
  });

  test("still manages a booking that was moved after the log was read", async ({ page, request }) => {
    const { car, reschedule } = await booked(request);
    let fail = true;
    await page.route(
      url => url.pathname === `${car.root}/schedules`,
      route => (fail ? route.fulfill(unavailable) : route.continue())
    );
    await open(page, car);
    const upcoming = upcomingOf(page);
    await expect(upcoming.getByText("Jan 10, 2098")).toBeVisible();
    await reschedule("2098-02-20");
    await page.route(
      url => url.pathname === `${car.root}/maintenance`,
      route => route.fulfill(unavailable)
    );
    fail = false;
    await page.getByRole("button", { name: "Try again", exact: true }).click();
    await expect(page.getByText("Service records could not be refreshed.")).toBeVisible();
    await expect(upcoming.getByText("Feb 20, 2098")).toBeVisible();
    await expect(upcoming.getByText("Workshop", { exact: true })).toHaveCount(1);
    await expect(upcoming.getByRole("button", { name: "Reschedule" })).toBeVisible();
    await expect(upcoming.getByRole("button", { name: "Cancel appointment" })).toBeVisible();
  });

  test("does not claim that nothing is planned while bookings are left to read", async ({ page, request }) => {
    const { car, booking } = await booked(request);
    const { items, bookedTargets } = await car.read(`${car.root}/appointments`);
    const past = {
      ...items[0],
      id: crypto.randomUUID(),
      entryId: crypto.randomUUID(),
      state: "cancelled",
      name: "Past booking",
    };
    await page.route(
      url => url.pathname === `${car.root}/maintenance`,
      route => route.fulfill({ status: 503, json: { error: "Unavailable" } })
    );
    await page.route(isBookings(car.root), route =>
      route.fulfill({
        json: new URL(route.request().url()).searchParams.has("cursor")
          ? { items, bookedTargets: [] }
          : { items: [past], bookedTargets, nextCursor: booking.id },
      })
    );
    await open(page, car);
    const bookings = page.getByTestId("service-appointments");
    await expect(bookings.getByText("Past appointments (1)")).toBeVisible();
    await expect(bookings.getByText("No service appointments planned.")).toHaveCount(0);
    await bookings.getByRole("button", { name: "Load more", exact: true }).click();
    await expect(bookings.getByText("Workshop", { exact: true })).toBeVisible();
  });

  test("still manages bookings when the maintenance log cannot be loaded", async ({ page, request }) => {
    const { car } = await booked(request);
    let fail = true;
    await page.route(
      url => url.pathname === `${car.root}/maintenance`,
      route => (fail ? route.fulfill({ status: 503, json: { error: "Unavailable" } }) : route.continue())
    );
    await open(page, car);
    const bookings = page.getByTestId("service-appointments");
    await expect(bookings.getByRole("link", { name: "Complete", exact: true })).toBeVisible();
    await expect(bookings.getByRole("button", { name: "Reschedule" })).toBeVisible();
    await expect(bookings.getByRole("button", { name: "Cancel appointment" })).toBeVisible();
    await expect(upcomingOf(page).getByText("No tasks planned.")).toHaveCount(0);
    await expect(page.getByTestId("service-history-stats")).toHaveCount(0);
    const retry = page.getByRole("button", { name: "Retry", exact: true });
    await expect(retry).toBeEnabled();
    fail = false;
    await retry.click();
    await expect(historyOf(page).getByText("No completed work yet.")).toBeVisible();
    await expect(upcomingOf(page).getByText("Workshop", { exact: true })).toHaveCount(1);
  });
});

test("leaves the global page and an ordinary item's Maintenance tab as they were", async ({ page, request }) => {
  const plain = await vehicle(request, false);
  await plain.task({ name: "Oil the hinges", scheduledDate: "2099-01-01" });
  await plain.task({ name: "Cleaned", completedDate: "2024-01-01" });
  await setSessionCookies(page, plain.session);
  await page.goto(`/item/${plain.itemId}?tab=maintenance`);
  await expect(page.getByText("Oil the hinges", { exact: true })).toBeVisible();
  await expect(page.getByText("Cleaned", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Both", exact: true }).click();
  await expect(page.getByText("Cleaned", { exact: true })).toBeVisible();
  await expect(page.getByRole("tabpanel").getByRole("button", { name: "Add", exact: true })).toBeVisible();
  await expect(page.getByTestId("service-upcoming")).toHaveCount(0);

  await page.goto("/maintenance");
  await expect(page.getByText("Oil the hinges")).toBeVisible();
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  await expect(page.getByText("Cleaned")).toBeVisible();
  await expect(page.getByTestId("maintenance-list-stats")).toBeVisible();
});
