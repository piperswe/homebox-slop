import { expect, test, type APIRequestContext } from "../playwright";
import { choose, offered } from "./form-controls";
import { addService, setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function garage(request: APIRequestContext) {
  const { session, headers } = await setupGarage(request, "UTC");
  const send = async (method: "post" | "put", path: string, data: object) => {
    const response = await request[method](`/api/v1/entities${path}`, {
      headers,
      data: { requestKey: crypto.randomUUID(), ...data },
    });
    expect(response.ok(), `${path}: ${await response.text()}`).toBeTruthy();
    return response.json();
  };
  const item = async (name: string, facts: object = {}) =>
    (await send("post", "", { name, quantity: 1, ...facts })).id as string;
  const vehicle = async (name: string, profile: object = {}, facts: object = {}) => {
    const id = await item(name, facts);
    await send("put", `/${id}/vehicle`, { kind: "automobile", expectedRevision: 0, ...profile });
    return id;
  };
  return { session, headers, send, item, vehicle };
}

test("the vehicles come first and adding one has a page of its own", async ({ page, request }) => {
  const { session, item, vehicle, send } = await garage(request);
  const car = await vehicle("Listed car", { modelYear: 2016 });
  const bike = await item("Plain bike");
  await send("post", `/${car}/ownership-costs/expenses`, {
    date: "2025-02-01",
    amountMinor: 12_500,
    category: "repair",
    kind: "expense",
    title: "Repair paid",
  });
  await setSessionCookies(page, session);
  await page.goto("/garage");

  const card = page.getByRole("link", { name: "Listed car" });
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await expect(card).toBeVisible();
  const top = async (of: typeof card) => (await of.boundingBox())!.y;
  expect(await top(costs)).toBeGreaterThan(await top(card));

  // The fields and the button of the search stand on one line and are as high.
  const boxes = await Promise.all(
    [
      page.getByLabel("Search name, make or model"),
      page.getByRole("combobox", { name: "Vehicle type" }),
      page.locator("form").getByRole("button", { name: "Search", exact: true }),
    ].map(async control => {
      const { y, height } = (await control.boundingBox())!;
      return [Math.round(y), Math.round(height)];
    })
  );
  expect(boxes[1]).toEqual(boxes[0]);
  expect(boxes[2]).toEqual(boxes[0]);

  await costs.getByRole("button", { name: "Show costs" }).click();
  const headline = costs.getByTestId("cost-headline");
  await expect(headline).toContainText("Spent so far");
  await expect(headline).toContainText("$125.00");
  await costs.getByText("Value and lifetime cost of all vehicles").click();
  await expect(costs.getByText(/^The lifetime cost of 1 vehicle is missing or partial/)).toBeVisible();
  await costs.getByLabel("Year", { exact: true }).fill("2024");
  await costs.getByRole("button", { name: "Apply filters" }).click();
  await expect(headline).toContainText("Spent in this selection");
  await expect(headline).not.toContainText("$125.00");

  await page.getByRole("button", { name: "Add vehicle" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Add vehicle" })).toBeVisible();
  await expect(page.getByRole("button", { name: "New vehicle" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("textbox", { name: "Name", exact: true })).toBeVisible();
  // Nothing has a vehicle tag, so the list is not empty but holds every item.
  await page.getByRole("button", { name: "Existing item" }).click();
  await expect(page.getByText(/None of the items you can add has a vehicle tag/)).toBeVisible();
  await expect(page.getByRole("link", { name: "Plain bike" })).toHaveAttribute(
    "href",
    `/item/${bike}/edit?setup=vehicle`
  );
  await expect(page.getByRole("link", { name: "Listed car" })).toHaveCount(0);

  await page.reload();
  await expect(page.getByRole("link", { name: "Plain bike" })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("heading", { level: 1, name: "Garage" })).toBeVisible();
  await expect(card).toBeVisible();
  await page.goForward();
  await page.getByRole("link", { name: "Back to Garage" }).click();
  await expect(page).toHaveURL(/\/garage$/);
  await expect(card).toBeVisible();
});

test("the choice of tagged items is there once an item has got a vehicle tag", async ({ page, request }) => {
  const { session, headers, item } = await garage(request);
  await item("Plain bike");
  await setSessionCookies(page, session);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/garage?add=existing");
  const none = page.getByText(/None of the items you can add has a vehicle tag/);
  await expect(none).toBeVisible();
  const tag = await request.post("/api/v1/tags", { headers, data: { name: "Vehicles", isVehicle: true } });
  expect(tag.ok(), await tag.text()).toBeTruthy();
  await item("Tagged car", { tagIds: [(await tag.json()).id] });
  await page
    .locator("main")
    .first()
    .evaluate(main => {
      for (const [type, y] of [
        ["touchstart", 300],
        ["touchmove", 530],
        ["touchend", 530],
      ] as const) {
        const event = new Event(type, { bubbles: true });
        Object.defineProperty(event, "touches", { value: [{ clientX: 195, clientY: y }] });
        main.dispatchEvent(event);
      }
    });
  await expect(page.getByRole("link", { name: "Tagged car" })).toBeVisible();
  await expect(none).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Plain bike" })).toHaveCount(0);
  await expect(page.getByRole("checkbox", { name: "Only items with a vehicle tag" })).toBeChecked();
});

test("a vehicle that is still being added does not call back who has left", async ({ page, request }) => {
  const { session, headers, send } = await garage(request);
  const types = await (await request.get("/api/v1/entity-types", { headers })).json();
  const place = types.find((type: { isLocation: boolean }) => type.isLocation).id;
  await send("post", "", { name: "Barn", quantity: 1, entityTypeId: place });
  await setSessionCookies(page, session);
  await page.goto("/garage");
  await page.getByRole("button", { name: "Add vehicle" }).click();
  const name = page.getByRole("textbox", { name: "Name", exact: true });
  let answer = () => {};
  const asked = new Promise<void>(resolve => (answer = resolve));
  await page.route("**/api/v1/entities", async route => {
    if (route.request().method() === "POST") await asked;
    await route.continue();
  });
  await name.fill("Slow truck");
  await page.getByRole("combobox", { name: "Parent location" }).click();
  await page.getByRole("option", { name: "Barn" }).click();
  await page.getByRole("button", { name: "Add and continue" }).click();
  await page.getByRole("link", { name: "Back to Garage" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Garage" })).toBeVisible();
  answer();
  await expect(page.getByText("“Slow truck” added to your items")).toBeVisible();
  await expect(page).toHaveURL(/\/garage$/);

  // The form is empty again, and leads on to the profile for who stays.
  await page.getByRole("button", { name: "Add vehicle" }).click();
  await expect(name).toHaveValue("");
  await name.fill("Second truck");
  await page.getByRole("button", { name: "Add and continue" }).click();
  await expect(page).toHaveURL(/\/item\/[^/]+\/edit/);
});

test("suggests the items with a vehicle tag first", async ({ page, request }) => {
  const { session, headers, item } = await garage(request);
  const tag = await request.post("/api/v1/tags", { headers, data: { name: "Vehicles", isVehicle: true } });
  expect(tag.ok(), await tag.text()).toBeTruthy();
  const { id: tagId } = await tag.json();
  const tagged = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Tagged van", quantity: 1, tagIds: [tagId] },
  });
  expect(tagged.ok()).toBeTruthy();
  await item("Garden hose");
  await setSessionCookies(page, session);
  await page.goto("/garage?add=existing");
  await expect(page.getByRole("link", { name: "Tagged van" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Garden hose" })).toHaveCount(0);
  await page.getByLabel("Search name, make or model").fill("hose");
  await page.locator("form").getByRole("button", { name: "Search", exact: true }).click();
  await expect(page.getByText("No items match.")).toBeVisible();
  await page.getByRole("button", { name: "Search all items" }).click();
  await expect(page.getByRole("link", { name: "Garden hose" })).toBeVisible();
  await expect(page.getByRole("checkbox", { name: "Only items with a vehicle tag" })).not.toBeChecked();
});

test("vehicle details read as words, and activity tells the amount", async ({ page, request }) => {
  const { session, headers, send, vehicle } = await garage(request);
  const car = await vehicle(
    "Wordy car",
    { modelYear: 2016, drivetrain: "awd" },
    { manufacturer: "Example", modelNumber: "Long Distance Touring Wagon" }
  );
  await send("post", `/${car}/energy`, {
    at: "2024-03-01T12:00:00Z",
    stream: "fuel",
    energyType: "gasoline",
    basis: "dispensed",
    quantity: "12.4",
    unit: "gal_us",
    price: { amount: "42.35" },
  });
  await setSessionCookies(page, session);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/item/${car}`);
  const overview = page.getByRole("tabpanel", { name: "Overview", exact: true });
  await expect(overview.getByText("AWD", { exact: true })).toBeVisible();
  expect((await (await request.get(`/api/v1/entities/${car}/vehicle`, { headers })).json()).profile.drivetrain).toBe(
    "awd"
  );
  // A dot that starts a line hangs outside the box, so none is seen at either end.
  const heading = overview.getByRole("heading", { level: 2 }).first();
  await expect(heading).toHaveText("2016 · Example · Long Distance Touring Wagon · Automobile");
  const dots = await heading.evaluate(node => {
    const box = node.firstElementChild!.getBoundingClientRect();
    const spans = [...node.querySelectorAll("span")].filter(span => span.textContent === " · ");
    return spans.map(span => ({ cut: span.getBoundingClientRect().right <= box.left + 1, last: !span.nextSibling }));
  });
  expect(dots).toHaveLength(3);
  expect(dots.some(dot => dot.cut)).toBe(true);
  expect(dots.every(dot => !dot.last)).toBe(true);

  await page.getByRole("tab", { name: "More", exact: true }).click();
  const activity = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Recent activity", exact: true }) });
  await expect(activity.getByText(/12\.4 US gallons.*\$42\.35/)).toBeVisible();
});

test("lists the most severe issue first and marks each with a word", async ({ page, request }) => {
  const { session, headers, send, vehicle } = await garage(request);
  const car = await vehicle("Noisy car");
  for (const [title, severity] of [
    ["Loose clip", "low"],
    ["Soft brakes", "critical"],
    ["Small leak", "moderate"],
    ["Wheel noise", "high"],
  ])
    await send("post", `/${car}/issues`, {
      title,
      severity,
      symptoms: "",
      firstDate: "2025-01-01",
      expectedRevision: 0,
    });
  await setSessionCookies(page, session);
  await page.goto(`/item/${car}?tab=issues`);
  const rows = page.getByRole("region", { name: "Issues and restoration" }).getByRole("listitem");
  await expect(rows).toHaveText([
    /Critical.*Soft brakes/,
    /High.*Wheel noise/,
    /Moderate.*Small leak/,
    /Low.*Loose clip/,
  ]);
  await expect(rows.first().locator("svg")).toBeVisible();

  // One that becomes critical while the list is read page by page is not left out.
  await page.route(`**/api/v1/entities/${car}/issues?*`, async route => {
    const url = new URL(route.request().url());
    url.searchParams.set("limit", "2");
    await route.continue({ url: url.toString() });
  });
  await page.reload();
  await expect(rows).toHaveCount(2);
  const { issues } = await (await request.get(`/api/v1/entities/${car}/issues`, { headers })).json();
  const clip = issues.find((issue: { title: string }) => issue.title === "Loose clip");
  await send("put", `/${car}/issues/${clip.id}`, {
    title: clip.title,
    severity: "critical",
    symptoms: "",
    firstDate: clip.firstDate,
    expectedRevision: clip.revision,
  });
  await page.getByRole("button", { name: "Load more" }).click();
  await expect(rows).toHaveCount(4);
  await expect(rows.filter({ hasText: /Critical.*Loose clip/ })).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Load more" })).toHaveCount(0);

  // The open issue says the same as its line in the list.
  await page.reload();
  await rows.getByRole("button", { name: "Loose clip" }).click();
  const open = page.getByRole("article").filter({ has: page.getByRole("heading", { name: "Loose clip" }) });
  await expect(open.getByText("Critical", { exact: true })).toBeVisible();
  const change = async (severity: string) => {
    const listed = await (await request.get(`/api/v1/entities/${car}/issues`, { headers })).json();
    await send("put", `/${car}/issues/${clip.id}`, {
      title: clip.title,
      severity,
      symptoms: "",
      firstDate: clip.firstDate,
      expectedRevision: listed.issues.find((issue: { id: string }) => issue.id === clip.id).revision,
    });
  };
  await change("low");
  await page.getByRole("button", { name: "Load more" }).click();
  await expect(rows.filter({ hasText: /Low.*Loose clip/ })).toHaveCount(1);
  await expect(open.getByText("Low", { exact: true })).toBeVisible();

  // What is being written stays, and the issue is read again once that is closed.
  await open.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("textbox", { name: "Title" }).fill("Clip I am writing about");
  await change("high");
  await page.getByRole("checkbox", { name: "Open issues only" }).click();
  await expect(page.getByRole("button", { name: "Load more" })).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Title" })).toHaveValue("Clip I am writing about");
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(open.getByText("High", { exact: true })).toBeVisible();

  // And the list is read again when the issue turns out to be newer.
  await expect(rows.first()).toContainText("Soft brakes");
  const brakes = issues.find((issue: { title: string }) => issue.title === "Soft brakes");
  const grade = (severity: string, expectedRevision: number) =>
    send("put", `/${car}/issues/${brakes.id}`, {
      title: brakes.title,
      severity,
      symptoms: "",
      firstDate: brakes.firstDate,
      expectedRevision,
    });
  for (let index = 1; index <= 30; index++)
    await send("post", `/${car}/issues/${brakes.id}/observations`, {
      date: "2025-02-01",
      source: "Road test",
      symptoms: `Sign ${index}`,
    });
  await grade("low", brakes.revision);
  await rows.getByRole("button", { name: "Soft brakes" }).click();
  await expect(page.getByRole("heading", { name: "Soft brakes" })).toBeVisible();
  await expect(rows.first()).not.toContainText("Soft brakes");
  // It is on a page now that was not read, and comes back when it is critical again.
  const brakesOpen = page.getByRole("article").filter({ has: page.getByRole("heading", { name: "Soft brakes" }) });
  await grade("critical", brakes.revision + 1);
  await brakesOpen.getByRole("button", { name: "Load more" }).click();
  await expect(brakesOpen.getByText("Critical", { exact: true })).toBeVisible();
  await expect(rows.first()).toHaveText(/Critical.*Soft brakes/);
  await grade("low", brakes.revision + 2);
  await rows.getByRole("button", { name: "Soft brakes" }).click();
  await expect(rows.first()).not.toContainText("Soft brakes");
  await page.getByRole("button", { name: "Load more" }).first().click();
  await expect(rows.filter({ hasText: /Low.*Soft brakes/ })).toHaveCount(1);
});

test("a restoration task can be linked to an issue that became critical meanwhile", async ({ page, request }) => {
  const { session, send, vehicle } = await garage(request);
  const car = await vehicle("Old project");
  const issue = (title: string, severity: string) => ({ title, severity, symptoms: "", firstDate: "2025-01-01" });
  for (const title of ["Rust", "Dents", "Cracks"])
    await send("post", `/${car}/issues`, { ...issue(title, "high"), expectedRevision: 0 });
  const clip = await send("post", `/${car}/issues`, { ...issue("Loose clip", "low"), expectedRevision: 0 });
  await page.route(`**/api/v1/entities/${car}/issues*`, async route => {
    const url = new URL(route.request().url());
    url.searchParams.set("limit", "2");
    await route.continue({ url: url.toString() });
  });
  await setSessionCookies(page, session);
  await page.goto(`/item/${car}?tab=issues`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await panel.getByRole("button", { name: "Restoration", exact: true }).click();
  await panel.getByRole("button", { name: "Add restoration project" }).click();
  await panel.getByLabel("Project name").fill("Body work");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await panel.getByRole("button", { name: "Add task" }).click();
  await panel.getByLabel("Task name").fill("Fix the clip");
  const linked = panel.getByRole("combobox", { name: "Linked issue" });
  await expect.poll(() => offered(linked, "label")).toHaveLength(3);
  await send("put", `/${car}/issues/${clip.id}`, { ...issue("Loose clip", "critical"), expectedRevision: 1 });
  await panel.getByRole("button", { name: "Load more" }).last().click();
  await expect.poll(() => offered(linked, "label")).toHaveLength(5);
  await choose(linked, clip.id);
  await expect(linked).toContainText("Loose clip");
  await expect(panel.getByLabel("Task name")).toHaveValue("Fix the clip");
});

test("keeps an approximate date while its precision is changed and changed back", async ({ page, request }) => {
  const { session, vehicle } = await garage(request);
  const car = await vehicle("Old car");
  await setSessionCookies(page, session);
  await page.goto(`/item/${car}?tab=service`);
  await addService(page, "Add historical evidence");
  const precision = page.getByRole("combobox", { name: "Date precision" });
  const date = page.getByLabel("Reported date");
  await choose(precision, "day");
  await date.fill("2024-05-03");
  await choose(precision, "month");
  await expect(date).toHaveValue("2024-05");
  await choose(precision, "year");
  await expect(date).toHaveValue("2024");
  await choose(precision, "day");
  await expect(date).toHaveValue("2024-05-03");
});

test("offers no setup that an item used as a supply cannot have", async ({ page, request }) => {
  const { session, item } = await garage(request);
  const oil = await item("Engine oil");
  let supplied = false;
  await page.route(`**/api/v1/entities/${oil}/detail-context`, async route => {
    const response = await route.fetch();
    const body = await response.json();
    await route.fulfill({
      response,
      json: supplied
        ? { ...body, suppliedParts: true, canCreateIssue: false, garage: { ...body.garage, canEnable: false } }
        : body,
    });
  });
  await setSessionCookies(page, session);
  const choices = async () => {
    await page.goto(`/item/${oil}`);
    await page.getByRole("button", { name: "More actions", exact: true }).click();
    await page.getByRole("menuitem", { name: "Set up this item as" }).click();
    return page.getByRole("dialog").getByRole("button");
  };
  await expect((await choices()).filter({ hasText: /^Service plans/ })).toHaveCount(1);
  supplied = true;
  const left = await choices();
  await expect(left.filter({ hasText: /^Ownership/ })).toHaveCount(1);
  for (const name of [/^Service plans/, /^Wheel or tire/, /^Meters, parts/, /^Vehicle/])
    await expect(left.filter({ hasText: name })).toHaveCount(0);
  // Nor does a link open a form that the server would refuse.
  for (const link of ["tab=equipment&section=wheels", "tab=equipment", "tab=maintenance&section=plans"]) {
    await page.goto(`/item/${oil}?${link}`);
    await expect(page.getByRole("tab", { name: "Overview" })).toBeVisible();
    if (link.includes("section")) await expect(page.getByText("This section or record is unavailable.")).toBeVisible();
    await expect(page.getByRole("button", { name: /^(Register|Add meter|Add plan)/ })).toHaveCount(0);
  }
});
