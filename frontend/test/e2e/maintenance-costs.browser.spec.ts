import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test("keeps maintenance estimates out of spend even after completing the work", async ({ page, request }) => {
  const email = `maintenance-cost-${crypto.randomUUID()}@example.test`;
  const password = "Maintenance cost fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Maintenance cost fixture", email, password },
  });
  expect(registration.status()).toBe(204);
  const login = await request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  const session = await login.json();
  const headers = { Authorization: session.token };
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Maintenance cost fixture item", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
  const item = await created.json();
  const log = `/api/v1/entities/${item.id}/maintenance`;
  const estimate = await request.post(log, {
    headers,
    data: { name: "Planned replacement", scheduledDate: "2026-02-08", estimatedCost: 50, cost: "0" },
  });
  expect(estimate.ok(), await estimate.text()).toBeTruthy();
  const plan = await estimate.json();
  const paid = await request.post(log, {
    headers,
    data: { name: "Paid inspection", completedDate: "2026-02-09", actualCost: 75, cost: "0" },
  });
  expect(paid.ok(), await paid.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}/maintenance`);
  await page.getByRole("button", { name: "Both", exact: true }).click();
  const total = page.getByText("Total Cost", { exact: true }).locator("../..");
  const card = page.getByTestId(`maintenance-entry-${plan.id}`);
  await expect(total).toContainText("75");
  await expect(card.getByText(/Estimated cost.*50/)).toBeVisible();
  const completed = page.waitForResponse(
    result =>
      result.request().method() === "POST" &&
      new URL(result.url()).pathname.endsWith(`/maintenance/${plan.id}/complete`)
  );
  await card.getByRole("button", { name: "Complete", exact: true }).click();
  expect((await completed).ok()).toBeTruthy();
  expect((await completed).request().postDataJSON()).toEqual({ completedDate: expect.any(String) });
  await expect(card.getByRole("button", { name: "Complete", exact: true })).toHaveCount(0);
  await expect(card.getByText(/Estimated cost.*50/)).toBeVisible();
  await expect(total).toContainText("75");

  await card.getByRole("button", { name: "Edit", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Edit Entry" });
  await expect(dialog.getByLabel("Estimated cost")).toHaveValue("50");
  await expect(dialog.getByLabel("Actual cost")).toHaveValue("");
  await dialog.getByLabel("Actual cost").fill("0");
  const updated = page.waitForResponse(
    result => result.request().method() === "PUT" && result.url().endsWith(`/maintenance/${plan.id}`)
  );
  await dialog.getByRole("button", { name: "Update", exact: true }).click();
  const response = await updated;
  expect(response.ok(), await response.text()).toBeTruthy();
  expect(response.request().postDataJSON()).toMatchObject({ actualCost: 0 });
  expect(response.request().postDataJSON()).not.toHaveProperty("estimatedCost");
  await expect(card.getByText(/Actual cost.*0/)).toBeVisible();
  await expect(total).toContainText("75");
});
