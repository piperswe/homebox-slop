import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test("item history shows who changed what", async ({ page }) => {
  const userName = "History Reader";
  const email = `item-history-${crypto.randomUUID()}@example.com`;
  const password = "Item history fixture password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: userName, email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());

  const created = await page.request.post("/api/v1/entities", { data: { name: "History Fixture", quantity: 1 } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();

  await page.goto(`/item/${id}/edit`);
  await page.getByRole("textbox", { name: /^Manufacturer/ }).fill("Northwind Tools");
  await page.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === `/item/${id}`);

  await page.getByRole("tab", { name: "History", exact: true }).click();
  await expect(page).toHaveURL(/tab=history/);
  const group = page.getByTestId("history-group").first();
  const row = group.getByTestId("history-row").first();
  await expect(row).toContainText("Manufacturer");
  await expect(row).toContainText("Northwind Tools");
  await expect(group.getByTestId("history-actor")).toHaveText(userName);
  await expect(group).toContainText("Web");

  // The item was made before it was edited, and that is the oldest entry.
  const groups = page.getByTestId("history-group");
  await expect(groups).toHaveCount(2);
  await expect(groups.last().getByTestId("history-row")).toContainText("Created");

  if (process.env.HISTORY_SCREENSHOTS) {
    await page.screenshot({ path: process.env.HISTORY_SCREENSHOTS + "/item-history.png", fullPage: true });
  }
});
