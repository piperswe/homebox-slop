import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.skip(({ browserName }) => browserName !== "chromium", "Exercises Chromium's native Navigation API");

async function signIn(page: Page) {
  const email = `pwa-history-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "PWA History Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(response.ok()).toBeTruthy();
  await setSessionCookies(page, await response.json());
}

test("the installed app follows real navigation history, while browser tabs have no extra controls", async ({
  page,
}) => {
  await signIn(page);
  await page.goto("/home");
  const sidebar = page.getByRole("navigation", { name: "Main navigation" });
  await expect(sidebar.getByRole("link", { name: "Locations", exact: true })).toBeVisible();
  await expect(page.locator("[data-pwa-history-navigation]")).toHaveCount(0);

  // Emulate only the installation display mode. Keep the native Navigation
  // API and Vue Router history intact so traversal is tested end to end.
  await page.addInitScript(() => {
    const matchMedia = window.matchMedia.bind(window);
    window.matchMedia = query => {
      const result = matchMedia(query);
      if (query === "(display-mode: standalone)") Object.defineProperty(result, "matches", { value: true });
      return result;
    };
  });
  await page.reload();

  const back = page.getByRole("button", { name: "Go back", exact: true });
  const forward = page.getByRole("button", { name: "Go forward", exact: true });
  await expect(back).toBeVisible();
  await expect(back).toBeDisabled();
  await expect(forward).toBeDisabled();

  await sidebar.getByRole("link", { name: "Locations", exact: true }).click();
  await expect(page).toHaveURL("/locations");
  await expect(back).toBeEnabled();
  await expect(forward).toBeDisabled();

  await back.click();
  await expect(page).toHaveURL("/home");
  await expect(back).toBeDisabled();
  await expect(forward).toBeEnabled();

  await forward.click();
  await expect(page).toHaveURL("/locations");
  await expect(back).toBeEnabled();
  await expect(forward).toBeDisabled();

  // Native browser shortcuts/traversal are reflected, not only button clicks.
  await page.goBack();
  await expect(page).toHaveURL("/home");
  await expect(forward).toBeEnabled();
  await sidebar.getByRole("link", { name: "Tags", exact: true }).click();
  await expect(page).toHaveURL("/tags");
  await expect(back).toBeEnabled();
  await expect(forward).toBeDisabled();

  // The optional legacy header keeps the same navigation controls.
  await sidebar.getByRole("link", { name: "Profile", exact: true }).click();
  await expect(page).toHaveURL("/profile");
  await page.getByRole("tab", { name: "Display", exact: true }).click();
  await expect(page).toHaveURL("/profile?tab=display");
  await page.getByRole("switch", { name: "Old header" }).click();
  await expect(back).toHaveCount(1);
  await expect(back).toBeVisible();
  await back.click();
  await expect(page).toHaveURL("/profile");
  await back.click();
  await expect(page).toHaveURL("/tags");
  await expect(forward).toBeEnabled();
});
