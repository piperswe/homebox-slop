import { addService, setupGarage } from "./garage-fixture";
import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";
import type {
  CaptureConfirmation,
  ServiceAppointmentPage,
  ServiceAppointmentView,
  ServiceScheduleSnapshot,
  ServiceVisit,
} from "../../lib/api/types/data-contracts";
import { choose, offered } from "./form-controls";

test.use({ serviceWorkers: "block" });

test("reviews an out-of-order Garage CSV and changes record kinds on a narrow screen", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const email = `capture-${crypto.randomUUID()}@example.com`;
  const password = "CSV fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "CSV Capture Driver", email, password },
  });
  expect(registration.status(), await registration.text()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const enabled = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(enabled.ok(), await enabled.text()).toBeTruthy();
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "CSV capture fixture", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const item = await created.json();
  const root = `/api/v1/entities/${item.id}`;
  const profile = await request.put(`${root}/vehicle`, {
    headers,
    data: { kind: "automobile", expectedRevision: 0, requestKey: "capture-browser-profile" },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const meterResponse = await request.post(`${root}/meters`, {
    headers,
    data: {
      name: "Odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      priorKnown: false,
      requestKey: "capture-browser-meter",
    },
  });
  expect(meterResponse.ok(), await meterResponse.text()).toBeTruthy();
  const meter = await meterResponse.json();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=service`);
  const servicePanel = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Service history", exact: true }) });
  await addService(page, "Log service visit");
  const serviceTitle = servicePanel.getByLabel("Title", { exact: true });
  await serviceTitle.fill("Unsaved inspection notes");
  await page.getByRole("tab", { name: "Usage", exact: true }).click();
  await page.getByRole("button", { name: "Record reading", exact: true }).click();
  const meterValue = page.getByLabel("Value shown on the counter", { exact: true });
  await meterValue.fill("8300");
  await page.getByRole("tab", { name: "More", exact: true }).click();
  await page.getByRole("button", { name: "Imports", exact: true }).click();
  await page.getByRole("button", { name: "Capture documents and mileage" }).click();
  const panel = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Capture documents and mileage" }) });
  await choose(panel.getByLabel("Capture type"), "csv");
  await panel.getByLabel("Add original file").setInputFiles({
    name: "mileage-history.csv",
    mimeType: "text/csv",
    buffer: Buffer.from(
      "kind,date,value,unit,title\nreading,2025-04-08,8000,mi,\nreading,2025-03-08,7800,km,\nreading,2025-02-08,7500,mi,\nreading,2025-01-18,7400,mi,\nhistory,2025-01-08,,,Meter record\n"
    ),
  });
  await panel.getByRole("button", { name: "Save original to item" }).click();
  await expect(panel.getByLabel("Original attachment")).not.toHaveAttribute("data-value", "");
  await panel.getByRole("button", { name: "Check the file" }).click();
  const review = panel.locator("form").filter({ has: page.getByRole("heading", { name: "Review draft" }) });
  await expect(review.getByText(/will be checked in observed order/).first()).toBeVisible();
  const inspection = await (await request.get(`${root}/meters/${meter.id}`, { headers })).json();
  expect(inspection.readings).toHaveLength(0);

  const confirm = review.getByRole("button", { name: "Confirm selected records" });
  await expect(confirm).toBeDisabled();
  // One next step: the draft, no longer the file.
  await expect(confirm).toHaveClass(/(^| )bg-primary( |$)/);
  await expect(panel.getByRole("button", { name: "Check the file" })).not.toHaveClass(/(^| )bg-primary( |$)/);
  await review.getByRole("checkbox", { name: "Import CSV line 2" }).check();
  await review.getByRole("checkbox", { name: "Import CSV line 3" }).check();
  await choose(review.getByRole("combobox", { name: "Unit", exact: true }).last(), "mi");
  const changeRow = async (line: number, kind: string) => {
    const choice = page.getByRole("checkbox", { name: `Import CSV line ${line}` });
    await choice.check();
    const row = review.locator("div").filter({ has: choice }).last();
    await choose(row.getByRole("combobox", { name: "Record to add" }), kind);
    return row;
  };
  const historical = await changeRow(5, "history");
  await historical.getByRole("textbox", { name: "Title", exact: true }).fill("Previous owner changed the oil");
  const counter = await changeRow(6, "reading");
  await counter.getByRole("textbox", { name: "Odometer value" }).fill("7200");
  await choose(counter.getByRole("combobox", { name: "Unit", exact: true }), "mi");
  await counter.getByRole("spinbutton").fill("1");

  const checked = review.getByRole("checkbox", {
    name: "I checked the original, selected item and corrected entries.",
  });
  await checked.focus();
  await page.keyboard.press("Space");
  await expect(checked).toBeChecked();
  const vehiclePath = `${root}/detail-context`;
  await page.route(
    url => url.pathname === vehiclePath,
    route => route.fulfill({ status: 503, json: { error: "Vehicle refresh unavailable" } })
  );
  const refresh = page.waitForResponse(response => new URL(response.url()).pathname === vehiclePath);
  await confirm.click();
  const failedRefresh = await refresh;
  expect(failedRefresh.status()).toBe(503);
  await failedRefresh.finished();
  const history = await (await request.get(`${root}/meters/${meter.id}`, { headers })).json();
  expect(history.readings).toHaveLength(3);
  expect(history.readings.map((reading: { rawValue: string }) => reading.rawValue).sort()).toEqual([
    "7200",
    "7800",
    "8000",
  ]);
  const service = await (await request.get(`${root}/service-history`, { headers })).json();
  expect(service.historical.map((event: { title: string }) => event.title)).toEqual(["Previous owner changed the oil"]);
  await expect(panel.getByRole("status").filter({ hasText: "Saved 4 reviewed record(s)." })).toBeVisible();
  await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
  await expect(serviceTitle).toHaveValue("Unsaved inspection notes");
  await page.getByRole("tab", { name: "Usage", exact: true }).click();
  await expect(meterValue).toHaveValue("8300");
});

test("shows the destination and requires consent before requesting an odometer draft", async ({ page, request }) => {
  const email = `capture-consent-${crypto.randomUUID()}@example.com`;
  const password = "Capture consent fixture password";
  expect(
    (
      await request.post("/api/v1/users/register", {
        data: { name: "Capture consent fixture", email, password },
      })
    ).status()
  ).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: group.name, currency: group.currency, garage: { enabled: true } },
      })
    ).ok()
  ).toBeTruthy();
  const item = await (
    await request.post("/api/v1/entities", {
      headers,
      data: { name: "Consent vehicle fixture", quantity: 1 },
    })
  ).json();
  const root = `/api/v1/entities/${item.id}`;
  expect(
    (
      await request.put(`${root}/vehicle`, {
        headers,
        data: { kind: "automobile", expectedRevision: 0, requestKey: "consent-profile" },
      })
    ).ok()
  ).toBeTruthy();
  const uploaded = await request.post(`${root}/attachments`, {
    headers,
    multipart: {
      name: "dashboard.png",
      type: "attachment",
      file: {
        name: "dashboard.png",
        mimeType: "image/png",
        buffer: Buffer.from(
          "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+rJwAAAABJRU5ErkJggg==",
          "base64"
        ),
      },
    },
  });
  expect(uploaded.ok(), await uploaded.text()).toBeTruthy();
  const original = (await uploaded.json()).attachments[0];
  const model = { provider: "cloudflare", model: "@cf/google/gemma-4-26b-a4b-it", vision: true };
  await page.route("**/api/v1/garage/capture", route =>
    route.fulfill({
      json: {
        invoice: [],
        odometer: [model],
        template: "kind,date,value,unit\n",
      },
    })
  );
  const selection = { attachmentId: original.id, model: model.model, task: "odometer", pages: [1] };
  await page.route(`**${root}/capture/preview`, route =>
    route.fulfill({
      json: {
        ...selection,
        provider: model.provider,
        sourceTitle: original.title,
        pageCount: 1,
        textPages: [],
        imagePages: [1],
        token: "fixture-preview",
      },
    })
  );
  let requests = 0;
  await page.route(`**${root}/capture`, route => {
    if (route.request().method() === "GET") return route.continue();
    requests++;
    expect(route.request().postDataJSON()).toEqual({
      ...selection,
      provider: model.provider,
      token: "fixture-preview",
      consent: true,
    });
    return route.fulfill({
      status: 201,
      json: {
        ...selection,
        provider: model.provider,
        id: "fixture-draft",
        fields: [{ kind: "odometer", value: "8295", page: 1, uncertain: true }],
        warnings: [],
        headers: [],
        csvRows: [],
        expiresAt: new Date().toISOString(),
      },
    });
  });

  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=imports`);
  await page.getByRole("button", { name: "Capture documents and mileage" }).click();
  await choose(page.getByRole("combobox", { name: "Original attachment", exact: true }), original.id);
  await page.getByRole("button", { name: "Preview destination" }).click();
  await expect(page.getByText(/Destination cloudflare/)).toBeVisible();
  await expect(page.getByText("Images of pages 1")).toBeVisible();
  const prepare = page.getByRole("button", { name: "Prepare review draft" });
  await expect(prepare).toBeDisabled();
  expect(requests).toBe(0);
  await page.getByRole("checkbox", { name: "I consent to send the selected content to this destination." }).check();
  await prepare.click();
  await expect(page.getByText(/8295.*uncertain/)).toBeVisible();
  expect(requests).toBe(1);
  await expect(page.getByRole("button", { name: "Confirm selected records" })).toBeDisabled();
});

