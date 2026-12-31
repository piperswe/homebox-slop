import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test("legacy Pirate preference and selecting Pirate render the profile and collection", async ({ page, request }) => {
  const email = `pirate-${crypto.randomUUID()}@example.com`;
  const password = "Pirate fixture password";
  await expect(async () => {
    const result = await request.post("/api/v1/users/register", { data: { email, password, name: "Pirate fixture" } });
    expect(result.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  const session = await login.json();
  const headers = { Authorization: session.token };
  const identity = await request.get("/api/v1/users/self", { headers });
  expect(identity.ok()).toBeTruthy();
  const { item: user } = await identity.json();
  const saved = await request.put("/api/v1/users/self/settings", { headers, data: { language: "en@pirate" } });
  expect(saved.ok()).toBeTruthy();
  await setSessionCookies(page, session);

  await page.addInitScript((owner: string) => {
    localStorage.setItem("homebox/preferences/location", JSON.stringify({ language: "en@pirate" }));
    localStorage.setItem("homebox/preferences/owner", owner);
  }, user.id);
  await page.goto("/collection/members");
  await expect(page.getByRole("link", { name: "Mateys", exact: true })).toBeVisible();

  await page.goto("/profile?tab=display");
  await expect(page.getByText("Label measurement units", { exact: true })).toBeVisible();
  const language = page.getByRole("combobox", { name: "Language", exact: true });
  await expect(language).toContainText("English (Pirate)");
  await language.click();
  await page.getByRole("option", { name: /^English \(English\)$/ }).click();
  await expect(language).not.toContainText("Pirate");
  await language.click();
  await page.getByRole("option", { name: /English \(Pirate\)/ }).click();
  await expect(language).toContainText("English (Pirate)");
  await expect(page.locator("#overrideLocale")).toBeVisible();
});
