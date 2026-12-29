import { editServiceDetails } from "./garage-fixture";
import { expect, test } from "../playwright";
import type { InstallationReadingInput, TireSetsPage, VehicleDetail } from "../../lib/api/types/data-contracts";
import { setSessionCookies } from "./session";
import { choose } from "./form-controls";

test.use({ serviceWorkers: "block" });
test("changes a seasonal set and records pressure from the keyboard on a narrow screen", async ({ page, request }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const email = `wheel-${crypto.randomUUID()}@example.com`;
  const password = "Garage wheel browser fixture";
  expect(
    (await request.post("/api/v1/users/register", { data: { name: "Wheel fixture", email, password } })).status()
  ).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const collection = await (await request.get("/api/v1/groups", { headers })).json();
  const settings = await request.put("/api/v1/groups", {
    headers,
    data: { name: collection.name, currency: collection.currency, garage: { enabled: true } },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();

  async function create(name: string) {
    const item = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
    expect(item.ok(), await item.text()).toBeTruthy();
    return (await item.json()).id as string;
  }

  async function register(id: string, kind: string, specification: Record<string, unknown> = {}) {
    const response = await request.put(`/api/v1/entities/${id}/wheel-item`, {
      headers,
      data: { kind, requestKey: crypto.randomUUID(), ...specification },
    });
    expect(response.ok(), await response.text()).toBeTruthy();
  }

  async function mount(day: string, assignments: [string, string, string][], fitReading?: InstallationReadingInput) {
    const response = await request.post("/api/v1/garage/wheel-fitments", {
      headers,
      data: {
        requestKey: crypto.randomUUID(),
        confirmWarnings: true,
        changes: assignments.map(([partId, hostId, position]) => ({
          kind: "fit",
          partId,
          hostId,
          position,
          at: { date: day, order: 1 },
          fitReadings: fitReading ? [fitReading] : undefined,
        })),
      },
    });
    expect(response.ok(), await response.text()).toBeTruthy();
  }

  const car = await create("Wheel browser car");
  const winter = await create("Browser winter set");
  const summer = await create("Browser summer set");
  const rear = await create("Browser rear pair");
  const profile = await request.put(`/api/v1/entities/${car}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: crypto.randomUUID() },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const vehicle: VehicleDetail = await profile.json();
  const distanceUnit = vehicle.profile?.capabilities.distanceUnit === "mi" ? "mi" : "km";
  const meter = await request.post(`/api/v1/entities/${car}/meters`, {
    headers,
    data: {
      name: "Browser odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: distanceUnit,
      priorKnown: true,
      primary: true,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(meter.ok(), await meter.text()).toBeTruthy();
  const { id: meterId } = await meter.json();
  const alternate = await request.post(`/api/v1/entities/${car}/meters`, {
    headers,
    data: {
      name: "Alternate odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: distanceUnit,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(alternate.ok(), await alternate.text()).toBeTruthy();
  const { id: alternateId } = await alternate.json();
  async function recordOdometer(date: string, rawValue: string): Promise<InstallationReadingInput> {
    const reading = await request.post(`/api/v1/entities/${car}/meters/${meterId}/readings`, {
      headers,
      data: { at: { date, order: 1 }, rawValue, unit: distanceUnit, requestKey: crypto.randomUUID() },
    });
    expect(reading.ok(), await reading.text()).toBeTruthy();
    const { id: readingId } = await reading.json();
    return { meterId, readingId };
  }
  for (const set of [winter, summer]) {
    await register(set, "tire_set", { layout: "four", positions: ["front_left", "front_right"] });
  }
  await register(rear, "tire_set", { layout: "four", positions: ["rear_left", "rear_right"] });
  await mount(
    "2025-01-01",
    [
      [winter, car, ""],
      [rear, car, ""],
    ],
    await recordOdometer("2025-01-01", "1000")
  );
  await recordOdometer("2025-01-02", "1100");
  const earlier = await request.post(`/api/v1/entities/${car}/wheel-measurements`, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      at: { date: "2025-01-02", order: 1 },
      position: "front_right",
      kind: "pressure",
      basis: "cold",
      value: "34",
      unit: "psi",
    },
  });
  expect(earlier.ok(), await earlier.text()).toBeTruthy();
  const { roleId } = await earlier.json();
  const plan = await request.post(`/api/v1/entities/${car}/schedules`, {
    headers,
    data: { requestKey: crypto.randomUUID(), name: "Tire checks", basis: "preventive", enabled: true },
  });
  expect(plan.ok(), await plan.text()).toBeTruthy();
  const { id: planId } = await plan.json();
  const rule = await request.post(`/api/v1/entities/${car}/schedules/${planId}/rules`, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      name: "Pressure check",
      target: { roleId, operation: "tire.inspect", effect: "inspection_recorded" },
      operationRevision: 1,
      mode: "condition",
      confirmed: true,
      sourceName: "Browser fixture",
      conditionSignal: "cold_pressure",
      conditionComparison: "at_or_above",
      conditionThreshold: "35",
      conditionUnit: "psi",
    },
  });
  expect(rule.ok(), await rule.text()).toBeTruthy();
  await page.route(`**/api/v1/entities/${car}/tire-sets*`, async route => {
    const response = await route.fetch();
    const data: TireSetsPage = await response.json();
    // In this browser fixture incumbents occur outside the candidate page.
    await route.fulfill({ response, json: { ...data, tireSets: data.tireSets.filter(set => !set.mount) } });
  });

  await setSessionCookies(page, session);
  await page.goto(`/garage/${car}?tab=equipment`);
  const panel = page.getByRole("region", { name: "Wheels & tires", exact: true });
  const frontRight = panel.getByRole("button", { name: "Front right", exact: true });
  await frontRight.focus();
  await frontRight.press("Enter");
  await expect(frontRight).toHaveAttribute("aria-pressed", "true");
  await expect(panel.getByRole("table", { name: "Current wheel positions" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Swap front and rear" })).toHaveCount(0);

  await panel.getByRole("button", { name: "Record measurement" }).click();
  await expect(panel.getByRole("combobox", { name: "Position", exact: true })).toHaveAttribute(
    "data-value",
    "front_right"
  );
  const measurementKeys: string[] = [];
  const measureURL = `**/api/v1/entities/${car}/wheel-measurements`;
  await page.route(measureURL, async route => {
    if (route.request().method() !== "POST") return route.continue();
    measurementKeys.push(route.request().postDataJSON().requestKey);
    if (measurementKeys.length < 3) return route.fulfill({ status: 503, json: { error: "Fixture unavailable" } });
    await route.continue();
  });
  const observed = panel.getByLabel("Observed value", { exact: true });
  const saveMeasurement = panel.getByRole("button", { name: "Save", exact: true });
  await observed.fill("34.25");
  for (let attempt = 1; attempt <= 2; attempt++) {
    await saveMeasurement.press("Enter");
    await expect.poll(() => measurementKeys.length).toBe(attempt);
    await expect(saveMeasurement).toBeEnabled();
  }
  await observed.fill("35.25");
  await saveMeasurement.press("Enter");
  await expect(
    panel.getByRole("table", { name: "Pressure and tread observations" }).getByText(/35\.25 psi/)
  ).toBeVisible();
  expect(measurementKeys[0]).toBe(measurementKeys[1]);
  expect(measurementKeys[2]).not.toBe(measurementKeys[1]);
  await page.unroute(measureURL);
  await page.getByRole("tab", { name: "Service", exact: true }).click();
  await expect(page.getByTestId("service-schedules").getByText(/35\.25 psi cold/)).toBeVisible();

  await page.getByRole("tab", { name: "Equipment", exact: true }).click();
  const winterSet = panel.getByRole("listitem").filter({ has: page.getByRole("link", { name: "Browser winter set" }) });
  const winterDistance = winterSet.locator("details").filter({ hasText: "Mounted distance" });
  await winterDistance.getByText("Mounted distance", { exact: true }).click();
  await expect(winterDistance.getByText(`100 ${distanceUnit}`, { exact: true })).toBeVisible();
  await recordOdometer("2025-01-03", "1200");
  const externalMeasurement = await request.post(`/api/v1/entities/${car}/wheel-measurements`, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      at: { date: "2025-01-03", order: 1 },
      position: "front_left",
      kind: "pressure",
      basis: "cold",
      value: "31.75",
      unit: "psi",
    },
  });
  expect(externalMeasurement.ok(), await externalMeasurement.text()).toBeTruthy();
  const pullToRefresh = () =>
    page
      .locator("main")
      .first()
      .evaluate(main => {
        window.scrollTo({ top: 0, behavior: "instant" });
        for (const [type, y] of [
          ["touchstart", 300],
          ["touchmove", 500],
          ["touchend", 500],
        ] as const) {
          const event = new Event(type, { bubbles: true });
          Object.defineProperty(event, "touches", { value: [{ clientX: 195, clientY: y }] });
          main.dispatchEvent(event);
        }
      });
  await pullToRefresh();
  await expect(winterDistance.getByText(`200 ${distanceUnit}`, { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Usage", exact: true }).click();
  await expect(
    page.getByRole("region", { name: "Usage", exact: true }).getByText(`1,200 ${distanceUnit}`, { exact: true }).first()
  ).toBeVisible();
  const meterPicker = page.getByRole("region", { name: "Usage", exact: true }).getByRole("combobox", { name: "Meter" });
  const alternateHistoryPath = `/api/v1/entities/${car}/meters/${alternateId}`;
  const waitForAlternate = () =>
    page.waitForResponse(response => new URL(response.url()).pathname === alternateHistoryPath);
  await Promise.all([waitForAlternate(), choose(meterPicker, alternateId)]);
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
  await Promise.all([waitForAlternate(), pullToRefresh()]);
  await expect(meterPicker).toHaveAttribute("data-value", alternateId);

  await page.getByRole("tab", { name: "Equipment", exact: true }).click();
  await expect(
    panel.getByRole("table", { name: "Pressure and tread observations" }).getByText(/31\.75 psi/)
  ).toBeVisible();
  const nextSet = panel.getByRole("listitem").filter({ has: page.getByRole("link", { name: "Browser summer set" }) });
  await nextSet.getByRole("button", { name: "Mount or swap" }).click();
  await panel.getByLabel("Date", { exact: true }).fill("2025-06-01");
  await panel.getByLabel("Odometer (optional)", { exact: true }).fill("1600");
  await panel.getByRole("button", { name: "Preview fitment" }).click();
  await expect(panel.getByRole("heading", { name: "Review wheel fitment" })).toBeVisible();
  await panel.getByRole("checkbox", { name: "I reviewed the fitment and recorded changes." }).check();
  const installations = page.waitForResponse(
    response =>
      new URL(response.url()).pathname === `/api/v1/entities/${car}/installations` &&
      response.request().method() === "GET"
  );
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  expect((await installations).ok()).toBeTruthy();
  await expect(nextSet.getByText("Mounted on Wheel browser car")).toBeVisible();
  await expect(winterDistance.getByText(`600 ${distanceUnit}`, { exact: true })).toBeVisible();
  const rearPair = panel.getByRole("listitem").filter({ has: page.getByRole("link", { name: "Browser rear pair" }) });
  await expect(rearPair.getByText("Mounted on Wheel browser car")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  const serviceVisit = await request.post(`/api/v1/entities/${car}/visits`, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      title: "Linked tire inspection",
      payer: "current_owner",
      costKind: "unknown",
      date: "2025-01-02",
      lines: [{ operationKey: "tire.inspect", operationRevision: 1, roleId }],
    },
  });
  expect(serviceVisit.ok(), await serviceVisit.text()).toBeTruthy();
  const visit = await serviceVisit.json();
  const linkedMeasurement = await request.post(`/api/v1/entities/${car}/wheel-measurements`, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      at: { date: "2025-01-02", order: 2 },
      position: "front_right",
      kind: "pressure",
      basis: "cold",
      value: "33",
      unit: "psi",
      lineId: visit.lines[0].id,
    },
  });
  expect(linkedMeasurement.ok(), await linkedMeasurement.text()).toBeTruthy();
  await pullToRefresh();
  await panel.getByRole("link", { name: "Service visit", exact: true }).click();
  const service = page.getByRole("tabpanel", { name: "Service", exact: true });
  const title = service.getByLabel("Title", { exact: true });
  const detail = page.getByRole("dialog", { name: "Linked tire inspection" });
  await expect(detail).toBeVisible();
  await editServiceDetails(page);
  await expect(title).toHaveValue("Linked tire inspection");
  await expect(page).toHaveURL(url => url.search === "?tab=service");
  await title.fill("Unsaved linked inspection");
  await page.goBack();
  await expect(page.getByRole("tabpanel", { name: "Equipment" })).toBeVisible();
  await page.goForward();
  await expect(title).toBeVisible();
  await expect(title).toHaveValue("Unsaved linked inspection");

  await page.route(
    url => url.pathname === `/api/v1/entities/${car}/detail-context`,
    route => route.fulfill({ status: 503, json: {} }),
    { times: 1 }
  );
  await pullToRefresh();
  const retry = page.getByRole("alert").getByRole("button", { name: /retry|try again/i });
  await expect(retry).toBeVisible();
  await expect(title).toHaveValue("Unsaved linked inspection");
  await retry.click();
  await expect(retry).toBeHidden();
  await expect(title).toHaveValue("Unsaved linked inspection");
  await page.route(
    url => url.pathname === `/api/v1/entities/${car}/visits/${visit.id}`,
    route => route.fulfill({ status: 503, json: {} }),
    { times: 1 }
  );
  await page.goto(`/garage/${car}?visit=${visit.id}`);
  await expect(service.getByRole("alert")).toBeVisible();
  await expect(page).toHaveURL(url => url.searchParams.get("visit") === visit.id);
  await service.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(detail).toBeVisible();
  await page.route(
    url => url.pathname === "/api/v1/entities/" + car && url.searchParams.get("inventoryOnly") === "1",
    route => route.fulfill({ status: 503, json: {} }),
    { times: 1 }
  );
  await detail.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(detail.getByRole("alert")).toHaveText("Service records could not be loaded.");
  await detail.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(detail).toHaveCount(0);
  await expect(title).toHaveValue("Linked tire inspection");
  await expect(page).toHaveURL(url => url.search === "?tab=service");
  await page.getByRole("tab", { name: "Usage", exact: true }).click();
  await page.getByRole("tab", { name: "Service", exact: true }).click();
  await service.getByRole("button", { name: "Cancel", exact: true }).click();
  await detail.getByRole("button", { name: "Close", exact: true }).click();
  await expect(title).toHaveCount(0);
  await service.getByRole("button", { name: "Log service visit", exact: true }).click();
  await title.fill("Unsaved new inspection");
  await page.goBack();
  await expect(page.getByRole("tabpanel", { name: "Usage" })).toBeVisible();
  await page.goBack();
  await expect(title).toBeVisible();
  await expect(title).toHaveValue("Unsaved new inspection");

  await page.route(
    url => url.pathname === `/api/v1/entities/${car}/visits/${visit.id}`,
    route => route.fulfill({ status: 404 })
  );
  await page.getByRole("tab", { name: "Equipment", exact: true }).click();
  await panel.getByRole("link", { name: "Service visit", exact: true }).click();
  await expect(service.getByRole("alert")).toBeVisible();
  await expect(page).toHaveURL(url => url.search === "?tab=service");
  await service.getByRole("button", { name: "Log service visit", exact: true }).click();
  await title.fill("Draft after unavailable visit");
  await page.goBack();
  await expect(page.getByRole("tabpanel", { name: "Equipment" })).toBeVisible();
  await page.goForward();
  await expect(title).toBeVisible();
  await expect(title).toHaveValue("Draft after unavailable visit");

  await page.goto(`/garage/${car}?visit=${visit.id}`);
  await expect(service.getByRole("alert")).toBeVisible();
  await service.getByRole("button", { name: "Log service visit", exact: true }).click();
  await service.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page).toHaveURL(url => url.search === "?tab=service");
  await expect(service.getByRole("heading", { name: "Service history" })).toBeVisible();

  const wheelName = "Browser forged alloy wheel with a long manufacturer and model description";
  const tireName = "BrowserIndividualTireWithAnUninterruptedManufacturerModelAndSpecification".repeat(2);
  const wheel = await create(wheelName);
  const tire = await create(tireName);
  const tube = await create("Browser individual tube");
  await register(wheel, "wheel");
  await register(tire, "tire");
  await register(tube, "inner_tube");
  await mount("2025-07-01", [
    [wheel, summer, "front_right"],
    [tire, wheel, "mounted"],
    [tube, tire, "mounted"],
  ]);

  await page.goto(`/garage/${car}?tab=equipment`);
  const fitted = panel.getByRole("table", { name: "Current wheel positions" });
  await expect(fitted.getByRole("link", { name: wheelName })).toBeVisible();
  await expect(fitted.getByRole("link", { name: tireName })).toBeVisible();
  for (const width of [1280, 769, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await expect
      .poll(() =>
        fitted.evaluate(table => {
          const wrapper = table.parentElement!;
          const positionCells = table.querySelectorAll("thead th:first-child, tbody th");
          const positionLines = Array.from(positionCells, cell => {
            const text = document.createRange();
            text.selectNodeContents(cell);
            return new Set(Array.from(text.getClientRects(), rect => rect.top)).size;
          });
          return {
            tableFits: wrapper.scrollWidth <= wrapper.clientWidth,
            pageFits: document.documentElement.scrollWidth <= document.documentElement.clientWidth,
            positionsStayOnOneLine: positionLines.length > 0 && positionLines.every(lines => lines === 1),
          };
        })
      )
      .toEqual({
        tableFits: true,
        pageFits: true,
        positionsStayOnOneLine: true,
      });
  }

  for (const [host, component] of [
    [wheel, tireName],
    [tire, "Browser individual tube"],
  ]) {
    await page.goto(`/item/${host}?tab=equipment`);
    const station = panel.getByRole("table", { name: "Current wheel positions" });
    await expect(station.getByRole("link", { name: component })).toBeVisible();
    const records = panel.getByRole("table", { name: "Pressure and tread observations" });
    await panel.getByRole("button", { name: "Record measurement" }).click();
    await expect(panel.getByRole("combobox", { name: "Position", exact: true })).toHaveCount(0);
    await panel.getByLabel("Observed value", { exact: true }).fill("32.5");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(records.getByText(/32\.5 psi/)).toBeVisible();

    await station.getByRole("button", { name: "Dismount", exact: true }).click();
    await panel.getByRole("button", { name: "Preview fitment", exact: true }).click();
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(station.getByRole("link", { name: component })).toHaveCount(0);
    await panel.getByRole("button", { name: "Record measurement" }).click();
    await expect(panel.getByRole("combobox", { name: "Position", exact: true })).toHaveCount(0);
    await choose(panel.getByRole("combobox", { name: "Measurement", exact: true }), "tread_depth");
    await panel.getByLabel("Observed value", { exact: true }).fill("4.25");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(records.getByText(/4\.25 mm/)).toBeVisible();
    await page.reload();
    await expect(station.getByText("No fitment recorded")).toBeVisible();
    await expect(records.getByText(/32\.5 psi/)).toBeVisible();
    await expect(records.getByText(/4\.25 mm/)).toBeVisible();
  }
});
