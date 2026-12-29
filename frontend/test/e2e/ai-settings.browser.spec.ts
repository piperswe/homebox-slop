import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";
import { choose, offered } from "./form-controls";

test.use({ serviceWorkers: "block" });
test("owners can inspect defaults and edit a descriptor-driven draft without outbound calls", async ({
  page,
}, info) => {
  test.setTimeout(90000);
  page.setDefaultTimeout(10000);
  const email = `ai-${crypto.randomUUID()}@example.com`,
    password = "AI settings test account password";
  expect(
    (
      await page.request.post("/api/v1/users/register", { data: { email, password, name: "Collection owner" } })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  await page.goto("/collection/tools");
  await page.getByText("Manage AI", { exact: true }).click();
  await expect(button("Save draft")).toBeVisible();
  await button("Connections").focus();
  await page.keyboard.press("Enter");
  await button("Add connection").click();
  await expect(page.getByLabel("API key")).toBeDisabled();
  await button("Save draft").click();
  const key = page.getByLabel("API key");
  await expect(key).toBeEnabled();
  await key.fill("fixture-write-only-key");
  await button("Store key").click();
  await expect(button("Replace key")).toBeVisible();
  await expect(key).toHaveValue("");
  const reloaded = page.waitForResponse(
    r => new URL(r.url()).pathname === "/api/v1/groups/ai" && r.request().method() === "GET"
  );
  await button("Reload saved settings").click();
  expect(await (await reloaded).text()).not.toContain("fixture-write-only-key");
  await expect(key).toBeEnabled();
  await expect(button("Replace key")).toBeDisabled();
  await page.screenshot({ path: info.outputPath("owner-connections.png"), fullPage: true });
  await choose(page.getByRole("combobox", { name: "Provider", exact: true }), "openai");
  await button("Add connection").click();
  await expect(page.getByText("Local server", { exact: true })).toHaveCount(0);
  await page.getByLabel("API base URL").fill("https://models.example.test/v1");
  await choose(page.getByRole("combobox", { name: "Credential source" }), "keyless");
  await button("Save draft").click();
  await expect(page.getByText(/models.example.test.*Fixed/)).toBeVisible();
  await choose(page.getByRole("combobox", { name: "Provider", exact: true }), "cloudflare");
  await button("Add connection").click();
  const account = "0123456789abcdef0123456789abcdef";
  await page.getByLabel("Cloudflare account ID").fill(account);
  await button("Save draft").click();
  await expect(page.getByText(account + " · Fixed")).toBeVisible();
  await page.screenshot({ path: info.outputPath("workers-ai.png"), fullPage: true });
  await button("Model profiles").click();
  await button("Add profile").click();
  await choose(page.getByRole("combobox", { name: "Operation", exact: true }), "decisions");
  await page.getByLabel("Exact model ID").fill("private/model-v1");
  await page.getByLabel("Name", { exact: true }).fill("Tag check");
  await page.getByLabel("Allow members to review selected tags").check();
  await button("Usage and costs").click();
  await page.getByLabel(/Cost per request/).fill("400");
  await page.getByLabel(/OpenRouter.*Catalog request/).fill("0");
  await button("Save draft").click();
  await expect(page.getByText("Saved", { exact: true })).toBeVisible();
  await expect(page.getByLabel(/Cost per request/)).toHaveValue("400");
  await expect(page.getByLabel(/OpenRouter.*Catalog request/)).toHaveValue("0");
  await button("Assignments").click();
  const tags = page.locator("[data-ai-settings] h3").filter({ hasText: "Tag suggestions" }).locator("..");
  await choose(tags.getByRole("combobox", { name: "Mode" }), "assigned");
  const include = page.getByLabel("Include unverified models");
  await include.uncheck();
  expect(await offered(tags.getByLabel("Default profile"))).toEqual([""]);
  await include.check();
  await choose(tags.getByLabel("Default profile"), { label: /^Tag check · private\/model-v1/ });
  await expect(page.getByText(/Assignments needing a profile check or test.*Tag suggestions/)).toBeVisible();
  await tags.getByLabel("Name", { exact: true }).check();
  await tags.getByLabel("Paths", { exact: true }).check();
  await expect(tags.getByLabel("Photos")).toBeDisabled();
  await page.setViewportSize({ width: 390, height: 844 });
  await tags.evaluate(element => element.scrollIntoView({ block: "center" }));
  await page.screenshot({ path: info.outputPath("tag-assignment.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.route("**/api/v1/groups/ai/draft", route => route.fulfill({ status: 409, json: { error: "Conflict" } }));
  await button("Save draft").click();
  await expect(page.getByText(/Someone changed/)).toBeVisible();
});

test("members see index progress without owner controls", async ({ page }) => {
  const email = `ai-member-${crypto.randomUUID()}@example.com`,
    password = "Inventory settings member password";
  expect(
    (await page.request.post("/api/v1/users/register", { data: { name: "Member", email, password } })).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
  let adminReads = 0;
  await page.route("**/api/v1/groups/ai**", route => {
    adminReads++;
    return route.fulfill({ status: 403, json: { error: "Forbidden" } });
  });
  await page.route("**/api/v1/groups/members", async route => {
    const rows = await (await route.fetch()).json();
    await route.fulfill({ json: rows.map((m: { role: string }) => ({ ...m, role: "member" })) });
  });
  await page.goto("/collection/tools");
  await expect(page.getByText("Vector embedding progress").first()).toBeVisible();
  await expect(page.getByText("Manage AI", { exact: true })).toHaveCount(0);
  expect(adminReads).toBe(0);
  await page.route("**/api/v1/groups/statistics/search-index", route =>
    route.fulfill({ json: { enabled: false, build: { status: "paused", revision: 3, processed: 4, remaining: 2 } } })
  );
  await page.goto("/reports/search-index");
  await expect(page.getByText(/paused.*4 processed.*2 remaining/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Resume" })).toHaveCount(0);
  expect(adminReads).toBe(0);
});
