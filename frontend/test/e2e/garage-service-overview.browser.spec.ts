import { expect, test, type APIRequestContext, type Page } from "../playwright";
import { choose, offered } from "./form-controls";
import { addService, setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

type Kind = "overdue" | "today" | "soon" | "fine" | "review";
const operations = [
  ["engine_oil.replace", "fluid_exchanged"],
  ["brake_fluid.replace", "fluid_exchanged"],
  ["coolant.replace", "fluid_exchanged"],
  ["vehicle.inspect", "inspection_recorded"],
] as const;

/** A vehicle whose plans have services in the given states. */
async function garageCar(request: APIRequestContext, page: Page) {
  const { session, headers } = await setupGarage(request, "UTC");
  const send = async (method: "post" | "put", path: string, data: object) => {
    const response = await request[method](path, { headers, data: { requestKey: crypto.randomUUID(), ...data } });
    expect(response.ok(), `${path}: ${await response.text()}`).toBeTruthy();
    return response.json();
  };
  const { id } = await send("post", "/api/v1/entities", { name: "Long plan car", quantity: 1 });
  const root = `/api/v1/entities/${id}`;
  await send("put", `${root}/vehicle`, { kind: "automobile", expectedRevision: 0 });
  const read = async () => (await request.get(`${root}/schedules`, { headers })).json();
  const today = (await read()).today as string;
  const day = (offset: number) =>
    new Date(Date.parse(`${today}T00:00:00Z`) + offset * 86_400_000).toISOString().slice(0, 10);
  const since = (offset: number, limit: object) => ({
    baseline: { earliest: day(offset), latest: day(offset) },
    baselinePhase: "subsequent",
    limits: [{ variant: "subsequent", ...limit }],
  });
  const rules: Record<Kind, object> = {
    overdue: since(-100, { days: 90 }),
    today: since(-90, { days: 90 }),
    soon: since(-80, { days: 90, leadDays: 30 }),
    fine: since(-10, { days: 900, leadDays: 30 }),
    review: { limits: [{ variant: "subsequent", months: 12 }] },
  };
  let made = 0;
  return {
    id,
    root,
    today,
    day,
    read,
    post: (path: string, data: object) => send("post", root + path, data),
    put: (path: string, data: object) => send("put", root + path, data),
    async plan(name: string, services: Partial<Record<Kind, number>>, basis = "preventive") {
      const plan = await send("post", `${root}/schedules`, { name, basis, enabled: true });
      for (const [kind, count] of Object.entries(services) as [Kind, number][])
        for (let index = 1; index <= count; index++) {
          const [operation, effect] = operations[made++ % operations.length]!;
          await send("post", `${root}/schedules/${plan.id}/rules`, {
            name: `${kind} ${index}`,
            target: { operation, effect },
            operationRevision: 1,
            mode: "rolling",
            confirmed: true,
            ...rules[kind],
          });
        }
      return plan;
    },
    async open() {
      await setSessionCookies(page, session);
      await page.goto(`/garage/${id}?tab=service`);
      await expect(page.getByTestId("service-history").getByRole("heading", { name: "Service history" })).toBeVisible();
    },
  };
}

const servicesOf = (page: Page) => page.getByTestId("service-status");
const namesOf = async (page: Page) =>
  (await servicesOf(page).locator("summary .font-medium").allInnerTexts()).map(text => text.trim());
/** Where the history begins, from the top of the page. */
const historyStart = (page: Page) =>
  page
    .getByTestId("service-history")
    .getByRole("heading", { name: "Service history" })
    .evaluate(heading => heading.getBoundingClientRect().bottom + window.scrollY);

test("a plan of many services keeps the history in view and says first what is due", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  const car = await garageCar(request, page);
  await car.plan("Factory plan", { fine: 9, review: 4, soon: 3, today: 1, overdue: 3 }, "manufacturer");
  await car.plan("Winter care", { fine: 4 });
  const checklist = Array.from({ length: 40 }, (_, index) => `- Step ${index + 1}`).join("\n");
  for (const [index, name] of ["Wash and wax", "Clean the boot", "Order mats"].entries())
    await car.post("/maintenance", { name, scheduledDate: car.day(5 + index), description: checklist, cost: "0" });
  const { statuses } = await car.read();
  const booked = statuses.find((status: { ruleName: string }) => status.ruleName === "overdue 1");
  await car.post("/appointments", {
    name: "Spring booking",
    scheduledDate: car.day(3),
    // Lines can also be separated the way old files do it.
    notes: checklist.replaceAll("\n", "\r").slice(0, 150),
    targets: [booked.occurrence],
  });
  const many = statuses.filter((status: { ruleName: string }) => status.ruleName.startsWith("fine"));
  await car.post("/appointments", {
    name: "Big booking",
    scheduledDate: car.day(4),
    notes: checklist,
    targets: many.map((status: { occurrence: unknown }) => status.occurrence),
  });
  await car.post("/appointments", {
    name: "Late booking",
    scheduledDate: car.day(6),
    notes: checklist,
    targets: [statuses.find((status: { ruleName: string }) => status.ruleName === "soon 1").occurrence],
  });
  await car.open();
  const services = servicesOf(page);
  await expect(services.getByTestId("service-summary")).toHaveText(
    "24 services in 2 plans · 3 overdue · 1 due · 3 due soon · 4 need your input"
  );
  // The next booking and the next tasks are shown, the others open on request.
  await expect(page.getByText("Spring booking")).toBeVisible();
  await expect(page.getByText("Late booking")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Show 1 more task" })).toBeVisible();
  await page.getByRole("button", { name: "Show 2 more appointments" }).click();
  await expect(page.getByText("Late booking")).toBeVisible();
  await expect(page.getByText("Wash and wax")).toBeVisible();
  // A booking of many services lists them on request.
  const bookings = page.getByRole("listitem").filter({ hasText: "Big booking" });
  await expect(bookings.getByRole("listitem").locator("visible=true")).toHaveCount(0);
  await expect(page.getByText("Step 40").locator("visible=true")).toHaveCount(0);
  await bookings.getByText("Notes", { exact: true }).click();
  await expect(bookings.getByText("Step 40")).toBeVisible();
  await bookings.getByText("Notes", { exact: true }).click();
  await bookings.getByText("13 services", { exact: true }).click();
  await expect(bookings.getByRole("listitem").locator("visible=true")).toHaveCount(13);
  await bookings.getByText("13 services", { exact: true }).click();
  await page.getByRole("button", { name: "Show fewer appointments" }).click();
  await expect(bookings).toHaveCount(0);
  const shown = await namesOf(page);
  expect(shown).toHaveLength(5);
  expect(shown.slice(0, 3).every(name => name.startsWith("overdue"))).toBe(true);
  expect(shown[3]).toBe("today 1");
  expect(shown[4]).toMatch(/^soon/);
  await expect(services.getByRole("listitem").filter({ hasText: "today 1" })).toContainText("Due today");
  // What cannot be shown is counted, and the same reason is given once.
  await expect(services.getByRole("button", { name: "2 more services are due or due soon" })).toBeVisible();
  await expect(services.getByText(/Last service date unknown/)).toHaveCount(1);
  expect(await historyStart(page)).toBeLessThan(900);

  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(() => historyStart(page)).toBeLessThan(2 * 844);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});

test("the full list has every service, once, and can be limited to one of two plans of the same name", async ({
  page,
  request,
}) => {
  test.setTimeout(90_000);
  const car = await garageCar(request, page);
  await car.plan("Yearly care", { overdue: 1, fine: 3 });
  const second = await car.plan("Yearly care", { review: 3, soon: 1 });
  await car.open();
  const services = servicesOf(page);
  await services.getByRole("button", { name: /^3 services · Last service date unknown/ }).click();
  const toggle = services.getByRole("button", { name: "Show fewer", exact: true });
  await expect(toggle).toBeFocused();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  const every = await namesOf(page);
  expect(every).toHaveLength(8);
  expect([...every].sort()).toEqual(
    ["fine 1", "fine 2", "fine 3", "overdue 1", "review 1", "review 2", "review 3", "soon 1"].sort()
  );
  await expect(services.getByText(/Last service date unknown/).locator("visible=true")).toHaveCount(1);

  const filter = services.getByRole("combobox", { name: "Filter plans" });
  const { plans } = await car.read();
  expect(await offered(filter)).toEqual(["", ...plans.map((plan: { id: string }) => plan.id)]);
  const labels = await offered(filter, "label");
  expect(new Set(labels).size).toBe(3);
  await choose(filter, second.id);
  await expect.poll(async () => (await namesOf(page)).sort()).toEqual(["review 1", "review 2", "review 3", "soon 1"]);
  // The whole plan is counted again in the short list.
  await toggle.click();
  await expect(services.getByTestId("service-summary")).toContainText("8 services in 2 plans");
  expect(await namesOf(page)).toEqual(["overdue 1", "soon 1"]);

  // A rule can be added to either.
  await addService(page, "Add rule");
  const target = page.getByRole("combobox", { name: "Plan for this rule" });
  const choices = await offered(target, "label");
  expect(choices).toHaveLength(2);
  expect(new Set(choices).size).toBe(2);
});

test("a service is snoozed in its own row", async ({ page, request }) => {
  const car = await garageCar(request, page);
  await car.plan("Factory plan", { overdue: 2, fine: 5 });
  await car.open();
  const services = servicesOf(page);
  const row = services.getByRole("listitem").filter({ hasText: "overdue 2" });
  await expect(services.getByRole("button", { name: "Snooze or skip" }).locator("visible=true")).toHaveCount(0);
  await row.locator("summary").click();
  await row.getByRole("button", { name: "Snooze or skip" }).click();
  const action = row.getByRole("combobox", { name: "What to do" });
  await expect(action).toBeFocused();
  await row.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(row.getByRole("button", { name: "Snooze or skip" })).toBeFocused();
  await row.getByRole("button", { name: "Snooze or skip" }).click();
  await row.getByLabel("Snooze until", { exact: true }).fill(car.day(20));
  await row.getByRole("button", { name: "Save", exact: true }).click();
  // It is not due any more, and is still in the full list.
  await expect(row).toHaveCount(0);
  await expect(services.getByRole("button", { name: "Show all 7" })).toBeFocused();
  await expect(services.getByTestId("service-summary")).toHaveText("7 services in 1 plan · 1 overdue");
  await services.getByRole("button", { name: "Show all 7" }).click();
  await expect(row).toContainText("Snoozed until");
  const { statuses } = await car.read();
  expect(statuses.filter((status: { decision?: unknown }) => status.decision)).toHaveLength(1);
});

// Beside services that all miss the same, the snoozed one moves to another group.
for (const others of [{ fine: 1 }, { review: 2 }])
  test(`the focus stays on a snoozed service of a small plan with ${Object.keys(others)[0]}`, async ({
    page,
    request,
  }) => {
    const car = await garageCar(request, page);
    await car.plan("Small plan", { overdue: 1, ...others });
    await car.open();
    const row = servicesOf(page).getByRole("listitem").filter({ hasText: "overdue 1" });
    await row.locator("summary").click();
    await row.getByRole("button", { name: "Snooze or skip" }).press("Enter");
    await row.getByLabel("Snooze until", { exact: true }).fill(car.day(20));
    const save = row.getByRole("button", { name: "Save", exact: true });
    await page.route("**/schedules/decisions", route => route.fulfill({ status: 500, json: { error: "failed" } }));
    await save.press("Enter");
    await expect(row.getByRole("alert")).toBeVisible();
    await expect(save).toBeFocused();
    await page.unroute("**/schedules/decisions");
    await save.press("Enter");
    await expect(row).toContainText("Snoozed until");
    await expect(row.getByRole("button", { name: "Snooze or skip" })).toBeFocused();
  });

test("an appointment counts only the services that are still booked", async ({ page, request }) => {
  const car = await garageCar(request, page);
  await car.plan("Factory plan", { fine: 5 });
  const { statuses } = await car.read();
  const targets = statuses.slice(0, 4).map((status: { occurrence: unknown }) => status.occurrence);
  const booking = { name: "Workshop", notes: "", scheduledDate: car.day(5) };
  const made = await car.post("/appointments", { ...booking, targets });
  await car.put(`/appointments/${made.id}`, {
    ...booking,
    targets: targets.slice(0, 1),
    expectedRevision: made.revision,
  });
  await car.open();
  const row = page.getByRole("listitem").filter({ hasText: "Workshop" });
  await row.getByText("1 service", { exact: true }).click();
  await expect(row.getByRole("listitem").locator("visible=true")).toHaveCount(4);
});

test("a snoozed service is followed down the full list", async ({ page, request }) => {
  test.setTimeout(90_000);
  const car = await garageCar(request, page);
  await car.plan("Factory plan", { overdue: 2, fine: 24 });
  await car.open();
  const services = servicesOf(page);
  await services.getByRole("button", { name: "Show all 26" }).click();
  const row = services.getByRole("listitem").filter({ hasText: "overdue 1" });
  await row.locator("summary").click();
  await row.getByRole("button", { name: "Snooze or skip" }).press("Enter");
  await row.getByLabel("Snooze until", { exact: true }).fill(car.day(20));
  await row.getByRole("button", { name: "Save", exact: true }).press("Enter");
  await expect(row).toContainText("Snoozed until");
  const again = row.getByRole("button", { name: "Snooze or skip" });
  await expect(again).toBeFocused();
  await expect(again).toBeInViewport({ ratio: 1 });
});

test("an open editor stays in reach of the short list and of the plan filter", async ({ page, request }) => {
  test.setTimeout(90_000);
  const car = await garageCar(request, page);
  const first = await car.plan("Factory plan", { overdue: 6, fine: 1 });
  const second = await car.plan("Winter care", { fine: 2 });
  await car.open();
  const services = servicesOf(page);
  const sixth = services.getByRole("button", { name: "1 more service is due or due soon" });
  await expect(sixth).toBeVisible();
  const known = await namesOf(page);
  await sixth.click();
  const last = (await namesOf(page)).find(name => name.startsWith("overdue") && !known.includes(name))!;
  const row = services.getByRole("listitem").filter({ hasText: last });
  await row.locator("summary").click();
  await row.getByRole("button", { name: "Snooze or skip" }).click();
  await row.getByLabel("Snooze until", { exact: true }).fill(car.day(20));

  // The filter keeps the editor, and with it the reason why nothing was saved.
  let answer = () => {};
  const asked = new Promise<void>(resolve => (answer = resolve));
  await page.route("**/schedules/decisions", async route => {
    await asked;
    await route.fulfill({ status: 500, json: { error: "failed" } });
  });
  await row.getByRole("button", { name: "Save", exact: true }).click();
  await choose(services.getByRole("combobox", { name: "Filter plans" }), second.id);
  await expect.poll(async () => (await namesOf(page)).sort()).toEqual(["fine 1", "fine 2", last]);
  answer();
  await expect(row.getByRole("alert")).toBeVisible();
  await expect(row.getByLabel("Snooze until", { exact: true })).toHaveValue(car.day(20));
  await choose(services.getByRole("combobox", { name: "Filter plans" }), first.id);
  await expect.poll(async () => (await namesOf(page)).length).toBe(7);

  // All six are in the short list then, so no more are announced until the editor closes.
  const toggle = services.getByRole("button", { name: "Show fewer", exact: true });
  await toggle.click();
  await expect.poll(async () => (await namesOf(page)).length).toBe(6);
  await expect(sixth).toHaveCount(0);
  await row.getByRole("button", { name: "Cancel", exact: true }).press("Enter");
  await expect(row).toHaveCount(0);
  await expect(sixth).toBeVisible();
  await expect(services.getByRole("button", { name: "Show all 9" })).toBeFocused();
});

test("a save that fails late names its own service", async ({ page, request }) => {
  const car = await garageCar(request, page);
  await car.plan("Factory plan", { overdue: 2 });
  await car.open();
  const services = servicesOf(page);
  const row = services.getByRole("listitem").filter({ hasText: "overdue 1" });
  const other = services.getByRole("listitem").filter({ hasText: "overdue 2" });
  let answer = () => {};
  const asked = new Promise<void>(resolve => (answer = resolve));
  await page.route("**/schedules/decisions", async route => {
    await asked;
    await route.fulfill({ status: 500, json: { error: "failed" } });
  });
  await other.locator("summary").click();
  await row.locator("summary").click();
  await row.getByRole("button", { name: "Snooze or skip" }).click();
  await row.getByLabel("Snooze until", { exact: true }).fill(car.day(20));
  await row.getByRole("button", { name: "Save", exact: true }).click();
  // The line stays open, so that the answer is seen.
  await row.locator("summary").click();
  await expect(row.getByLabel("Snooze until", { exact: true })).toBeVisible();
  // Another service cannot take the editor away, but a command of the menu can.
  await expect(other.getByRole("button", { name: "Snooze or skip" })).toBeDisabled();
  await addService(page, "Add rule");
  const setup = page.getByTestId("service-setup");
  await expect(setup.getByRole("combobox", { name: "Plan for this rule" })).toBeVisible();
  answer();
  await expect(page.getByRole("alert").filter({ hasText: /^overdue 1: / })).toBeVisible();
  await expect(setup.getByRole("alert")).toHaveCount(0);
  await other.getByRole("button", { name: "Snooze or skip" }).click();
  await expect(other.getByRole("alert")).toHaveCount(0);
});

test("a small plan is a plain list, and no plan says how to begin", async ({ page, request }) => {
  const car = await garageCar(request, page);
  await car.open();
  const upcoming = page.getByTestId("service-upcoming");
  await expect(upcoming.getByText("Add a rule to see service intervals and condition here.")).toBeVisible();
  await car.plan("Basics", { fine: 2, soon: 1 });
  for (let index = 1; index <= 5; index++)
    await car.post("/maintenance", {
      name: `Task ${index}`,
      scheduledDate: car.day(index),
      description: "",
      cost: "0",
    });
  await page.reload();
  const services = servicesOf(page);
  await expect.poll(() => namesOf(page)).toHaveLength(3);
  const [first, ...others] = await namesOf(page);
  expect([first, ...others.sort()]).toEqual(["soon 1", "fine 1", "fine 2"]);
  await expect(services.getByRole("button", { name: /^Show/ })).toHaveCount(0);
  await expect(services.getByTestId("service-summary")).toHaveCount(0);
  const tasks = upcoming.getByRole("heading", { name: /^Task / });
  await expect(tasks).toHaveCount(2);
  await upcoming.getByRole("button", { name: "Show 3 more tasks" }).click();
  await expect(tasks).toHaveCount(5);

  // The whole list is there already, so a second plan can be chosen at once.
  const filter = services.getByRole("combobox", { name: "Filter plans" });
  await expect(filter).toHaveCount(0);
  const second = await car.plan("Winter care", { fine: 1, overdue: 1 });
  await page.reload();
  await expect.poll(() => namesOf(page)).toHaveLength(5);
  await choose(filter, second.id);
  await expect.poll(async () => (await namesOf(page)).sort()).toEqual(["fine 1", "overdue 1"]);
});
