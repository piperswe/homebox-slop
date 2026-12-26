import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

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
  await page.goto(`/garage/${item.id}`);
  await page.getByRole("button", { name: "Capture documents and mileage" }).click();
  const panel = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Capture documents and mileage" }) });
  await panel.getByLabel("Capture type").selectOption("csv");
  await panel.getByLabel("Add original file").setInputFiles({
    name: "mileage-history.csv",
    mimeType: "text/csv",
    buffer: Buffer.from(
      "kind,date,value,unit,title\nreading,2025-04-08,8000,mi,\nreading,2025-03-08,7800,km,\nreading,2025-02-08,7500,mi,\nreading,2025-01-18,7400,mi,\nhistory,2025-01-08,,,Meter record\n"
    ),
  });
  await panel.getByRole("button", { name: "Save original to item" }).click();
  await expect(panel.getByLabel("Original attachment")).not.toHaveValue("");
  await panel.getByRole("button", { name: "Dry-run CSV" }).click();
  const review = panel.locator("form").filter({ has: page.getByRole("heading", { name: "Review draft" }) });
  await expect(review.getByText(/will be checked in observed order/).first()).toBeVisible();
  const inspection = await (await request.get(`${root}/meters/${meter.id}`, { headers })).json();
  expect(inspection.readings).toHaveLength(0);

  const confirm = review.getByRole("button", { name: "Confirm selected records" });
  await expect(confirm).toBeDisabled();
  await review.getByRole("checkbox", { name: "Import CSV line 2" }).check();
  await review.getByRole("checkbox", { name: "Import CSV line 3" }).check();
  await review.getByRole("combobox", { name: "Unit", exact: true }).last().selectOption("mi");
  const changeRow = async (line: number, kind: string) => {
    const choice = page.getByRole("checkbox", { name: `Import CSV line ${line}` });
    await choice.check();
    const row = review.locator("div").filter({ has: choice }).last();
    await row.getByRole("combobox", { name: "Record to add" }).selectOption(kind);
    return row;
  };
  const historical = await changeRow(5, "history");
  await historical.getByRole("textbox", { name: "Title", exact: true }).fill("Previous owner changed the oil");
  const counter = await changeRow(6, "reading");
  await counter.getByRole("textbox", { name: "Odometer value" }).fill("7200");
  await counter.getByRole("combobox", { name: "Unit", exact: true }).selectOption("mi");
  await counter.getByRole("spinbutton").fill("1");

  const checked = review.getByRole("checkbox", {
    name: "I checked the original, selected item and corrected entries.",
  });
  await checked.focus();
  await page.keyboard.press("Space");
  await expect(checked).toBeChecked();
  await confirm.click();
  await expect(panel.getByRole("status").filter({ hasText: "Saved 4 reviewed record(s)." })).toBeVisible();
  const history = await (await request.get(`${root}/meters/${meter.id}`, { headers })).json();
  expect(history.readings).toHaveLength(3);
  expect(history.readings.map((reading: { rawValue: string }) => reading.rawValue).sort()).toEqual([
    "7200",
    "7800",
    "8000",
  ]);
  const service = await (await request.get(`${root}/service-history`, { headers })).json();
  expect(service.historical.map((event: { title: string }) => event.title)).toEqual(["Previous owner changed the oil"]);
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
  await page.goto(`/garage/${item.id}`);
  await page.getByRole("button", { name: "Capture documents and mileage" }).click();
  await page.getByRole("combobox", { name: "Original attachment", exact: true }).selectOption(original.id);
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
