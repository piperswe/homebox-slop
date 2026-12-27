import { randomUUID } from "node:crypto";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { setSessionCookies } from "./session";

async function account(request: APIRequestContext, tag: string, settings: Record<string, unknown>) {
  const email = `account-${randomUUID()}@example.test`;
  const password = "fixture account password";
  await expect(async () => {
    const registration = await request.post("/api/v1/users/register", {
      data: { name: tag, email, password, token: "" },
    });
    expect(registration.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const session = (await login.json()) as { token: string; attachmentToken: string };
  const headers = { Authorization: session.token };
  const created = await request.post("/api/v1/tags", {
    headers,
    data: { name: tag, description: "", color: "#777777" },
  });
  expect(created.ok()).toBeTruthy();
  const saved = await request.put("/api/v1/users/self/settings", { headers, data: settings });
  expect(saved.ok()).toBeTruthy();
  return { email, password, session };
}

test("switching accounts in the same app resets collection data and incomplete settings", async ({ page, request }) => {
  test.setTimeout(150_000);
  const first = await account(request, "Unique account A tag", { showEmpty: false });
  const second = await account(request, "Unique account B tag", {});
  await setSessionCookies(page, first.session);
  await page.goto("/tags");
  await expect(page.getByText("Unique account A tag", { exact: true })).toBeVisible();
  await expect
    .poll(() => page.evaluate(() => JSON.parse(localStorage.getItem("homebox/preferences/location") ?? "{}").showEmpty))
    .toBe(false);
  const origin = await page.evaluate(() => performance.timeOrigin);
  await page.getByTestId("logout-button").click();
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", second.email);
  await page.fill("input[type='password']", second.password);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
  await page.getByRole("link", { name: "Tags", exact: true }).click();
  await expect(page.getByText("Unique account B tag", { exact: true })).toBeVisible();
  await expect(page.getByText("Unique account A tag", { exact: true })).toHaveCount(0);
  await expect
    .poll(() => page.evaluate(() => JSON.parse(localStorage.getItem("homebox/preferences/location") ?? "{}").showEmpty))
    .toBe(true);
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(origin);
});
