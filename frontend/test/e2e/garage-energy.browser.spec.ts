import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test("records a fuel stop and filters separate energy streams on a narrow screen", async ({ page, request }) => {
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
  await page.goto(`/garage/${id}`);
  const energy = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Fuel and charging", exact: true }) });
  await expect(energy.getByText("No stops or sessions in this period.")).toBeVisible();
  await energy.getByRole("button", { name: "Record fuel stop" }).press("Enter");
  await energy.getByLabel(/Date and time/).fill("2024-03-01T12:00");
  await energy.getByLabel("Quantity", { exact: true }).fill("4");
  await energy.getByLabel("Amount paid", { exact: false }).fill("0");
  await energy.getByLabel("Private station name (optional)").fill("Fixture station");
  await energy.getByRole("button", { name: "Save", exact: true }).click();
  await expect(energy.getByText(/4 US gallons.*0\.00 USD/)).toBeVisible();
  await expect(energy.getByText("Fixture station")).toHaveCount(0);
  await energy.getByLabel("Show private station names").check();
  await expect(energy.getByText("Fixture station")).toBeVisible();

  await energy.getByRole("button", { name: "Record charge session" }).click();
  await energy.getByLabel(/Date and time/).fill("2024-03-03T09:00");
  await energy.getByLabel("Quantity", { exact: true }).fill("20.125");
  await energy.getByLabel("Energy measured at").selectOption("battery");
  await energy.getByRole("combobox", { name: "Expense", exact: true }).selectOption("existing");
  await energy.getByRole("combobox", { name: "Matching expense" }).selectOption(expenseID);
  await energy.getByRole("button", { name: "Save", exact: true }).click();
  await expect(energy.getByText(/20\.125 kWh.*4\.50 USD/)).toBeVisible();
  await energy.getByRole("combobox", { name: "Energy stream", exact: true }).selectOption("charging");
  await energy.getByLabel("From", { exact: true }).fill("2024-03-03");
  await energy.getByRole("button", { name: "Apply period" }).press("Enter");
  await expect(energy.getByText(/20\.125 kWh/)).toBeVisible();
  await expect(energy.getByText(/4 US gallons/)).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await page.setViewportSize({ width: 1280, height: 800 });
  await energy.getByRole("combobox", { name: "Efficiency units" }).selectOption("km");
  await expect(energy.getByText(/20\.125 kWh/)).toBeVisible();

  const history = await request.get(api + "/energy?stream=charging", { headers });
  expect(history.headers()["cache-control"]).toBe("private, no-store");
  expect((await history.json()).events[0].expense.id).toBe(expenseID);

  await page.context().setOffline(true);
  await expect(energy.getByText(/20\.125 kWh/)).toHaveCount(0);
  await expect(energy.getByRole("button", { name: "Record charge session" })).toHaveCount(0);
  await page.context().setOffline(false);
});
