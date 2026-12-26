import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test("collection owners can opt into Garage and preserve settings across reloads", async ({ page }) => {
  test.setTimeout(90_000);
  const email = `garage-${crypto.randomUUID()}@example.com`;
  const password = "Garage fixture password";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Garage Owner", email, password },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  await page.goto("/collection/settings");

  const enabled = page.getByRole("checkbox", { name: "Enable Garage for this collection" });
  const paused = page.getByRole("checkbox", { name: "Pause Garage reminders" });
  const zone = page.getByPlaceholder("America/Chicago");
  await expect(enabled).not.toBeChecked();
  await expect(paused).toBeChecked();
  await enabled.check();
  await zone.fill("America/Chicago");

  const saved = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await saved).ok()).toBeTruthy();
  await page.reload();
  await expect(enabled).toBeChecked();
  await expect(paused).toBeChecked();
  await expect(zone).toHaveValue("America/Chicago");
});
