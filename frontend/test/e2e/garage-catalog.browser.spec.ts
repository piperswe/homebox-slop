import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test("adopts an edited offline catalog interval and retains its published value", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const email = `catalog-${crypto.randomUUID()}@example.com`;
  const password = "Catalog fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Catalog Rider", email, password },
  });
  expect(registration.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const enable = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(enable.ok(), await enable.text()).toBeTruthy();
  const item = await (
    await request.post("/api/v1/entities", {
      headers,
      data: {
        name: "Catalog test bicycle",
        quantity: 1,
        manufacturer: "Velotric",
        modelNumber: "Fold 1",
      },
    })
  ).json();
  const base = `/api/v1/entities/${item.id}`;
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "bicycle",
      modelYear: 2024,
      market: "US",
      requestKey: "catalog-profile",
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
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}/maintenance`);
  const catalog = page.getByTestId("garage-catalog");
  await catalog.getByRole("button", { name: "Find recommendations" }).click();
  await expect(catalog.getByText("Recurring interval · 6 month", { exact: true })).toBeVisible();
  await catalog.getByRole("checkbox", { name: "Inspect bicycle drivetrain" }).check();
  await catalog.getByLabel("Verified starting date").fill("2026-01-01");
  await catalog.getByRole("checkbox", { name: "Edit this interval" }).check();
  await catalog.getByRole("spinbutton", { name: "Months", exact: true }).fill("8");
  await catalog.getByRole("button", { name: "Preview selected rules" }).click();
  const preview = catalog.getByTestId("catalog-preview");
  await expect(preview.getByText("8 Months", { exact: false })).toBeVisible();
  const before = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(before.plans).toEqual([]);
  await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("status")).toContainText("Selected recommendations were saved");
  const after = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(after.plans).toHaveLength(1);
  expect(after.plans[0].rules).toHaveLength(1);
  expect(after.plans[0].rules[0].limits[0]).toMatchObject({ months: 8, sourceMonths: 6 });
  expect(after.plans[0].rules[0].catalogSource.rule.operation).toBe("drivetrain.inspect");
});
