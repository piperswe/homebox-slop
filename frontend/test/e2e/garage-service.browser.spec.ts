import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test("logs a detailed visit on a phone and opens the same visit from Maintenance", async ({ page, request }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 360, height: 740 });
  const email = `garage-service-${crypto.randomUUID()}@example.com`;
  const password = "Garage service browser fixture";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Garage service fixture", email, password },
  });
  expect(registration.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const collection = await (await request.get("/api/v1/groups", { headers })).json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: collection.name, currency: collection.currency, garage: { enabled: true } },
      })
    ).ok()
  ).toBeTruthy();
  const item = await (
    await request.post("/api/v1/entities", {
      headers,
      data: { name: "Service fixture vehicle", quantity: 1, tagIds: [] },
    })
  ).json();
  expect(
    (
      await request.put(`/api/v1/entities/${item.id}/vehicle`, {
        headers,
        data: { kind: "automobile", requestKey: "service-fixture-profile" },
      })
    ).ok()
  ).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}`);
  await page.getByRole("button", { name: "Log service visit" }).click();
  await page.getByLabel("Title", { exact: true }).fill("Oil service fixture");
  await page.getByRole("button", { name: "Detailed mode" }).press("Enter");
  await page.getByRole("button", { name: "Add operation" }).click();
  await page.getByRole("combobox", { name: "Operation", exact: true }).selectOption("engine_oil.replace");
  await expect(page.getByText("fluid exchanged", { exact: true })).toBeVisible();
  const preview = page.waitForResponse(response => response.url().endsWith("/visits/preview"));
  await page.getByRole("button", { name: "Preview effects" }).click();
  expect((await preview).ok()).toBeTruthy();
  await page.getByRole("button", { name: "Save service record" }).click();
  await expect(page.getByText("Oil service fixture", { exact: true }).first()).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();

  await page.goto(`/item/${item.id}/maintenance`);
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  await expect(page.getByText("Oil service fixture", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Service details" }).click();
  await expect(page.getByLabel("Title", { exact: true })).toHaveValue("Oil service fixture");

  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto("/maintenance");
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  await page.getByRole("link", { name: "Service details" }).click();
  await expect(page.getByLabel("Title", { exact: true })).toHaveValue("Oil service fixture");
});
