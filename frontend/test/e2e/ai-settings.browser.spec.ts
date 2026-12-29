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
      await page.request.post("/api/v1/users/register", {
        data: { email, password, name: "Collection owner" },
      })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password },
  });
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
  await page.screenshot({
    path: info.outputPath("owner-connections.png"),
    fullPage: true,
  });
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
  await page.screenshot({
    path: info.outputPath("workers-ai.png"),
    fullPage: true,
  });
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
  await choose(tags.getByLabel("Default profile"), {
    label: /^Tag check · private\/model-v1/,
  });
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
    (
      await page.request.post("/api/v1/users/register", {
        data: { name: "Member", email, password },
      })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password },
  });
  await setSessionCookies(page, await login.json());
  let adminReads = 0;
  await page.route("**/api/v1/groups/ai**", route => {
    adminReads++;
    return route.fulfill({ status: 403, json: { error: "Forbidden" } });
  });
  await page.route("**/api/v1/groups/members", async route => {
    const rows = await (await route.fetch()).json();
    await route.fulfill({
      json: rows.map((m: { role: string }) => ({ ...m, role: "member" })),
    });
  });
  await page.goto("/collection/tools");
  await expect(page.getByText("Vector embedding progress").first()).toBeVisible();
  await expect(page.getByText("Manage AI", { exact: true })).toHaveCount(0);
  expect(adminReads).toBe(0);
  await page.route("**/api/v1/groups/statistics/search-index", route =>
    route.fulfill({
      json: {
        enabled: false,
        build: { status: "paused", revision: 3, processed: 4, remaining: 2 },
      },
    })
  );
  await page.goto("/reports/search-index");
  await expect(page.getByText(/paused.*4 processed.*2 remaining/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Resume" })).toHaveCount(0);
  expect(adminReads).toBe(0);
});

