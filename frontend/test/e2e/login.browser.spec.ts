import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";

test("valid login", async ({ page }) => {
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", "demo@example.com");
  await page.fill("input[type='password']", "demodemo");
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
});

test("login restores query and fragment", async ({ page }) => {
  await page.goto("/home?source=deep-link#summary");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", "demo@example.com");
  await page.fill("input[type='password']", "demodemo");
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home?source=deep-link#summary");
});

test("invalid login", async ({ page }) => {
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", "dummy@example.com");
  await page.fill("input[type='password']", "dummy");
  await page.click("button[type='submit']");
  await expect(page.locator("div[class*='login-error']").first()).toHaveText("Invalid email or password");
  await expect(page).toHaveURL("/");
});

test("registration", async ({ page }) => {
  const email = `registration-${randomUUID()}@example.com`;
  await page.goto("/home");
  await expect(page).toHaveURL("/");

  async function register() {
    await page.getByTestId("register-button").click();
    await page.getByTestId("email-input").locator("input").fill(email);
    await page.getByTestId("name-input").locator("input").fill("Test User");
    await page.getByTestId("password-input").locator("input").fill("ThisIsAStrongDemoPass");
    const response = page.waitForResponse(
      r => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/v1/users/register"
    );
    await page.getByTestId("confirm-register-button").click();
    return response;
  }

  expect((await register()).ok()).toBe(true);
  await expect(page.getByTestId("confirm-register-button")).toBeHidden();

  expect((await register()).ok()).toBe(false);
  await expect(page.locator("div[class*='login-error']").first()).toHaveText("Problem registering user");
  await expect(page).toHaveURL("/");
});
