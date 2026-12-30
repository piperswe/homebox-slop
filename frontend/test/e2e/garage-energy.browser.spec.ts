import { expect, test, type APIRequestContext } from "../playwright";
import { setSessionCookies } from "./session";
import { choose, offered } from "./form-controls";

test.use({ serviceWorkers: "block" });

async function createEnergyVehicle(request: APIRequestContext) {
  const email = `garage-energy-${crypto.randomUUID()}@example.com`;
  const password = "Garage energy browser fixture";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Energy Driver", email, password },
  });
  expect(registration.status()).toBe(204);
  const login = await request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  const session = await login.json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const settings = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true, timeZone: "America/Chicago" } },
  });
  expect(settings.ok()).toBeTruthy();
  const vehicle = await request.post("/api/v1/entities", { headers, data: { name: "Energy fixture", quantity: 1 } });
  expect(vehicle.ok()).toBeTruthy();
  const { id } = await vehicle.json();
  const api = `/api/v1/entities/${id}`;
  const profile = await request.put(api + "/vehicle", {
    headers,
    data: { kind: "automobile", requestKey: "energy-profile" },
  });
  expect(profile.ok()).toBeTruthy();
  return { session, headers, id, api };
}

test("records a fuel stop and filters separate energy streams on a narrow screen", async ({ page, request }) => {
  const { session, headers, id, api } = await createEnergyVehicle(request);
  const chargeSeed = await request.post(api + "/energy", {
    headers,
    data: {
      at: "2024-03-03T14:00:00Z",
      stream: "charging",
      energyType: "electricity",
      basis: "battery",
      quantity: "20.125",
      unit: "kWh",
      price: { amount: "4.50" },
      requestKey: "expense",
    },
  });
  expect(chargeSeed.ok()).toBeTruthy();
  const { id: seedId, revision, expense } = await chargeSeed.json();
  const released = await request.delete(
    api + `/energy/${seedId}?expectedRevision=${revision}&requestKey=release-expense`,
    { headers }
  );
  expect(released.status()).toBe(204);
  const expenseID = expense.id;

  await page.setViewportSize({ width: 360, height: 760 });
  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=usage`);
  const energy = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Fuel and charging", exact: true }) });
  await expect(page.getByRole("region", { name: "Usage log" })).toContainText("No readings or energy entries yet.");
  await energy.getByRole("button", { name: "Record fuel stop" }).press("Enter");
  // The clock shows this twice on the night that summer time ends.
  await energy.getByLabel(/Date and time/).fill("2023-11-05T01:30");
  await energy.getByRole("combobox", { name: "Choose the matching instant" }).click();
  await expect(page.getByRole("option")).toContainText([/Nov 5, 2023, 6:30 AM UTC/, /Nov 5, 2023, 7:30 AM UTC/]);
  await page.keyboard.press("Escape");
  await energy.getByLabel(/Date and time/).fill("2024-03-01T12:00");
  await energy.getByLabel("Quantity", { exact: true }).fill("4");
  await energy.getByLabel("Amount paid", { exact: false }).fill("0");
  await energy.getByLabel("Private station name (optional)").fill("Fixture station");
  await energy.getByRole("button", { name: "Save", exact: true }).click();
  // All shows one list of readings, stops and sessions. A filter shows the stops themselves.
  const log = page.getByRole("region", { name: "Usage log" });
  const show = page.getByRole("group", { name: "Usage", exact: true });
  await expect(log.getByText(/4 US gallons.*\$0\.00/)).toBeVisible();
  await expect(energy.getByText(/4 US gallons/)).toHaveCount(0);
  await show.getByRole("button", { name: "Fuel", exact: true }).click();
  await expect(energy.getByText(/4 US gallons.*\$0\.00/)).toBeVisible();
  await expect(energy.getByText("Fixture station")).toHaveCount(0);
  await energy.getByRole("button", { name: "Edit" }).click();
  await energy.getByLabel("Quantity", { exact: true }).fill("5");
  await energy.getByLabel("Show private station names").check();
  await expect(energy.getByText("Fixture station")).toBeVisible();
  const station = energy.getByLabel("Private station name (optional)");
  await expect(station).toHaveValue("Fixture station");
  await station.fill("Updated station");
  await energy.getByLabel("Show private station names").uncheck();
  await expect(energy.getByText("Fixture station")).toHaveCount(0);
  await expect(energy.getByLabel("Quantity", { exact: true })).toHaveValue("5");
  await energy.getByRole("button", { name: "Save", exact: true }).click();
  await expect(energy.getByText(/5 US gallons.*\$0\.00/)).toBeVisible();
  await energy.getByLabel("Show private station names").check();
  await expect(energy.getByText("Updated station")).toBeVisible();

  await show.getByRole("button", { name: "All", exact: true }).click();
  // The log hides the names at once, also when the list without them does not load.
  await expect(log.getByText("Updated station")).toBeVisible();
  await page.route("**/energy**", route => route.fulfill({ status: 500, json: { error: "failed" } }));
  await energy.getByLabel("Show private station names").uncheck();
  await expect(energy.getByRole("alert")).toBeVisible();
  await expect(log.getByText(/5 US gallons/)).toBeVisible();
  await expect(page.getByText("Updated station")).toHaveCount(0);
  await page.unroute("**/energy**");
  await energy.getByRole("button", { name: "Try again" }).click();
  await expect(energy.getByRole("alert")).toHaveCount(0);
  await energy.getByRole("button", { name: "Record charge session" }).click();
  await energy.getByLabel(/Date and time/).fill("2024-03-03T09:00");
  await energy.getByLabel("Quantity", { exact: true }).fill("20.125");
  await choose(energy.getByLabel("Energy measured at"), "battery");
  await choose(energy.getByRole("combobox", { name: "Expense", exact: true }), "existing");
  await choose(energy.getByRole("combobox", { name: "Matching expense" }), expenseID);
  await energy.getByRole("button", { name: "Save", exact: true }).click();
  await expect(log.getByText(/20\.125 kWh.*\$4\.50/)).toBeVisible();
  await choose(energy.getByRole("combobox", { name: "Type", exact: true }), "charging");
  await energy.getByLabel("From", { exact: true }).fill("2024-03-03");
  await energy.getByRole("button", { name: "Apply filters" }).press("Enter");
  await expect(energy.getByText(/20\.125 kWh/)).toBeVisible();
  await expect(energy.getByText(/5 US gallons/)).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await page.setViewportSize({ width: 1280, height: 800 });
  await choose(energy.getByRole("combobox", { name: "Efficiency units" }), "km");
  await expect(energy.getByText(/20\.125 kWh/)).toBeVisible();

  const history = await request.get(api + "/energy?stream=charging", { headers });
  expect(history.headers()["cache-control"]).toBe("private, no-store");
  expect((await history.json()).events[0].expense.id).toBe(expenseID);

  await page.context().setOffline(true);
  await expect(energy.getByText(/20\.125 kWh/)).toHaveCount(0);
  await expect(energy.getByRole("button", { name: "Record charge session" })).toHaveCount(0);
  await page.context().setOffline(false);
});

test("an energy edit stays open while a replacement odometer reading is recorded", async ({ page, request }) => {
  const { session, headers, id, api } = await createEnergyVehicle(request);
  const meter = await request.post(api + "/meters", {
    headers,
    data: {
      name: "Odometer",
      mode: "counter",
      dimension: "distance",
      displayUnit: "mi",
      primary: true,
      requestKey: "energy-meter",
    },
  });
  expect(meter.ok()).toBeTruthy();
  const { id: meterId } = await meter.json();
  const readingsPath = `${api}/meters/${meterId}/readings`;
  const receipt = await request.post(readingsPath, {
    headers,
    data: {
      at: { date: "2024-03-01", time: "12:00", order: 1 },
      rawValue: "1000",
      unit: "mi",
      requestKey: "energy-reading-original",
    },
  });
  expect(receipt.ok()).toBeTruthy();
  const { id: originalReading } = await receipt.json();
  const entry = await request.post(api + "/energy", {
    headers,
    data: {
      at: "2024-03-01T18:00:00Z",
      stream: "fuel",
      energyType: "gasoline",
      basis: "dispensed",
      quantity: "4",
      unit: "gal_us",
      readingId: originalReading,
      requestKey: "energy-reading-edit",
    },
  });
  expect(entry.ok()).toBeTruthy();
  const { id: eventId } = await entry.json();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=usage`);
  const energy = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Fuel and charging", exact: true }) });
  // The one list edits a stop in the same form.
  await page.getByRole("region", { name: "Usage log" }).getByRole("button", { name: "Edit" }).click();
  const reading = energy.getByRole("combobox", { name: "Distance reading from this stop or session" });
  await expect(reading).toHaveAttribute("data-value", originalReading);
  const timestamp = energy.getByLabel(/Date and time/);
  const quantity = energy.getByLabel("Quantity", { exact: true });
  await timestamp.fill("2024-03-01T13:00");
  await quantity.fill("5");
  await expect(reading).toHaveAttribute("data-value", "");
  expect(await offered(reading)).not.toContain(originalReading);

  const usage = page.getByRole("region", { name: "Usage" });
  await usage.getByRole("button", { name: "Record reading" }).click();
  await usage.getByLabel("Observation date", { exact: true }).fill("2024-03-01");
  await usage.getByLabel("Observation time (optional)", { exact: true }).fill("13:00");
  await usage.getByLabel("Order on that date", { exact: true }).fill("2");
  await usage.getByLabel("Value shown on the counter").fill("1010");
  const recorded = page.waitForResponse(
    response => response.request().method() === "POST" && new URL(response.url()).pathname === readingsPath
  );
  await usage.getByRole("button", { name: "Save", exact: true }).click();
  const readingResponse = await recorded;
  expect(readingResponse.ok()).toBeTruthy();
  const { id: laterReading } = await readingResponse.json();
  await expect.poll(async () => (await offered(reading, "label")).join("\n")).toContain("1010 mi");
  await expect(timestamp).toHaveValue("2024-03-01T13:00");
  await expect(quantity).toHaveValue("5");
  await choose(reading, laterReading);
  await expect(reading).toContainText("1010 mi");
  const saved = page.waitForResponse(
    response => response.request().method() === "PUT" && new URL(response.url()).pathname === `${api}/energy/${eventId}`
  );
  await energy.getByRole("button", { name: "Save", exact: true }).click();
  expect((await saved).ok()).toBeTruthy();
  await expect(timestamp).toHaveCount(0);

  const history = await request.get(api + "/energy?stream=fuel", { headers });
  expect((await history.json()).events[0]).toMatchObject({
    readingId: laterReading,
    localTime: "13:00",
    quantity: "5",
  });
});

