import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function signInProfileFixture(page: Page) {
  const email = `profile-session-${crypto.randomUUID()}@example.com`;
  const password = "A disposable profile fixture passphrase";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Profile fixture", email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
}

for (const timezoneId of ["Pacific/Auckland", "America/Chicago"]) {
  test.describe(timezoneId, () => {
    test.use({ timezoneId });

    test("retries API-key loading and stores expiry at local end of day", async ({ page }) => {
      await signInProfileFixture(page);
      let failed = false;
      await page.route("**/api/v1/users/self/api-keys", async route => {
        if (!failed && route.request().method() === "GET") {
          failed = true;
          await route.abort("failed");
          return;
        }
        await route.continue();
      });

      await page.goto("/profile?tab=api");
      const failure = page.getByText("Could not load API keys.", { exact: true });
      await expect(failure).toBeVisible();
      await failure.locator("..").getByRole("button", { name: "Retry" }).click();
      await expect(page.getByText("No API keys yet")).toBeVisible();
      await page.getByRole("button", { name: "Add API key", exact: true }).click();
      const dialog = page.getByRole("dialog");
      await dialog.locator('input[type="text"]').fill("Local expiry fixture");
      await dialog.getByText("Set a custom expiration date", { exact: true }).click();
      const { day, instant } = await page.evaluate(() => {
        const expiry = new Date();
        expiry.setDate(expiry.getDate() + 4);
        expiry.setHours(23, 59, 59, 999);
        const [year, month, date] = [expiry.getFullYear(), expiry.getMonth() + 1, expiry.getDate()];
        return {
          day: [year, String(month).padStart(2, "0"), String(date).padStart(2, "0")].join("-"),
          instant: expiry.toISOString(),
        };
      });
      await dialog.locator('input[type="date"]').fill(day);
      const saved = page.waitForResponse(
        response => response.request().method() === "POST" && response.url().endsWith("/users/self/api-keys")
      );
      await dialog.getByRole("button", { name: "Add", exact: true }).click();
      const response = await saved;
      expect(response.request().postDataJSON()).toMatchObject({ expiresAt: instant });
      expect(response.ok()).toBeTruthy();
      const list = await page.request.get("/api/v1/users/self/api-keys");
      const keys = await list.json();
      const key = keys.find((entry: { name: string }) => entry.name === "Local expiry fixture");
      expect(new Date(key.expiresAt).toISOString()).toBe(instant);
    });
  });
}

test("deleting a disposable profile expires the session without a follow-up logout", async ({ page }) => {
  const status = await (await page.request.get("/api/v1/status")).json();
  test.skip(status.demo, "Account deletion is disabled in demo mode");
  await signInProfileFixture(page);
  let logouts = 0;
  page.on("request", request => {
    if (request.url().endsWith("/api/v1/users/logout")) logouts++;
  });
  await page.goto("/profile");
  await page.getByRole("button", { name: "Delete account", exact: true }).click();
  const deleted = page.waitForResponse(response => response.request().method() === "DELETE");
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete account" }).click();
  expect((await deleted).status()).toBe(204);
  await expect(page).toHaveURL(/\/$/);
  expect(logouts).toBe(0);
  expect((await page.context().cookies()).find(cookie => cookie.name === "hb.auth.token")).toBeUndefined();
});
