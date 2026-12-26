import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test("previews a service rule and shows a corrected interval in item and global Maintenance", async ({
  page,
  request,
}) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const email = `schedule-${crypto.randomUUID()}@example.com`;
  const password = "Schedule fixture password";
  expect(
    (await request.post("/api/v1/users/register", { data: { name: "Schedule Driver", email, password } })).status()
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
    await request.post("/api/v1/entities", { headers, data: { name: "Service range fixture", quantity: 1 } })
  ).json();
  const root = `/api/v1/entities/${item.id}`;
  const profile = await request.put(`${root}/vehicle`, {
    headers,
    data: { kind: "automobile", expectedRevision: 0, requestKey: "schedule-vehicle-profile" },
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
      priorKnown: true,
      requestKey: "schedule-odometer",
    },
  });
  expect(meterResponse.ok()).toBeTruthy();
  const meter = await meterResponse.json();
  const visit = await request.post(`${root}/visits`, {
    headers,
    data: {
      requestKey: "schedule-oil-change",
      title: "Oil change",
      date: "2025-12-01",
      payer: "current_owner",
      costKind: "unknown",
      reading: {
        meterId: meter.id,
        observation: { at: { date: "2025-12-01", order: 1 }, rawValue: "8000", unit: "mi" },
      },
      lines: [{ operationKey: "engine_oil.replace", operationRevision: 1 }],
    },
  });
  expect(visit.ok(), await visit.text()).toBeTruthy();
  const readingResponse = await request.post(`${root}/meters/${meter.id}/readings`, {
    headers,
    data: {
      requestKey: "schedule-reading",
      at: { date: "2025-12-20", order: 1 },
      rawValue: "12482",
      unit: "mi",
    },
  });
  expect(readingResponse.ok()).toBeTruthy();
  const reading = await readingResponse.json();

  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}/maintenance`);
  const panel = page.getByTestId("service-schedules");
  await panel.getByRole("button", { name: "Add plan" }).click();
  await panel.getByLabel("Name", { exact: true }).fill("Factory intervals");
  await panel.getByLabel("Plan type").selectOption("manufacturer");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("Factory intervals", { exact: true })).toBeVisible();
  await panel.getByRole("button", { name: "Add rule" }).click();
  await panel.getByLabel("Name", { exact: true }).fill("Oil service interval");
  await panel.getByLabel("Service operation").selectOption("engine_oil.replace");
  const interval = panel.getByRole("group", { name: "Recurring interval" });
  await interval.getByRole("spinbutton", { name: "Months", exact: true }).fill("12");
  await interval.getByLabel("Usage meter").selectOption(meter.id);
  await interval.getByRole("textbox", { name: "Threshold", exact: true }).fill("5000");
  await panel.getByLabel("Confirm this rule and its thresholds").check();
  await panel.getByRole("button", { name: "Preview rule" }).click();
  await expect(panel.getByText("518 mi", { exact: true })).toBeVisible();
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("Oil service interval", { exact: true }).first()).toBeVisible();
  await expect(panel.getByText("518 mi", { exact: true })).toBeVisible();

  const correction = await request.put(`${root}/meters/${meter.id}/readings/${reading.id}`, {
    headers,
    data: {
      requestKey: "schedule-reading-correction",
      expectedRevision: reading.revision,
      reason: "Checked the recorded reading",
      at: { date: "2025-12-20", order: 1 },
      rawValue: "12500",
      unit: "mi",
    },
  });
  expect(correction.ok(), await correction.text()).toBeTruthy();
  await page.reload();
  await expect(panel.getByText("500 mi", { exact: true })).toBeVisible();
  await page.goto(`/garage/${item.id}`);
  await expect(panel.getByText("500 mi", { exact: true })).toBeVisible();
  await page.goto("/maintenance");
  await expect(page.getByRole("heading", { name: "Upcoming service" })).toBeVisible();
  await expect(page.getByText("500 mi", { exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Service range fixture" })).toHaveAttribute(
    "href",
    `/item/${item.id}/maintenance`
  );
});
