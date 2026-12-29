import { editServiceDetails } from "./garage-fixture";
import { expect, test, type APIRequestContext, type APIResponse, type Page } from "../playwright";
import { setSessionCookies } from "./session";
import type {
  CatalogAdoptionPreview,
  CatalogMatchResult,
  ServiceAppointmentView,
  ServiceHistoryPage,
  ServiceScheduleSnapshot,
} from "../../lib/api/types/data-contracts";
import { choose } from "./form-controls";

test.use({ serviceWorkers: "block" });

test("adopts the offline catalog and completes a combined visit from Maintenance on a phone", async ({
  baseURL,
  page,
  request,
}) => {
  test.setTimeout(90_000);
  page.setDefaultTimeout(12_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const origin = new URL(baseURL ?? "http://localhost:3000").origin;
  await page.route("**/*", route => {
    return new URL(route.request().url()).origin === origin ? route.continue() : route.abort();
  });
  const email = `appointment-${crypto.randomUUID()}@example.test`;
  const password = "Appointment fixture password";
  const registered = await request.post("/api/v1/users/register", {
    data: { name: "Appointment Driver", email, password },
  });
  expect(registered.status(), await registered.text()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const enabled = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true, timeZone: "UTC" } },
  });
  expect(enabled.ok(), await enabled.text()).toBeTruthy();
  const [car, motorcycle, bicycle] = await Promise.all([
    adoptVehicle(request, headers, {
      make: "BMW",
      model: "M3",
      profile: { kind: "automobile", modelYear: 2026, trim: "base", powertrain: "gasoline", drivetrain: "RWD" },
      answers: { transmission: "manual" },
      rules: 3,
      odometer: true,
    }),
    adoptVehicle(request, headers, {
      make: "Honda",
      model: "Rebel 500",
      profile: { kind: "motorcycle", modelYear: 2021 },
      answers: { modelCode: "CMX500", engine: "471 cc" },
      rules: 2,
      odometer: true,
    }),
    adoptVehicle(request, headers, {
      make: "Velotric",
      model: "Fold 1",
      profile: {
        kind: "bicycle",
        modelYear: 2024,
        capabilities: {
          identifierFormat: "frame",
          wheelLayout: "inline",
          propulsion: "electric_assist",
          finalDrive: "chain",
          suspension: "none",
          battery: "none",
          distanceUnit: "none",
          ridingHours: true,
          registration: false,
        },
      },
      answers: {},
      rules: 1,
      odometer: false,
    }),
  ]);
  expect(new Set([car.id, motorcycle.id, bicycle.id]).size).toBe(3);
  const root = `/api/v1/entities/${car.id}`;
  const oilSupply = await json<{ id: string }>(
    await request.post("/api/v1/entities", { headers, data: { name: "Workshop oil", quantity: 4 } })
  );
  const supplyQuantity = async () =>
    (await json<{ quantity: number }>(await request.get(`/api/v1/entities/${oilSupply.id}`, { headers }))).quantity;
  for (const ownerPlan of [
    { name: "Personal care", basis: "preventive", ruleName: "Condition inspection" },
    { name: "Track care", basis: "track", ruleName: "Track inspection" },
  ]) {
    const plan = await json<{ id: string }>(
      await request.post(`${root}/schedules`, {
        headers,
        data: {
          name: ownerPlan.name,
          basis: ownerPlan.basis,
          enabled: true,
          requestKey: `appointment-plan-${ownerPlan.basis}`,
        },
      })
    );
    const rule = await request.post(`${root}/schedules/${plan.id}/rules`, {
      headers,
      data: {
        name: ownerPlan.ruleName,
        target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
        operationRevision: 1,
        mode: "rolling",
        confirmed: true,
        baseline: { earliest: "2025-01-01", latest: "2025-01-01" },
        limits: [{ variant: "subsequent", months: 12 }],
        requestKey: `appointment-${ownerPlan.basis}`,
      },
    });
    expect(rule.ok(), await rule.text()).toBeTruthy();
  }
  const seeded = await json<ServiceScheduleSnapshot>(await request.get(`${root}/schedules`, { headers }));
  expect(seeded.plans.map(plan => plan.basis).sort()).toEqual(["manufacturer", "preventive", "track"]);

  await setSessionCookies(page, session);
  await page.goto(`/item/${car.id}/maintenance`);
  const appointments = page.getByTestId("service-appointments");
  await appointments.getByRole("button", { name: "Book service", exact: true }).click();
  await appointments.getByLabel("Title", { exact: true }).fill("Workshop booking");
  await appointments.getByRole("checkbox", { name: /Oil service/ }).check();
  await appointments.getByRole("checkbox", { name: /Condition inspection/ }).check();
  await appointments.getByRole("button", { name: /^Save/ }).click();
  await expect(appointments.getByText("Workshop booking", { exact: true })).toBeVisible();

  const list = await (await request.get(`${root}/appointments`, { headers })).json();
  const [booked] = list.items;
  expect(booked.targets).toHaveLength(2);
  const bookedRow = appointments.getByRole("listitem").filter({ hasText: "Workshop booking" });
  await expect(bookedRow.getByRole("button", { name: "Reschedule", exact: true })).toBeVisible();
  const recoveryReport = await json<{ id: string }>(
    await request.post(`${root}/schedules/conditions`, {
      headers,
      data: {
        signal: "brake_condition",
        date: seeded.today,
        verified: true,
        indicatedDue: true,
        requestKey: crypto.randomUUID(),
      },
    })
  );
  const scheduleRoute = (url: URL) => url.pathname === `${root}/schedules`;
  await page.route(scheduleRoute, async route => {
    const response = await route.fetch();
    const snapshot: ServiceScheduleSnapshot = await response.json();
    const limited = snapshot.conditions.some(report => report.id === recoveryReport.id);
    await route.fulfill({
      response,
      json: limited ? { ...snapshot, projectionLimited: true, statuses: [], upcoming: [] } : snapshot,
    });
  });
  await page.reload();
  await expect(page.getByText(/This item exceeds the schedule limit/)).toBeVisible();
  await expect(bookedRow.getByRole("button", { name: "Cancel appointment", exact: true })).toBeVisible();
  await expect(bookedRow.getByRole("button", { name: "Reschedule", exact: true })).toHaveCount(0);
  await expect(bookedRow.getByRole("link", { name: "Complete", exact: true })).toHaveCount(0);
  const report = page.getByRole("listitem").filter({ hasText: "brake_condition" });
  await report.getByRole("button", { name: "Delete", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete condition report" }).click();
  await expect(page.getByText(/This item exceeds the schedule limit/)).toHaveCount(0);
  await expect(bookedRow.getByRole("button", { name: "Reschedule", exact: true })).toBeVisible();
  await page.unroute(scheduleRoute);

  const editor = page.getByRole("form", { name: "Complete service appointment" });
  const complete = bookedRow.getByRole("link", { name: "Complete", exact: true });
  await page.goto(`/item/${car.id}/maintenance?appointment=${booked.id}&source=garage`);
  await expect(editor).toBeVisible();
  await editor.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(editor).toHaveCount(0);
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");

  await appointments.getByRole("button", { name: "Book service", exact: true }).click();
  const pendingDraft = appointments.getByLabel("Title", { exact: true });
  await pendingDraft.fill("Unsaved second booking");
  await complete.click();
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");
  const serviceTitle = editor.getByLabel("Title", { exact: true });
  await serviceTitle.fill("Unsaved completion");
  const refreshed = page.waitForResponse(response => new URL(response.url()).pathname === `${root}/appointments`);
  await pullToRefresh(page);
  await refreshed;
  await expect(serviceTitle).toHaveValue("Unsaved completion");
  await expect(pendingDraft).toHaveValue("Unsaved second booking");

  await editor.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(editor).toHaveCount(0);
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");
  await complete.click();
  await expect(editor).toBeVisible();
  await expect(serviceTitle).toHaveValue("Workshop booking");
  const visitEditor = page.getByRole("form", { name: "Service visit" });
  await page.getByRole("button", { name: "Log service visit", exact: true }).click();
  await expect(visitEditor).toBeVisible();
  await expect(editor).toHaveCount(0);
  await visitEditor.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");

  const appointmentRecord = (url: URL) => url.pathname === `${root}/appointments/${booked.id}`;
  const serviceHistory = (url: URL) => url.pathname === `${root}/service-history`;
  const nextHistorical = crypto.randomUUID();
  const history = await json<ServiceHistoryPage>(await request.get(`${root}/service-history`, { headers }));
  await page.route(serviceHistory, route => {
    const nextPage = new URL(route.request().url()).searchParams.has("historicalCursor");
    return route.fulfill({ json: { ...history, nextHistorical: nextPage ? null : nextHistorical } });
  });
  await pullToRefresh(page);
  const moreHistory = page
    .getByRole("heading", { name: "Service history", exact: true })
    .locator("..")
    .locator("..")
    .getByRole("button", { name: "Load more", exact: true });

  // Vehicle Service starts on Both. Scheduled must hide historical pagination.
  await expect(moreHistory).toBeVisible();
  await page.getByRole("button", { name: "Scheduled", exact: true }).click();

  await expect(moreHistory).toHaveCount(0);
  await page.route(appointmentRecord, route => route.fulfill({ status: 503, json: { error: "Test unavailable" } }));
  await complete.click();
  const appointmentError = page.getByRole("alert").filter({ hasText: "Could not load service appointments." });
  await expect(appointmentError).toBeVisible();
  await page.getByRole("button", { name: "Log service visit", exact: true }).click();
  const paginatedDraft = visitEditor.getByLabel("Title", { exact: true });
  await paginatedDraft.fill("Service draft with hidden history");
  await expect(moreHistory).toHaveCount(0);
  await expect(paginatedDraft).toHaveValue("Service draft with hidden history");
  await visitEditor.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");
  await page.unroute(serviceHistory);

  await complete.click();
  await expect(appointmentError).toBeVisible();
  await page.unroute(appointmentRecord);
  await pullToRefresh(page);
  await expect(editor).toBeVisible();

  const oil = editor
    .getByRole("group", { name: "Work performed" })
    .getByRole("listitem")
    .filter({ hasText: "Oil service" });
  await oil.getByRole("button", { name: "Add actual work", exact: true }).click();
  await editor.getByText("Parts and supplies", { exact: true }).click();
  await editor.getByRole("button", { name: "Use tracked supply", exact: true }).click();
  await editor.getByLabel("Search inventory", { exact: true }).fill("Workshop oil");
  await choose(editor.getByRole("combobox", { name: "Supply item", exact: true }), oilSupply.id);
  await editor.getByLabel("Quantity used", { exact: true }).fill("1.25");
  await oil.getByRole("button", { name: "Unlink booked work", exact: true }).click();
  await expect(oil.getByText("The operation stays on this service until you remove it.")).toBeVisible();
  await oil.getByRole("button", { name: "Add actual work", exact: true }).click();
  await expect(editor.getByLabel("Quantity used", { exact: true })).toHaveValue("1.25");
  const preview = page.waitForResponse(response =>
    response.url().endsWith(`/appointments/${booked.id}/complete/preview`)
  );
  await editor.getByRole("button", { name: "Preview effects", exact: true }).click();
  expect((await preview).status()).toBe(200);
  await expect(editor.getByRole("alert")).toHaveCount(0);
  const stillPending = await (await request.get(`${root}/appointments/${booked.id}`, { headers })).json();
  expect(stillPending.state).toBe("pending");
  expect(await supplyQuantity()).toBe(4);

  await editor.getByRole("button", { name: "Save service record", exact: true }).click();
  await expect(editor).toHaveCount(0);
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");
  await expect(bookedRow.getByText(/Completed/)).toBeVisible();
  await expect(bookedRow.getByRole("listitem").filter({ hasText: "Oil service" })).toContainText("Performed");
  await expect(bookedRow.getByRole("listitem").filter({ hasText: "Condition inspection" })).toContainText(
    "Unperformed"
  );
  await expect(bookedRow.getByRole("button", { name: "Reschedule", exact: true })).toHaveCount(0);
  await expect(bookedRow.getByRole("button", { name: "Cancel appointment", exact: true })).toHaveCount(0);
  await expect(bookedRow.getByRole("link", { name: "Complete", exact: true })).toHaveCount(0);
  await expect(pendingDraft).toHaveValue("Unsaved second booking");
  const closed = await (await request.get(`${root}/appointments/${booked.id}`, { headers })).json();
  expect(closed.entryId).toBe(booked.entryId);
  expect(closed.state).toBe("completed");
  expect(await supplyQuantity()).toBe(2.75);
  expect(closed.targets.find((target: { name: string }) => target.name === "Oil service").outcome).toBe("performed");
  expect(closed.targets.find((target: { name: string }) => target.name === "Condition inspection").outcome).toBe(
    "deferred"
  );
  const serviceDetails = bookedRow.getByRole("link", { name: "Service details", exact: true });
  await serviceDetails.click();
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");
  const readView = page.getByRole("dialog", { name: "Workshop booking" });
  await expect(readView).toBeVisible();
  await expect(readView.getByRole("textbox")).toHaveCount(0);
  await editServiceDetails(page);
  await expect(visitEditor.getByLabel("Title", { exact: true })).toHaveValue("Workshop booking");
  await visitEditor.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(readView).toBeVisible();
  await readView.getByRole("button", { name: "Close", exact: true }).click();
  await expect(page).toHaveURL(url => url.search === "?source=garage&tab=service");
  await serviceDetails.click();
  await expect(readView).toBeVisible();
  const schedules = await json<ServiceScheduleSnapshot>(await request.get(`${root}/schedules`, { headers }));
  const outstanding = schedules.statuses.find(status => status.ruleName === "Condition inspection");
  expect(outstanding?.state).toMatch(/due|overdue/);
  const occurrence = outstanding!.occurrence;
  for (const [path, name] of [
    [`/item/${car.id}/maintenance`, "Remote maintenance booking"],
    [`/garage/${car.id}?tab=service`, "Remote Garage booking"],
  ] as const) {
    await page.goto(path);
    await expect(appointments.getByText("Workshop booking", { exact: true })).toBeVisible();
    const changed = await json<ServiceAppointmentView>(
      await request.post(`${root}/appointments`, {
        headers,
        data: {
          name,
          scheduledDate: schedules.today,
          targets: [occurrence],
          requestKey: crypto.randomUUID(),
        },
      })
    );
    const externalBooking = appointments.getByText(name, { exact: true });
    await expect(externalBooking).toHaveCount(0);
    await pullToRefresh(page);
    await expect(externalBooking).toBeVisible();
    let bookingRevision = changed.revision;
    const pendingRow = appointments.getByRole("listitem").filter({ hasText: name });
    if (path === `/item/${car.id}/maintenance`) {
      await serviceDetails.click();
      await editServiceDetails(page);
      await expect(visitEditor).toBeVisible();
      await pendingRow.getByRole("link", { name: "Complete", exact: true }).click();
      await expect(page).toHaveURL(url => url.search === "?tab=service");
      await expect(editor.getByLabel("Title", { exact: true })).toHaveValue(name);
      await editor.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(page).toHaveURL(url => url.search === "?tab=service");
      await expect(editor).toHaveCount(0);
      await expect(visitEditor).toHaveCount(0);
    } else {
      await page.getByRole("button", { name: "Log service visit", exact: true }).click();
      const garageVisitTitle = visitEditor.getByLabel("Title", { exact: true });
      await garageVisitTitle.fill("Unsaved Garage service record");
      await pendingRow.getByRole("button", { name: "Reschedule", exact: true }).click();
      await appointments.getByLabel("Title", { exact: true }).fill("Rescheduled Garage booking");
      const refreshedVehicle = page.waitForResponse(
        response => new URL(response.url()).pathname === `${root}/detail-context`
      );
      await appointments.getByRole("button", { name: /^Save/ }).click();
      expect((await refreshedVehicle).ok()).toBeTruthy();
      await expect(appointments.getByText("Rescheduled Garage booking", { exact: true })).toBeVisible();
      await expect(garageVisitTitle).toHaveValue("Unsaved Garage service record");
      const rescheduled = await json<ServiceAppointmentView>(
        await request.get(`${root}/appointments/${changed.id}`, { headers })
      );
      bookingRevision = rescheduled.revision;
    }
    await json<ServiceAppointmentView>(
      await request.post(`${root}/appointments/${changed.id}/cancel`, {
        headers,
        data: { expectedRevision: bookingRevision, requestKey: crypto.randomUUID() },
      })
    );
  }

  const completedHistory = await json<ServiceHistoryPage>(await request.get(`${root}/service-history`, { headers }));
  await page.route(serviceHistory, route => route.fulfill({ json: { ...completedHistory, canWrite: false } }));
  await page.goto(`/item/${car.id}/maintenance?visit=${closed.visitId}`);
  const readOnlyVisit = page.getByRole("heading", { name: "Workshop booking", exact: true, level: 3 });
  await expect(readOnlyVisit).toBeVisible();
  await expect(readView.getByRole("button", { name: "Edit", exact: true })).toHaveCount(0);
  const refreshedAppointments = page.waitForResponse(
    response => new URL(response.url()).pathname === `${root}/appointments`
  );
  await pullToRefresh(page);
  expect((await refreshedAppointments).ok()).toBeTruthy();
  await expect(readOnlyVisit).toBeVisible();
  await page.unrouteAll({ behavior: "wait" });
});

