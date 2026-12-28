import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
async function fixture(page: Page) {
  const email = `location-selector-${randomUUID()}@example.test`;
  const password = "Synthetic selector regression password";
  const registration = await page.request.post("/api/v1/users/register", {
    data: { name: "Synthetic location selector", email, password, token: "" },
  });
  expect(registration.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  const types = await page.request.get("/api/v1/entity-types");
  expect(types.ok()).toBeTruthy();
  const entityTypes = await types.json();
  const locationType = (entityTypes.items ?? entityTypes).find((type: { isLocation: boolean }) => type.isLocation).id;
  const create = async (name: string, parentId?: string) => {
    const result = await page.request.post("/api/v1/entities", {
      data: { name, description: `${name} synthetic summary`, quantity: 1, entityTypeId: locationType, parentId },
    });
    expect(result.ok()).toBeTruthy();
    return (await result.json()).id as string;
  };
  const alpha = await create("Alpha fixture");
  const beta = await create("Beta fixture");
  const child = await create("Child fixture", beta);
  return { alpha, beta, child };
}

test("template location picker honors its label, blank search, and selected option keyboard state", async ({
  page,
}) => {
  await fixture(page);
  await page.goto("/templates");
  await page.getByRole("button", { name: "Create Template", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Create Template" });
  const trigger = dialog.getByRole("combobox", { name: "Default Location", exact: true });
  await expect(trigger).toContainText("Select a Location");
  await expect(dialog.getByRole("button", { name: "Clear Location Selection" })).toHaveCount(0);
  await trigger.click();
  const search = page.getByPlaceholder("Search Locations");
  const alpha = page.getByRole("option", { name: "Alpha fixture", exact: true });
  const beta = page.getByRole("option", { name: "Beta fixture", exact: true });
  await expect(alpha).toBeVisible();
  await expect(beta).toBeVisible();
  await search.fill(" ");
  await expect(alpha).toBeVisible();
  await expect(beta).toBeVisible();
  await search.fill("# ");
  await expect(alpha).toBeVisible();
  await expect(beta).toBeVisible();
  await beta.click();
  await expect(trigger).toContainText("Beta fixture");
  await trigger.click();
  await expect(beta).toHaveAttribute("aria-selected", "true");
  await expect(beta).toHaveAttribute("data-highlighted", "");
  await search.press("Enter");
  await expect(trigger).toContainText("Beta fixture");
  await expect(search).toBeHidden();
  await dialog.getByRole("button", { name: "Clear Location Selection" }).click();
  await expect(trigger).toContainText("Select a Location");
  await expect(dialog.getByRole("button", { name: "Clear Location Selection" })).toHaveCount(0);
});

test("location editor never offers itself or descendants as a parent", async ({ page }) => {
  const { beta } = await fixture(page);
  await page.goto(`/location/${beta}/edit`);
  const trigger = page.getByRole("combobox", { name: "Parent Location", exact: true });
  await expect(trigger).toContainText("Select a Location");
  await expect(page.getByRole("button", { name: "Clear Location Selection" })).toHaveCount(0);
  await trigger.click();
  await expect(page.getByRole("option", { name: "Alpha fixture", exact: true })).toBeVisible();
  await expect(page.getByRole("option", { name: "Beta fixture", exact: true })).toHaveCount(0);
  await expect(page.getByRole("option", { name: /Child fixture/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
});
