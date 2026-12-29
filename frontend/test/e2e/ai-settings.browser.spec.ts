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
  await expect(page.getByText(/operator has disabled collection-managed/)).toBeVisible();
  await expect(page.getByText(/Unavailable with the database/).first()).toBeVisible();
  await expect(button("Save draft")).toHaveCount(0);
  let saved: unknown,
    conflict = false;
  const writes: string[] = [];
  await page.route("**/api/v1/groups/ai**", async route => {
    const req = route.request(),
      path = new URL(req.url()).pathname.split("/groups/ai")[1];
    if (req.method() !== "GET") {
      writes.push(path!);
      if (path !== "/draft") return route.abort();
      if (conflict) return route.fulfill({ status: 409, json: { error: "conflict" } });
      saved = req.postDataJSON().draft;
      return route.fulfill({ json: { version: 1 } });
    }
    if (path?.endsWith("/models")) return route.fulfill({ json: { models: [], stale: true, total: 0 } });
    const res = await route.fetch();
    const o = await res.json();
    if (!path) {
      o.state.enabled = true;
      if (saved) {
        o.state.version = 1;
        o.state.draft = saved;
      }
    }
    if (path === "/index/jobs")
      Object.assign(o, { revision: 8, status: "failed", failure: "rate_limited", processed: 11, remaining: 5 });
    if (path === "/providers") {
      const fields = [
        { key: "name", label: "Name", type: "text" },
        { key: "endpoint", type: "url", lock: "operator" },
        { key: "apiKey", type: "secret" },
        { key: "enabled", type: "boolean" },
      ];
      o.manifest.providers.push({
        id: "new-api",
        name: "Example API",
        ready: true,
        fields,
        operations: ["models", "decisions"],
      });
      o.manifest.protocols.push({
        id: "future-protocol",
        name: "Private service",
        ready: true,
        fields,
        operations: ["decisions"],
      });
      const grant = {
        endpoint: "https://models.example.test/v1",
        source: "secret",
        keys: 1,
        timeout: 15,
        attempts: 1,
        concurrency: 1,
        features: ["tags"],
        models: [],
        data: ["name", "paths"],
      };
      o.destinations = [
        { ...grant, id: "Studio", provider: "new-api" },
        { ...grant, id: "Local", provider: "future-protocol" },
      ];
    }
    await route.fulfill({ json: o });
  });
  await button("Reload saved settings").click();
  await expect(button("Save draft")).toBeVisible();
  await button("Connections").focus();
  await page.keyboard.press("Enter");
  await button("Add connection").click();
  await expect(page.getByText(/models.example.test.*Operator controlled/)).toBeVisible();
  await expect(page.getByLabel("API key")).toBeDisabled();
  await button("Save draft").click();
  await expect(page.getByLabel("API key")).toBeEnabled();
  await page.screenshot({ path: info.outputPath("owner-connections.png"), fullPage: true });
  await choose(page.getByLabel("Approved destination"), "Local");
  await button("Add connection").click();
  await expect(page.getByLabel("API key")).toHaveCount(2);
  await button("Model profiles").click();
  await button("Add profile").click();
  await choose(page.getByRole("combobox", { name: "Operation", exact: true }), "decisions");
  await page.getByLabel("Exact model ID").fill("private/model-v1");
  await page.getByLabel("Name", { exact: true }).fill("Tag check");
  await page.getByLabel("Allow members to review selected tags").check();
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
  // Enrichment has a group of its own: the default first, then the nine stages.
  await expect(page.getByRole("heading", { name: "Enrichment", exact: true })).toBeVisible();
  const enrichment = page.locator("[data-ai-enrichment]");
  await expect(enrichment).toHaveCount(10);
  await expect(enrichment.getByRole("heading")).toHaveText([
    "Enrichment default",
    "Enrichment: Identify",
    "Enrichment: Record",
    "Enrichment: Documents",
    "Enrichment: Drivers",
    "Enrichment: Purchase",
    "Enrichment: Warranty",
    "Enrichment: Value",
    "Enrichment: Cable profile",
    "Enrichment: Garage",
  ]);
  // The default is off until assigned; a stage follows it unless set otherwise.
  expect(await offered(enrichment.first().getByRole("combobox", { name: /^Mode/ }))).toEqual(["assigned", "disabled"]);
  const identify = enrichment.nth(1);
  expect(await offered(identify.getByRole("combobox", { name: /^Mode/ }))).toEqual(["default", "assigned", "disabled"]);
  await expect(identify.getByText("The enrichment default is off, so this stage does not run.")).toBeVisible();
  await choose(identify.getByRole("combobox", { name: /^Mode/ }), "assigned");
  await expect(identify.getByRole("combobox", { name: /^Escalate to/ })).toBeVisible();
  await expect(identify.getByLabel("Photos")).toBeDisabled();
  await identify.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("enrichment-assignments.png"), fullPage: true });
  await choose(identify.getByRole("combobox", { name: /^Mode/ }), "default");
  await page.setViewportSize({ width: 390, height: 844 });
  await tags.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("tag-assignment.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  conflict = true;
  await button("Save draft").click();
  await expect(page.getByText(/Someone changed/)).toBeVisible();
  await button("Search index").click();
  await expect(page.getByText(/11 processed.*5 remaining.*rate_limited/)).toBeVisible();
  expect(writes).toEqual(["/draft", "/draft"]);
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