test("a test shows what a request cost, who answered and why it failed", async ({ page }, info) => {
  test.setTimeout(90000);
  page.setDefaultTimeout(10000);
  const email = `ai-cost-${crypto.randomUUID()}@example.com`,
    password = "AI cost test account password";
  expect(
    (
      await page.request.post("/api/v1/users/register", {
        data: { email, password, name: "Collection owner" },
      })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password },
  });
  await setSessionCookies(page, await login.json());
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const settings = page.locator("[data-ai-settings]");
  await page.goto("/collection/tools");
  await page.getByText("Manage AI", { exact: true }).click();
  await expect(button("Save draft")).toBeVisible();
  await button("Connections").click();
  await button("Add connection").click();
  await button("Save draft").click();
  await page.getByLabel("API key").fill("fixture-write-only-key");
  await button("Store key").click();
  await expect(button("Replace key")).toBeVisible();
  await button("Model profiles").click();
  await button("Add profile").click();
  await choose(page.getByRole("combobox", { name: "Operation", exact: true }), "decisions");
  await page.getByLabel("Exact model ID").fill("~vendor/model-latest");
  await page.getByLabel("Name", { exact: true }).fill("Tag check");
  await button("Save draft").click();
  await expect(page.getByText("Saved", { exact: true })).toBeVisible();

  // No provider is called. The server's answers are replaced with what a
  // provider would have caused it to record.
  const evidence = {
    revision: 3,
    profile: "",
    feature: "tags",
    status: "supported",
    testedAt: 1798000000,
    latencyMs: 412,
    signals: ["binary"],
    dimensions: 0,
    attempts: 1,
    inputTokens: 120,
    outputTokens: 4,
    costMicros: 27,
    unknownCost: false,
    reportedCost: true,
    servedModel: "vendor/model-4",
  };
  let result: Record<string, unknown> = evidence;
  let month: Record<string, unknown> = {};
  let rows: unknown[] = [];
  await page.route("**/api/v1/groups/ai/profiles/*/probe", route =>
    route.fulfill({
      json: { ...result, profile: route.request().url().split("/").at(-2) },
    })
  );
  await page.route(
    url => url.pathname === "/api/v1/groups/ai",
    async route =>
      route.fulfill({
        json: { ...(await (await route.fetch()).json()), ...month },
      })
  );
  await page.route("**/api/v1/groups/ai/usage**", route => route.fulfill({ json: rows }));
  const run = async (next: Record<string, unknown>) => {
    result = { ...evidence, ...next };
    await page.getByRole("checkbox", { name: /Send synthetic test data/ }).check();
    await button("Run test").click();
    return settings.locator("[data-ai-result]");
  };
  await choose(page.getByRole("combobox", { name: "Feature", exact: true }), "tags");
  await page.getByRole("checkbox", { name: /Tag check · ~vendor\/model-latest/ }).check();

  await button("Overview").click();
  await expect(settings.locator("[data-ai-month]")).toHaveText(/Cost this month\s*\$0\.00$/);
  await button("Model profiles").click();
  month = {
    costMicros: 427,
    estimatedMicros: 400,
    unknownCostRequests: 2,
    spendMicros: 1227,
  };
  rows = [
    {
      day: "2026-12-29",
      feature: "tags",
      profile: "Tag check",
      reserved: 4,
      attempts: 4,
      retries: 0,
      errors: 1,
      latencyMs: 1650,
      inputTokens: 480,
      outputTokens: 16,
      costMicros: 427,
      estimatedMicros: 400,
      unknownCost: 1,
      unsettled: 1,
    },
  ];
  const line = await run({});
  await expect(line).toContainText("Supported");
  await expect(line).toContainText("$0.000027 reported by provider");
  await expect(line).toContainText("answered by vendor/model-4");
  await line.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("cost-reported.png") });

  // The totals follow the test without a reload.
  await button("Overview").click();
  const tile = settings.locator("[data-ai-month]");
  await expect(tile).toContainText("$0.000427");
  await expect(tile).toContainText("Includes $0.0004 estimated");
  await expect(tile).toContainText("2 requests with unknown cost are not included");
  await expect(settings).toContainText("Counted against the monthly limit: $0.001227");
  await tile.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("cost-overview.png") });
  await button("Usage and costs").click();
  const table = settings.getByRole("table");
  await expect(table.getByRole("columnheader")).toContainText([
    "Cost",
    "Of which estimated",
    "Requests with unknown cost",
  ]);
  await expect(table.getByRole("row").nth(1)).toContainText("$0.000427");
  await expect(table.getByRole("row").nth(1).getByRole("cell").last()).toHaveText("2");
  await page.setViewportSize({ width: 1600, height: 900 });
  await table.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("cost-usage.png") });
  await page.setViewportSize({ width: 1280, height: 720 });

  await button("Model profiles").click();
  await expect(await run({ costMicros: 400, reportedCost: false, servedModel: "" })).toContainText("$0.0004 estimated");
  await expect(await run({ attempts: 2, unknownCost: true })).toContainText(
    "$0.000027 known; some requests have unknown cost"
  );
  await expect(
    await run({
      attempts: 2,
      costMicros: 400,
      unknownCost: true,
      reportedCost: false,
    })
  ).toContainText("$0.0004 known (estimated); some requests have unknown cost");
  const unknown = await run({
    costMicros: 0,
    unknownCost: true,
    reportedCost: false,
  });
  await expect(unknown).toContainText("Unknown cost");
  await expect(unknown).not.toContainText("$0.00");
  // A free request is not an unknown one.
  await expect(await run({ costMicros: 0 })).toContainText("$0.00 reported by provider");
  const failed = await run({
    status: "unavailable",
    signals: null,
    httpStatus: 400,
    detail: "model_not_found",
    costMicros: 0,
    unknownCost: true,
    reportedCost: false,
    servedModel: "",
  });
  await expect(failed).toContainText("Unavailable · HTTP 400 · The provider does not know this model at this address");
  await failed.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("test-failure-reason.png") });
  await expect(
    await run({
      status: "unsupported",
      signals: null,
      detail: "invalid_response",
    })
  ).toContainText("Unsupported · The reply was not what this operation needs");

  // One router connection also offers image embeddings. What a model can
  // do is shown by its test, not by its name.
  const form = settings.locator("h3").filter({ hasText: "Tag check" }).locator("..");
  const operation = form.getByRole("combobox", {
    name: "Operation",
    exact: true,
  });
  expect(await offered(operation)).toEqual(expect.arrayContaining(["embeddings", "rerank", "decisions", "image"]));
  await choose(operation, "image");
  await expect(form.getByText(/verified by the test/)).toBeVisible();
  await expect(form.getByLabel("Joint image and text")).toBeVisible();
  await expect(form.getByRole("combobox", { name: "Request format" })).toHaveCount(0);
  await form.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("router-image-profile.png") });

  // Workers AI serves some models only at their own endpoint.
  await button("Connections").click();
  await choose(page.getByRole("combobox", { name: "Provider", exact: true }), "cloudflare");
  await button("Add connection").click();
  await page.getByLabel("Cloudflare account ID").fill("0123456789abcdef0123456789abcdef");
  await button("Model profiles").click();
  await choose(form.getByRole("combobox", { name: "Connection", exact: true }), { label: "Workers AI" });
  await form.getByLabel("Exact model ID").fill("@cf/google/embeddinggemma-2");
  expect(await offered(operation)).toEqual(["", "embeddings", "image"]);
  await choose(operation, "embeddings");
  await expect(form.getByLabel("Query task")).toBeVisible();
  await choose(form.getByRole("combobox", { name: "Request format" }), "native");
  await expect(form.getByLabel("Query task")).toHaveCount(0);
  await expect(form.getByLabel("Query prefix")).toBeVisible();
  await form.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("workers-native-format.png") });
  // A documented reranker is offered for reranking only.
  await form.getByLabel("Exact model ID").fill("@cf/baai/bge-reranker-base-v2");
  expect(await offered(operation)).toEqual(["", "rerank"]);
  await form.getByLabel("Exact model ID").fill("@cf/vendor/another-model");
  expect(await offered(operation)).toEqual(expect.arrayContaining(["embeddings", "rerank", "image", "regions"]));
});