test("finds and completes an older pending booking from invoice review", async ({ page, request }) => {
  test.setTimeout(90_000);
  const email = `capture-booking-${crypto.randomUUID()}@example.test`;
  const password = "Capture booking fixture password";
  expect(
    (
      await request.post("/api/v1/users/register", { data: { name: "Capture Booking Driver", email, password } })
    ).status()
  ).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const save = async <T>(method: "post" | "put", url: string, data: object): Promise<T> => {
    const response = await request[method](url, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  await save("put", "/api/v1/groups", {
    name: group.name,
    currency: group.currency,
    garage: { enabled: true, timeZone: "UTC" },
  });
  const item = await save<{ id: string }>("post", "/api/v1/entities", { name: "Booked capture vehicle", quantity: 1 });
  const root = `/api/v1/entities/${item.id}`;
  await save("put", `${root}/vehicle`, {
    kind: "automobile",
    expectedRevision: 0,
    requestKey: "capture-booking-profile",
  });
  const plan = await save<{ id: string }>("post", `${root}/schedules`, {
    name: "Inspection schedule",
    basis: "preventive",
    enabled: true,
    requestKey: "capture-booking-plan",
  });
  const roles = await Promise.all(
    ["front", "rear"].map(position =>
      save<{ id: string }>("post", `${root}/equipment-roles`, {
        name: `${position} inspection role`,
        component: "vehicle",
        position,
        requestKey: `capture-role-${position}`,
      })
    )
  );
  const inspections = [
    { name: "Older inspection" },
    { name: "Later inspection" },
    ...roles.map((role, index) => ({ name: `Role inspection ${index + 1}`, roleId: role.id })),
  ];
  for (const rule of inspections) {
    await save("post", `${root}/schedules/${plan.id}/rules`, {
      name: rule.name,
      target: {
        operation: "vehicle.inspect",
        effect: "inspection_recorded",
        roleId: "roleId" in rule ? rule.roleId : undefined,
      },
      operationRevision: 1,
      mode: "rolling",
      confirmed: true,
      baseline: { earliest: "2025-01-01", latest: "2025-01-01" },
      limits: [{ variant: "subsequent", months: 12 }],
      requestKey: `capture-rule-${rule.name}`,
    });
  }
  const schedule: ServiceScheduleSnapshot = await (await request.get(`${root}/schedules`, { headers })).json();
  const book = (name: string, ...ruleNames: string[]) =>
    save<ServiceAppointmentView>("post", `${root}/appointments`, {
      name,
      requestKey: `capture-appointment-${name}`,
      scheduledDate: "2025-08-01",
      targets: ruleNames.map(ruleName => schedule.statuses.find(status => status.ruleName === ruleName)?.occurrence),
    });
  const pending = await book("Older pending booking", "Older inspection", "Role inspection 1", "Role inspection 2");
  for (let i = 0; i < 31; i++) {
    const canceled = await book(`Newer canceled booking ${i}`, "Later inspection");
    const response = await request.post(`${root}/appointments/${canceled.id}/cancel`, {
      headers,
      data: { requestKey: `capture-cancel-${i}`, expectedRevision: canceled.revision },
    });
    expect(response.ok(), await response.text()).toBeTruthy();
  }
  const firstPage: ServiceAppointmentPage = await (await request.get(`${root}/appointments`, { headers })).json();
  expect(firstPage.items).toHaveLength(30);
  expect(firstPage.items.every(appointment => appointment.state === "cancelled")).toBeTruthy();
  expect(firstPage.nextCursor).toBeTruthy();

  // Use a synthetic extraction draft and real booking and service repositories.
  const draft = {
    id: crypto.randomUUID(),
    attachmentId: crypto.randomUUID(),
    task: "invoice",
    provider: "openrouter",
    model: "fixture/invoice",
    fields: [
      { kind: "date", value: "2025-08-01", page: 1, uncertain: false },
      { kind: "total", value: "125.00", page: 1, uncertain: false },
    ],
    pages: [1],
    headers: [],
    csvRows: [],
    warnings: [],
    expiresAt: "2099-01-01T00:00:00Z",
  };
  await page.route(`**${root}/capture`, route => route.fulfill({ json: [draft] }));
  await page.route(`**${root}/capture/${draft.id}`, route => route.fulfill({ json: draft }));
  await page.route(`**${root}/capture/${draft.id}/confirm`, async route => {
    const input = route.request().postDataJSON() as CaptureConfirmation;
    expect(input.reviewed).toBeTruthy();
    expect(input.decisions).toHaveLength(1);
    const appointment = input.decisions[0]?.appointment;
    if (!appointment) throw new Error("Expected a reviewed appointment completion");
    const { id, ...completion } = appointment;
    expect(id).toBe(pending.id);
    expect(completion.expectedRevision).toBe(pending.revision);
    expect(completion.performed.map(work => work.targetId)).toEqual(pending.targets.map(target => target.id));
    expect(completion.performed.map(work => work.lineIndex)).toEqual([0, 1, 2]);
    expect(completion.visit.lines.map(line => line.roleId ?? null)).toEqual([null, ...roles.map(role => role.id)]);
    expect(completion.visit.lines.map(line => line.amountMinor ?? null)).toEqual([12500, null, null]);
    expect(completion.visit.totalMinor).toBe(12500);
    const visit = await save<{ id: string }>("post", `${root}/appointments/${id}/complete`, completion);
    await route.fulfill({ json: { confirmationId: visit.id, count: 1 } });
  });
  let laterPages = 0;
  await page.route(
    url => url.pathname === `${root}/appointments` && url.searchParams.has("cursor"),
    route => {
      laterPages += 1;
      if (laterPages === 1) return route.fulfill({ status: 503, json: { error: "Booking page unavailable" } });
      return route.continue();
    }
  );

  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=imports`);
  const toggle = page.getByRole("button", { name: "Capture documents and mileage" });
  const panel = page.locator("section").filter({ has: toggle });
  await toggle.click();
  await expect(panel.getByRole("alert")).toHaveText("Booking page unavailable");
  await toggle.click();
  await toggle.click();
  await panel.getByRole("button", { name: /Invoice or service evidence/ }).click();
  const review = panel.locator("form").filter({ has: page.getByRole("heading", { name: "Review draft" }) });
  await choose(review.getByRole("combobox", { name: "Record to add" }), "appointment");
  const bookings = review.getByRole("combobox", { name: "Booked appointment" });
  await expect.poll(async () => (await offered(bookings)).length).toBe(2);
  await choose(bookings, pending.id);
  await review.getByRole("checkbox", { name: "Older inspection" }).check();
  await review.getByRole("checkbox", { name: "Role inspection 1" }).check();
  await review.getByRole("checkbox", { name: "Role inspection 2" }).check();
  await choose(review.getByRole("combobox", { name: "Operation suggestion", exact: true }), "vehicle.inspect");
  await review.getByRole("checkbox", { name: "Record the actual cost" }).check();
  const total = review.getByRole("textbox", { name: /^Total in / });
  await expect(total).toHaveValue("");
  await total.fill("125.00");
  await review.getByRole("textbox", { name: "Operation amount in collection currency" }).fill("125.00");
  await review.getByRole("checkbox", { name: "I checked the original, selected item and corrected entries." }).check();
  await review.getByRole("button", { name: "Confirm selected records" }).click();
  await expect(panel.getByRole("status").filter({ hasText: "Saved 1 reviewed record(s)." })).toBeVisible();
  const closed: ServiceAppointmentView = await (
    await request.get(`${root}/appointments/${pending.id}`, { headers })
  ).json();
  expect(closed.state).toBe("completed");
  expect(closed.visitId).toBeTruthy();
  expect(closed.targets.map(target => target.outcome)).toEqual(["performed", "performed", "performed"]);
  const visit: ServiceVisit = await (await request.get(`${root}/visits/${closed.visitId}`, { headers })).json();
  expect(visit.lines.map(line => line.roleId ?? null)).toEqual([null, ...roles.map(role => role.id)]);
  expect(visit.lines.map(line => line.amountMinor ?? null)).toEqual([12500, null, null]);
  expect(closed.targets.map(target => target.performedLineId)).toEqual(visit.lines.map(line => line.id));
});

test("reviews an indexed CSV with an original stored on another item", async ({ page, request }) => {
  const email = `capture-index-${crypto.randomUUID()}@example.test`;
  const password = "Indexed capture fixture password";
  expect(
    (
      await request.post("/api/v1/users/register", { data: { name: "Indexed Capture Driver", email, password } })
    ).status()
  ).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const enabled = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(enabled.ok(), await enabled.text()).toBeTruthy();
  const [vehicle, owner] = await Promise.all(
    ["Indexed capture vehicle", "Archive binder"].map(async name => {
      const response = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
      expect(response.ok(), await response.text()).toBeTruthy();
      return response.json();
    })
  );
  const root = `/api/v1/entities/${vehicle.id}`;
  const profile = await request.put(`${root}/vehicle`, {
    headers,
    data: { kind: "automobile", expectedRevision: 0, requestKey: "indexed-capture-profile" },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const upload = await request.post(`/api/v1/entities/${owner.id}/attachments`, {
    headers,
    multipart: {
      name: "previous-owner.csv",
      type: "attachment",
      file: {
        name: "previous-owner.csv",
        mimeType: "text/csv",
        buffer: Buffer.from(
          "kind,date,title\nhistory,2025-01-01,Original maintenance\nhistory,03/04/2026,Oil change\n"
        ),
      },
    },
  });
  expect(upload.ok(), await upload.text()).toBeTruthy();
  const original = (await upload.json()).attachments[0];
  const saved = await request.post(`${root}/garage-ownership/documents`, {
    headers,
    data: {
      attachmentId: original.id,
      category: "other",
      title: "Indexed maintenance.csv",
      requestKey: "index-source",
    },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${vehicle.id}?tab=imports`);
  const toggle = page.getByRole("button", { name: "Capture documents and mileage" });
  const panel = page.locator("section").filter({ has: toggle });
  await toggle.click();
  await choose(panel.getByLabel("Capture type"), "csv");
  await choose(panel.getByLabel("Original attachment"), { label: "Indexed maintenance.csv" });
  await panel.getByRole("button", { name: "Check the file" }).click();
  await expect(panel.getByRole("link", { name: "Open original" })).toHaveAttribute(
    "href",
    new RegExp(`/entities/${owner.id}/attachments/${original.id}.*garageEvidence=true`)
  );
  await expect(panel.getByText("Jan 1, 2025 · Original maintenance", { exact: true })).toBeVisible();
  await expect(panel.getByText("03/04/2026 · Oil change", { exact: true })).toBeVisible();
  await panel.getByRole("checkbox", { name: "Import CSV line 2" }).check();
  await panel.getByRole("checkbox", { name: "I checked the original, selected item and corrected entries." }).check();
  await panel.getByRole("button", { name: "Confirm selected records" }).click();
  await expect(panel.getByRole("status").filter({ hasText: "Saved 1 reviewed record(s)." })).toBeVisible();
  await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
  const service = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Service history", exact: true }) });
  await expect(service.getByText("Original maintenance", { exact: true })).toBeVisible();
  const index = await (await request.get(`${root}/garage-ownership/documents`, { headers })).json();
  expect(index.documents).toHaveLength(1);
  expect(index.documents[0].originalItemId).toBe(owner.id);
  expect(index.documents[0].links.map((link: { kind: string }) => link.kind)).toEqual(["historical_event"]);
});

test("A08 US26 US27 compares and rejects a similar invoice, links a distinct scan without spend", async ({
  page,
  request,
}) => {
  const { headers, session } = await setupGarage(request);
  const { id } = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Receipt test", quantity: 1 } })
  ).json();
  const root = "/api/v1/entities/" + id;
  const profile = await request.put(root + "/vehicle", {
    headers,
    data: { kind: "automobile", requestKey: "receipt-test" },
  });
  expect(profile.ok()).toBeTruthy();
  const draft = {
    id: crypto.randomUUID(),
    attachmentId: crypto.randomUUID(),
    task: "invoice",
    provider: "fixture",
    model: "fixture",
    fields: Object.entries({
      invoice: "1842",
      date: "2026-06-15",
      currency: "USD",
      total: "65.00",
      shop: "Original garage",
      subtotal: "1260.5",
    })
      .map(([kind, value]) => ({ kind, value, page: 1, uncertain: false }))
      .concat({ kind: "date", value: "03/04/2026", page: 1, uncertain: true }),
    headers: [],
    warnings: [],
    csvRows: [],
    pages: [1],
    expiresAt: "2099-01-01T00:00:00Z",
  };
  const candidate = {
    id: crypto.randomUUID(),
    revision: 2,
    provider: "Original garage",
    number: "1842",
    amount: 6500,
    exponent: 2,
    date: "2026-06-15",
    currency: "usd",
    linked: false,
  };
  const other = { ...candidate, id: crypto.randomUUID(), provider: "Different shop", amount: 5999 };
  await page.route("**" + root + "/capture", r => r.fulfill({ json: [draft] }));
  await page.route("**" + root + "/capture/" + draft.id, r => r.fulfill({ json: draft }));
  await page.route("**" + root + "/capture/" + draft.id + "/matches", r => {
    expect(r.request().postDataJSON()).toMatchObject({ number: "1842", provider: "Original garage" });
    return r.fulfill({ json: { total: 2, candidates: [candidate, other] } });
  });
  const writes: CaptureConfirmation[] = [];
  await page.route("**" + root + "/capture/" + draft.id + "/confirm", r => {
    writes.push(r.request().postDataJSON());
    if (writes.length === 1) {
      candidate.revision++;
      return r.fulfill({ status: 409, json: { error: "invoice matches changed" } });
    }
    if (writes.length === 2) return r.fulfill({ status: 503, json: { error: "Acknowledgement lost" } });
    return r.fulfill({ json: { confirmationId: crypto.randomUUID(), count: 0 } });
  });
  await setSessionCookies(page, session);
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto("/garage/" + id + "?tab=imports");
  await page.getByRole("button", { name: "Capture documents and mileage" }).click();
  await page.getByRole("button", { name: /Invoice or service evidence/ }).click();
  const matches = page.getByRole("region", { name: "Possible duplicate invoices" });
  await expect(matches.getByRole("article")).toHaveCount(2);
  await expect(matches.getByRole("article").last()).toContainText("$59.99");
  await expect(matches.getByRole("article").last()).toContainText("$65.00");
  await expect(matches.getByRole("article").last()).toContainText("Jun 15, 2026");
  const found = page.locator("dl", { has: page.getByText("$1,260.50", { exact: true }) });
  await expect(found).toContainText("Jun 15, 2026");
  // Which day this is depends on the reader, so it stays as it was read.
  await expect(found).toContainText("03/04/2026");
  await expect(matches.getByRole("article").last()).toContainText("Check difference");
  const reuse = matches.getByRole("button", { name: "Use existing invoice" }).first();
  await expect(reuse).toBeDisabled();
  await choose(page.getByRole("combobox", { name: "Record to add" }), "visit");
  await page.getByRole("textbox", { name: "Title", exact: true }).fill("Separate job");
  await choose(page.getByRole("combobox", { name: "Operation suggestion", exact: true }), "vehicle.inspect");
  await page.getByRole("checkbox", { name: /I checked the original/ }).check();
  const save = page.getByRole("button", { name: "Confirm selected records" });
  await expect(save).toBeDisabled();
  await matches.getByRole("checkbox", { name: /These invoices are different/ }).check();
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByText(/The matching invoices changed/)).toBeVisible();
  expect(writes[0]?.rejected).toEqual([
    { id: candidate.id, revision: 2 },
    { id: other.id, revision: 2 },
  ]);
  await expect(page.getByRole("combobox", { name: "Record to add" })).toHaveAttribute("data-value", "visit");
  await expect(matches.getByRole("checkbox", { name: /These invoices are different/ })).not.toBeChecked();
  await matches.getByRole("checkbox", { name: /These invoices are different/ }).uncheck();
  expect(writes).toHaveLength(1);
  await page.getByRole("checkbox", { name: /I checked the original/ }).check();
  await reuse.click();
  await expect(page.getByText("Acknowledgement lost")).toBeVisible();
  await reuse.click();
  await expect(page.getByText("Linked to the existing invoice. No new charges.")).toBeVisible();
  expect(writes).toHaveLength(3);
  expect(writes[1]).toEqual(writes[2]);
  expect(writes[2]).toMatchObject({
    reviewed: true,
    decisions: [],
    reuse: { visitId: candidate.id, revision: 3, attachmentId: draft.attachmentId },
  });
});