test("loads more observations with the last applied filters", async ({ page, request }) => {
  const { session, headers, id, api } = await createEnergyVehicle(request);
  for (let day = 1; day <= 31; day++) {
    const at = new Date(Date.UTC(2024, 2, day, 18)).toISOString();
    const result = await request.post(api + "/energy", {
      headers,
      data: {
        at,
        stream: "fuel",
        energyType: "gasoline",
        basis: "dispensed",
        quantity: day === 1 ? "3" : "4",
        unit: "gal_us",
        ...(day === 1 && { station: "Station on the second page" }),
        requestKey: `energy-page-${day}`,
      },
    });
    expect(result.ok()).toBeTruthy();
  }

  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=usage`);
  const energy = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Fuel and charging", exact: true }) });
  await page
    .getByRole("group", { name: "Usage", exact: true })
    .getByRole("button", { name: "Fuel", exact: true })
    .click();
  await expect(energy.getByText(/4 US gallons/).first()).toBeVisible();
  await choose(energy.getByRole("combobox", { name: "Type", exact: true }), "charging");
  await energy.getByRole("button", { name: "Load more" }).click();
  await expect(energy.getByText(/3 US gallons/)).toBeVisible();
  await energy
    .getByRole("listitem")
    .filter({ hasText: /3 US gallons/ })
    .getByRole("button", { name: "Edit" })
    .click();
  await energy.getByLabel("Show private station names").check();
  await expect(energy.getByLabel("Private station name (optional)")).toHaveValue("Station on the second page");
  await energy.getByRole("button", { name: "Cancel", exact: true }).click();
  const from = energy.getByLabel("From", { exact: true });
  await from.fill("0024-03-01");
  await energy.getByRole("button", { name: "Apply filters" }).click();
  await expect(energy.getByText("Could not load the fuel and charging history.")).toBeVisible();
  await expect(energy.getByText(/4 US gallons/).first()).toBeVisible();
  await from.fill("2024-03-01");
  await energy.getByRole("button", { name: "Apply filters" }).click();
  await expect(energy.getByText("No stops or sessions in this period.")).toBeVisible();
});