async function pullToRefresh(page: Page) {
  await page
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
}

type VehicleFixture = {
  make: string;
  model: string;
  profile: { kind: string; modelYear: number } & Record<string, unknown>;
  answers: Record<string, string>;
  rules: number;
  odometer: boolean;
};

async function json<T>(response: APIResponse): Promise<T> {
  expect(response.ok(), await response.text()).toBeTruthy();
  return response.json();
}

async function adoptVehicle(request: APIRequestContext, headers: Record<string, string>, vehicle: VehicleFixture) {
  const item = await json<{ id: string }>(
    await request.post("/api/v1/entities", {
      headers,
      data: {
        name: `${vehicle.make} ${vehicle.model}`,
        manufacturer: vehicle.make,
        modelNumber: vehicle.model,
        quantity: 1,
      },
    })
  );
  const root = `/api/v1/entities/${item.id}`;
  const profile = await request.put(`${root}/vehicle`, {
    headers,
    data: { ...vehicle.profile, market: "US", requestKey: `release-profile-${vehicle.profile.kind}` },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  let meterId: string | undefined;
  if (vehicle.odometer) {
    const meter = await json<{ id: string }>(
      await request.post(`${root}/meters`, {
        headers,
        data: {
          name: "Odometer",
          dimension: "distance",
          mode: "counter",
          displayUnit: "mi",
          priorKnown: true,
          primary: true,
          requestKey: `release-meter-${vehicle.profile.kind}`,
        },
      })
    );
    meterId = meter.id;
    const reading = await request.post(`${root}/meters/${meterId}/readings`, {
      headers,
      data: {
        at: { date: "2025-12-25", order: 1 },
        rawValue: "1300",
        unit: "mi",
        requestKey: `release-reading-${vehicle.profile.kind}`,
      },
    });
    expect(reading.ok(), await reading.text()).toBeTruthy();
  }
  const match = { answers: vehicle.answers, duty: "normal" };
  const found = await json<CatalogMatchResult>(await request.post(`${root}/catalog/matches`, { headers, data: match }));
  expect(found.state).toBe("matched");
  expect(found.matches).toHaveLength(vehicle.rules);
  const data = {
    ...match,
    catalogHash: found.catalogHash,
    newPlanName: "Factory maintenance",
    requestKey: `release-adopt-${vehicle.profile.kind}`,
    selections: found.matches.map(({ rule }) => ({
      key: rule.key,
      name: rule.operation === "engine_oil.replace" ? "Oil service" : "",
      baseline: { earliest: "2025-01-01", latest: "2025-01-01" },
      baselinePhase: rule.mode === "once" ? "initial" : "",
      limits: meterId ? [{ variant: "subsequent", meterId, baselineLifetime: "0" }] : [],
    })),
  };
  const preview = await json<CatalogAdoptionPreview>(await request.post(`${root}/catalog/preview`, { headers, data }));
  const adopted = await request.post(`${root}/catalog/adopt`, {
    headers,
    data: { ...data, previewToken: preview.token },
  });
  expect(adopted.ok(), await adopted.text()).toBeTruthy();
  return item;
}
