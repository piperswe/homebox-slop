import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";
import { choose, offered } from "./form-controls";

test.use({ serviceWorkers: "block" });
async function signInOwner(page: Page) {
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
  const status = page.locator("[data-ai-actions] [role=status]");
  const alert = page.locator("[data-ai-actions] [role=alert]");
  const dialog = page.getByRole("alertdialog");
  const outbound: string[] = [];
  page.on("request", r => {
    if (/\/(probe|compare)$/.test(new URL(r.url()).pathname)) outbound.push(r.url());
  });
  return { button, status, alert, dialog, outbound };
}

async function ownerWithConnection(page: Page) {
  const owner = await signInOwner(page);
  await page.goto("/collection/ai");
  await owner.button("Connections").click();
  await owner.button("Add connection").click();
  await owner.button("Save draft").click();
  await expect(owner.status).toHaveText(/Draft saved/);
  await page.getByLabel(/^API key/).fill("fixture-write-only-key");
  await owner.button("Store key").click();
  await expect(owner.status).toHaveText(/Key stored/);
  return owner;
}

test("owners can set up AI connections without outbound calls", async ({ page }, info) => {
  test.setTimeout(180000);
  const { button, status, alert, outbound } = await signInOwner(page);
  // A full local queue must not suggest changing a provider spending limit.
  await page.route("**/api/v1/groups/ai", async route => {
    const response = await route.fetch();
    const view = await response.json();
    view.state.pendingRevision = 3;
    await route.fulfill({ response, json: view });
  });
  await page.route("**/api/v1/groups/ai/index/jobs", route =>
    route.fulfill({ json: { revision: 3, status: "retrying", failure: "capacity", processed: 4, remaining: 2 } })
  );
  await page.goto("/collection/ai");
  await button("Search index").click();
  const jobs = page.locator("[data-ai-jobs]");
  await expect(jobs).toContainText("The local AI request queue is full");
  await jobs.evaluate(el => el.scrollIntoView({ block: "center" }));
  await jobs.screenshot({ path: info.outputPath("local-capacity.png") });
  await page.unroute("**/api/v1/groups/ai");
  await page.unroute("**/api/v1/groups/ai/index/jobs");

  await page.goto("/collection/tools");
  // AI has its own entry, apart from the search index.
  await page.locator("[data-ai-entry]").getByText("Open AI settings", { exact: true }).click();
  await expect(button("Save draft")).toBeVisible();
  await expect(button("Review changes")).toBeDisabled();
  await expect(status).toHaveText(/Nothing is set up yet/);
  await button("Connections").focus();
  await page.keyboard.press("Enter");
  await button("Add connection").click();
  await expect(status).toHaveText("You have unsaved changes.");
  await expect(page.getByLabel(/^API key/)).toBeDisabled();
  await expect(page.getByText("No key stored yet.")).toBeVisible();
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);
  const key = page.getByLabel(/^API key/);
  await expect(key).toBeEnabled();
  await key.fill("fixture-write-only-key");
  // Typing a key is not a draft edit, and an edit never leaves an old message standing.
  await button("Store key").click();
  await expect(status).toHaveText(/Key stored/);
  await expect(page.getByText("A key is stored.")).toBeVisible();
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
  const custom = page.locator("[data-ai-connection]").nth(1);
  // The lock is announced before it applies.
  await expect(custom.locator("[data-ai-binding]")).toHaveText(
    /cannot be changed after this connection is first saved/
  );
  // A rejected address says what is wrong, on the field, on the right tab.
  await custom.getByLabel(/^API base URL/).fill("https://models.example.test/v1/");
  await button("Overview").click();
  await button("Save draft").click();
  await expect(alert).toHaveText(/Remove the slash at the end of the address/);
  await expect(button("Connections")).toHaveAttribute("aria-pressed", "true");
  await expect(custom.getByRole("alert")).toHaveText(/Remove the slash/);
  await expect(custom.getByLabel(/^API base URL/)).toHaveAttribute("aria-invalid", "true");
  await custom.getByLabel(/^API base URL/).fill("https://models.example.test/v1");
  await expect(alert).toHaveCount(0);
  await choose(custom.getByRole("combobox", { name: /^Sign-in method/ }), "keyless");
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);
  await expect(custom.locator("[data-field=endpoint]")).toHaveText(/models\.example\.test\/v1\s*Cannot be changed/);
  await expect(custom.locator("[data-ai-binding]")).toHaveText(/Copy to a new connection/);
  // The way out of a mistyped address: an editable copy, which can also be dropped again.
  await custom.getByRole("button", { name: "Copy to a new connection" }).click();
  const copy = page.locator("[data-ai-connection]").nth(2);
  await expect(copy.getByLabel(/^API base URL/)).toHaveValue("https://models.example.test/v1");
  await expect(copy.getByLabel(/^API base URL/)).toBeEditable();
  await copy.getByRole("button", { name: "Remove", exact: true }).click();
  await expect(page.locator("[data-ai-connection]")).toHaveCount(2);
  await choose(page.getByRole("combobox", { name: "Provider", exact: true }), "cloudflare");
  await button("Add connection").click();
  const account = "0123456789abcdef0123456789abcdef";
  await page.getByLabel(/^Cloudflare account ID/).fill(account);
  await button("Save draft").click();
  await expect(page.locator("[data-field=account]")).toHaveText(new RegExp(account + "\\s*Cannot be changed"));
  await page.screenshot({ path: info.outputPath("workers-ai.png"), fullPage: true });
  expect(outbound).toEqual([]);
});

test("owners can review and correct AI settings without outbound calls", async ({ page }, info) => {
  test.setTimeout(180000);
  const { button, status, alert, dialog, outbound } = await ownerWithConnection(page);
  await button("Model profiles").click();
  await button("Add profile").click();
  const profile = page.locator("[data-ai-profile]").first();
  await expect(profile.getByRole("heading", { name: "New profile" })).toBeVisible();
  await choose(profile.getByRole("combobox", { name: /^Used for/ }), "decisions");
  await profile.getByLabel(/^Model ID/).fill("private/model-v1");
  await profile.getByLabel("Name", { exact: true }).fill("Tag check");
  await profile.getByLabel("Allow members to review selected tags").check();
  await button("Usage and costs").click();
  // Amounts are dollars. Blank stays different from zero.
  // A price that is not an amount says so at the field and never reaches the draft.
  await page.getByLabel(/private\/model-v1 · one request/).fill("-1");
  await expect(page.locator("[data-ai-money-error]")).toHaveText(/Enter an amount in US dollars/);
  await expect(page.getByLabel(/private\/model-v1 · one request/)).toHaveAttribute("aria-invalid", "true");
  await expect(alert).toHaveText(/An amount on the Usage and costs tab is not valid/);
  await expect(button("Save draft")).toBeDisabled();
  await page.getByLabel(/private\/model-v1 · one request/).fill("0.0004");
  await expect(page.locator("[data-ai-money-error]")).toHaveCount(0);
  // Typing alone marks the draft as changed, without leaving the field first.
  await expect(button("Save draft")).toBeEnabled();
  await page.getByLabel(/OpenRouter · one model list refresh/).fill("0");
  await page.getByLabel(/^Spending warning/).fill("12.5");
  await page.getByLabel(/^Monthly spending limit/).fill("10");
  await button("Save draft").click();
  await expect(alert).toHaveText(/spending warning must not be higher/);
  await expect(page.getByLabel(/^Spending warning/)).toHaveAttribute("aria-invalid", "true");
  await page.getByLabel(/^Spending warning/).fill("5");
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);
  await expect(page.getByLabel(/private\/model-v1 · one request/)).toHaveValue("0.0004");
  await expect(page.getByLabel(/OpenRouter · one model list refresh/)).toHaveValue("0");
  await expect(page.getByLabel(/^Monthly spending limit/)).toHaveValue("10");
  await button("Assignments").click();
  const tags = page.locator("#ai-assignment-tags");
  await choose(tags.getByRole("combobox", { name: "This feature is" }), "assigned");
  const include = page.getByLabel("Also offer profiles that have not passed a test");
  await include.uncheck();
  expect(await offered(tags.getByLabel("Default profile"))).toEqual([""]);
  await expect(tags.locator("[data-ai-empty]")).toHaveText(/No profile has passed a test/);
  await include.check();
  await choose(tags.getByLabel("Default profile"), { label: /^Tag check · private\/model-v1 · Not tested/ });
  await expect(tags.locator("[data-ai-untested]")).toHaveText(/cannot be published for this feature yet/);
  await expect(page.getByText(/still needs a passed test.*Tag suggestions/)).toBeVisible();
  await expect(tags.locator("[data-ai-data-rule]")).toHaveText(/Needs the name and the location path/);
  await tags.getByLabel("Name", { exact: true }).check();
  await tags.getByLabel("Location path", { exact: true }).check();
  await expect(tags.getByLabel(/Photos/)).toBeDisabled();
  await expect(tags.getByText(/Turn on “Allow photo input”/)).toBeVisible();
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);

  // The review lists what changes and words what blocks it, with a way to the fix.
  const solid = (name: string) => button(name).evaluate(element => element.classList.contains("bg-primary"));
  expect(await solid("Save draft")).toBe(true);
  await button("Review changes").click();
  const review = page.locator("[data-ai-review]");
  // Publish is the next step now.
  await expect.poll(() => solid("Save draft")).toBe(false);
  expect(await solid("Publish")).toBe(true);
  await expect(review).toContainText("This is the first publication for this collection");
  await expect(review).toContainText("New connection: OpenRouter");
  await expect(review).toContainText("New profile: Tag check");
  await expect(review).toContainText("Tag suggestions: turned on");
  await expect(review.getByRole("alert")).toContainText(
    /Tag suggestions: the profile “Tag check” has not passed a test/
  );
  await expect(review).not.toContainText(/tags\/[0-9a-f-]{36}/);
  await expect(review.getByRole("button", { name: "Publish", exact: true })).toBeDisabled();
  await review.getByRole("button", { name: "Go to Model profiles" }).click();
  await expect(button("Model profiles")).toHaveAttribute("aria-pressed", "true");
  await review.getByRole("button", { name: "Cancel", exact: true }).click();

  // Each profile keeps its own correction form.
  await profile.getByRole("button", { name: "Duplicate", exact: true }).click();
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);
  const forms = page.locator("[data-ai-overrides]");
  await expect(forms).toHaveCount(2);
  await forms.nth(0).locator("summary").click();
  await forms.nth(1).locator("summary").click();
  await forms
    .nth(0)
    .getByLabel(/^Reason/)
    .fill("seen in the provider documentation");
  await expect(forms.nth(1).getByLabel(/^Reason/)).toHaveValue("");
  await choose(forms.nth(0).getByRole("combobox", { name: "Field", exact: true }), "contextLength");
  await expect(forms.nth(0).locator("input[type=number][data-field=value]")).toBeVisible();
  await expect(forms.nth(1).locator("input[type=number][data-field=value]")).toHaveCount(0);
  await expect(forms.nth(1).getByRole("combobox", { name: /^Value/ })).toBeVisible();
  await forms.nth(0).locator("input[type=number][data-field=value]").fill("8000");
  await forms.nth(0).getByRole("button", { name: "Save correction" }).click();
  await expect(status).toHaveText(/^Correction saved in the draft/);

  // A test asks first, for exactly what is listed, and sends nothing when cancelled.
  const tests = page.locator("[data-ai-test]");
  await tests.getByRole("checkbox").first().check();
  await tests.getByRole("button", { name: "Run test", exact: true }).click();
  await expect(dialog).toContainText(/made-up example for Tag suggestions to: Tag check at https:\/\/openrouter\.ai/);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  expect(outbound).toEqual([]);

  // Disabling says what it destroys before it does it.
  await button("Connections").click();
  const first = page.locator("[data-ai-connection]").first();
  await first.getByRole("button", { name: "Disable now" }).click();
  await expect(dialog).toContainText(/Its stored keys.*are deleted/);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(first.getByText("A key is stored.")).toBeVisible();
  await first.getByRole("button", { name: "Disable now" }).click();
  await dialog.getByRole("button", { name: "Disable now" }).click();
  await expect(status).toHaveText(/is disabled and its keys are deleted/);
  await expect(first.getByText("Disabled", { exact: true })).toBeVisible();
  await expect(first.locator("[data-ai-revoked]")).toHaveText(/To use it again/);
  await expect(first.getByRole("button", { name: "Refresh model list" })).toBeDisabled();

  // Leaving with unsaved edits asks first.
  await first.getByLabel("Name", { exact: true }).fill("Renamed");
  await expect(status).toHaveText("You have unsaved changes.");
  await page.getByRole("link", { name: "Tools" }).first().click();
  await expect(dialog).toContainText("Your unsaved changes to the AI settings will be lost.");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/\/collection\/ai$/);
  await expect(first.getByLabel("Name", { exact: true })).toHaveValue("Renamed");

  await button("Assignments").click();
  await page.setViewportSize({ width: 390, height: 844 });
  await tags.evaluate(element => element.scrollIntoView({ block: "center" }));
  await page.screenshot({ path: info.outputPath("tag-assignment.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  // Save stays within reach on a long page, above the phone's tab bar.
  const bar = (await page.locator("[data-ai-actions]").boundingBox())!;
  expect(bar.y).toBeGreaterThan(0);
  expect(bar.y + bar.height).toBeLessThanOrEqual(844);
  await page.route("**/api/v1/groups/ai/draft", route => route.fulfill({ status: 409, json: { error: "Conflict" } }));
  await button("Save draft").click();
  await expect(alert).toHaveText(/Someone else changed these settings/);
  expect(outbound).toEqual([]);
});

test("owners can price and assign enrichment profiles without outbound calls", async ({ page }, info) => {
  test.setTimeout(180000);
  const { button, status, outbound } = await ownerWithConnection(page);
  await button("Model profiles").click();
  await button("Add profile").click();
  await choose(page.getByRole("combobox", { name: /^Used for/ }).last(), "chat/completions");
  await page
    .getByLabel(/^Model ID/)
    .last()
    .fill("private/agent");
  await page.getByLabel("Name", { exact: true }).last().fill("Agent");
  await page.getByLabel("Allow photo input").last().check();
  await button("Usage and costs").click();
  const pricing = page.getByRole("group", { name: /private\/agent/ });
  await pricing.getByLabel(/million input tokens/).fill("1");
  await pricing.getByLabel(/million output tokens/).fill("2");
  await pricing.getByLabel(/Maximum input tokens/).fill("26000");
  await pricing.getByLabel(/one request/).fill("0.00002");
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);
  await expect(pricing.getByLabel(/Maximum input tokens/)).toHaveValue("26000");
  await expect(pricing.getByLabel(/million input tokens/)).toHaveValue("1");
  await expect(pricing.getByLabel(/million output tokens/)).toHaveValue("2");

  await pricing.evaluate(element => element.scrollIntoView({ block: "center" }));
  await pricing.screenshot({ path: info.outputPath("enrichment-pricing.png") });
  await button("Model profiles").click();
  const panel = page.locator("[data-ai-test]");
  const feature = panel.getByRole("combobox", { name: /^Feature to test/ });
  expect((await offered(feature, "label")).filter(label => label.startsWith("Enrichment"))).toEqual(["Enrichment"]);
  await choose(feature, "enrich");
  await expect(panel.getByRole("checkbox", { name: /Agent/ })).toBeChecked();
  await expect(page.locator("[data-ai-evidence] b").filter({ hasText: /^Enrichment/ })).toHaveText(["Enrichment"]);
  await panel.evaluate(element => element.scrollIntoView({ block: "center" }));
  await panel.screenshot({ path: info.outputPath("ai-test-enrichment.png") });
  await button("Assignments").click();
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
  expect(await offered(enrichment.first().getByRole("combobox", { name: /^This feature is/ }))).toEqual([
    "disabled",
    "assigned",
  ]);
  const identify = enrichment.nth(1);
  expect(await offered(identify.getByRole("combobox", { name: /^This feature is/ }))).toEqual([
    "default",
    "disabled",
    "assigned",
  ]);
  await expect(identify.getByText("The enrichment default is off, so this stage does not run.")).toBeVisible();
  await choose(identify.getByRole("combobox", { name: /^This feature is/ }), "assigned");
  await expect(identify.getByRole("combobox", { name: /^Retry with/ })).toBeVisible();
  await expect(identify.getByLabel("Photos")).toBeDisabled();
  await choose(identify.getByLabel("Default profile"), { label: /^Agent · private\/agent/ });
  await expect(identify.getByLabel("Photos")).toBeEnabled();
  await identify.getByLabel("Name", { exact: true }).check();
  await identify.getByLabel("Photos").check();
  await expect(identify.getByText(/cannot send photos/)).toHaveCount(0);
  await identify.scrollIntoViewIfNeeded();
  await identify.screenshot({ path: info.outputPath("enrichment-assignments.png") });
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);
  await choose(identify.getByRole("combobox", { name: /^This feature is/ }), "default");
  await button("Save draft").click();
  await expect(status).toHaveText(/Draft saved/);

  expect(outbound).toEqual([]);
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
  let build: object | undefined = { status: "paused", revision: 3, processed: 4, remaining: 2 };
  await page.route("**/api/v1/groups/statistics/search-index", route =>
    route.fulfill({ json: { enabled: true, text: { enabled: false }, photos: { enabled: false }, build } })
  );
  // The link is there while nothing is known. It has to stay when both answers have come.
  const answers = ["**/api/v1/groups/statistics/search-index", "**/api/v1/entities/fields"].map(url =>
    page.waitForResponse(url).then(response => response.finished())
  );
  await page.goto("/collection/tools");
  await Promise.all(answers);
  await page.evaluate(() => new Promise(done => requestAnimationFrame(() => setTimeout(done, 100))));
  await expect(page.getByText("Search index progress").first()).toBeVisible();
  // It may go once that is known, so nothing that can be pressed is below it.
  await expect(page.getByRole("heading", { level: 2 }).last()).toHaveText("Search index progress");
  // Nothing is indexed, and nothing is about to be.
  for (const over of [undefined, { status: "complete", revision: 3, processed: 6, remaining: 0 }]) {
    build = over;
    await page.reload();
    await expect(page.getByRole("heading", { name: "Inventory actions" })).toBeVisible();
    await expect(page.getByText("Search index progress")).toHaveCount(0);
  }
  await expect(page.getByText("Open AI settings", { exact: true })).toHaveCount(0);
  await expect(page.locator("[data-ai-entry]")).toHaveCount(0);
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
  // Each of the nine runs waits for a confirmation, which WebKit on CI answers slowly.
  test.setTimeout(240000);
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
  await page.locator("[data-ai-entry]").getByText("Open AI settings", { exact: true }).click();
  await expect(button("Save draft")).toBeVisible();
  await button("Connections").click();
  await button("Add connection").click();
  await button("Save draft").click();
  await page.getByLabel(/^API key/).fill("fixture-write-only-key");
  await button("Store key").click();
  await expect(button("Replace key")).toBeVisible();
  await button("Model profiles").click();
  await button("Add profile").click();
  await choose(page.getByRole("combobox", { name: /^Used for/ }), "decisions");
  await page.getByLabel(/^Model ID/).fill("~vendor/model-latest");
  await page.getByLabel("Name", { exact: true }).fill("Tag check");
  await button("Save draft").click();
  await expect(page.locator("[data-ai-actions] [role=status]")).toHaveText(/Draft saved/);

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
    await panel.getByRole("checkbox", { name: /Tag check/ }).check();
    await button("Run test").click();
    // Every run names its recipient and waits for a confirmation.
    await page.getByRole("alertdialog").getByRole("button", { name: "Send test", exact: true }).click();
    await expect(page.locator("[data-ai-actions] [role=status]")).toHaveText(/Test for Tag suggestions finished/);
    return panel.locator("[data-ai-test-results] tbody tr");
  };
  const panel = page.locator("[data-ai-test]");
  await choose(panel.getByRole("combobox", { name: /^Feature to test/ }), "tags");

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
    {
      day: "2026-12-28",
      feature: "tags",
      profile: "Tag check",
      reserved: 1,
      attempts: 1,
      retries: 0,
      errors: 0,
      latencyMs: 300,
      inputTokens: 100,
      outputTokens: 4,
      costMicros: 0,
      estimatedMicros: 0,
      unknownCost: 0,
      unsettled: 1,
    },
    {
      day: "2026-12-27",
      feature: "tags",
      profile: "Tag check",
      reserved: 2,
      attempts: 2,
      retries: 0,
      errors: 0,
      latencyMs: 300,
      inputTokens: 100,
      outputTokens: 4,
      costMicros: 0,
      estimatedMicros: 0,
      unknownCost: 0,
      unsettled: 1,
    },
  ];
  const line = await run({});
  await expect(line).toContainText("Passed");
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
  await tile.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("cost-overview.png") });
  await button("Usage and costs").click();
  await expect(settings.locator("[data-ai-counted]")).toContainText("Counted against the monthly limit: $0.001227");
  const table = settings.getByRole("table");
  await expect(table.getByRole("columnheader")).toHaveText([
    "Day (UTC)",
    "Feature",
    "Profile or connection",
    "Requests",
    "Tokens",
    "Cost",
    "Total time",
  ]);
  const cost = table.getByRole("row").nth(1).locator("[data-ai-usage-cost]");
  await expect(cost).toContainText("$0.000427");
  await expect(cost).toContainText("of which $0.0004 estimated");
  await expect(cost).toContainText("2 with unknown cost");
  const costOf = (row: number) => table.getByRole("row").nth(row).locator("[data-ai-usage-cost]");
  await expect(costOf(2)).toContainText("Cost unknown");
  // One of these two was free, and only the other is not known.
  await expect(costOf(3)).toContainText("$0.00");
  await expect(costOf(3)).toContainText("1 with unknown cost");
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
  await expect(unknown).toContainText("Cost unknown");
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
  await expect(failed).toContainText(
    "Failed: the provider did not complete the request · HTTP 400 · The provider does not know this model at this address"
  );
  await failed.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("test-failure-reason.png") });
  await expect(
    await run({
      status: "unsupported",
      signals: null,
      detail: "invalid_response",
    })
  ).toContainText("Failed: the answer was not in the expected form · The reply was not what this operation needs");

  // One router connection also offers image embeddings. What a model can
  // do is shown by its test, not by its name.
  const form = page.locator("[data-ai-profile]").first();
  const operation = form.getByRole("combobox", { name: /^Used for/ });
  expect(await offered(operation)).toEqual(expect.arrayContaining(["embeddings", "rerank", "decisions", "image"]));
  await choose(operation, "image");
  await expect(form.getByText(/verified by the test/)).toBeVisible();
  await expect(form.getByLabel("Joint image and text")).toBeVisible();
  await expect(form.getByRole("combobox", { name: /^Request format/ })).toHaveCount(0);
  await form.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("router-image-profile.png") });

  // Workers AI serves some models only at their own endpoint.
  await button("Connections").click();
  await choose(page.getByRole("combobox", { name: "Provider", exact: true }), "cloudflare");
  await button("Add connection").click();
  await page.getByLabel(/^Cloudflare account ID/).fill("0123456789abcdef0123456789abcdef");
  await button("Model profiles").click();
  await choose(form.getByRole("combobox", { name: /^Connection/ }), { label: "Workers AI" });
  await form.getByLabel(/^Model ID/).fill("@cf/google/embeddinggemma-2");
  expect(await offered(operation)).toEqual(["", "embeddings", "image"]);
  await choose(operation, "embeddings");
  await expect(form.getByLabel("Query task")).toBeVisible();
  await choose(form.getByRole("combobox", { name: /^Request format/ }), "native");
  await expect(form.getByLabel("Query task")).toHaveCount(0);
  await expect(form.getByLabel("Query prefix")).toBeVisible();
  await form.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("workers-native-format.png") });
  // A documented reranker is offered for reranking only.
  await form.getByLabel(/^Model ID/).fill("@cf/baai/bge-reranker-base-v2");
  expect(await offered(operation)).toEqual(["", "rerank"]);
  await form.getByLabel(/^Model ID/).fill("@cf/vendor/another-model");
  expect(await offered(operation)).toEqual(expect.arrayContaining(["embeddings", "rerank", "image", "regions"]));
});

test("switching collections asks before discarding unsaved AI settings", async ({ page }) => {
  test.setTimeout(90000);
  page.setDefaultTimeout(10000);
  const email = `ai-switch-${crypto.randomUUID()}@example.com`,
    password = "AI switch test account password";
  expect(
    (
      await page.request.post("/api/v1/users/register", { data: { email, password, name: "Collection owner" } })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
  const other = `Second collection ${Date.now()}`;
  expect((await page.request.post("/api/v1/groups", { data: { name: other } })).ok()).toBeTruthy();
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const status = page.locator("[data-ai-actions] [role=status]");
  const dialog = page.getByRole("alertdialog");
  const trigger = page.getByRole("combobox", { name: "Select collection", exact: true });
  const switchTo = async (name: string) => {
    await trigger.click();
    const search = page.getByPlaceholder(/Search collections/i);
    await search.fill(name);
    await search.press("Enter");
  };

  await page.goto("/collection/ai");
  await expect(status).toHaveText(/Nothing is set up yet/);
  await button("Connections").click();
  await button("Add connection").click();
  await expect(status).toHaveText("You have unsaved changes.");

  // Staying keeps both the collection and what was typed.
  await switchTo(other);
  await expect(dialog).toContainText("Your unsaved changes to the AI settings will be lost.");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(trigger).not.toContainText(other);
  await expect(page.locator("[data-ai-connection]")).toHaveCount(1);
  await expect(status).toHaveText("You have unsaved changes.");

  // A collection made from the picker would replace this one, so it asks as well.
  const made = `Third collection ${Date.now()}`;
  await trigger.click();
  await page.getByText("Add collection", { exact: true }).click();
  const form = page.getByRole("dialog");
  await form.locator("input").first().fill(made);
  await form.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog).toContainText("Your unsaved changes to the AI settings will be lost.");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(trigger).not.toContainText(made);
  await expect(page.locator("[data-ai-connection]")).toHaveCount(1);
  await expect(status).toHaveText("You have unsaved changes.");

  // Discarding goes on to the other collection, which starts empty.
  await switchTo(other);
  await dialog.getByRole("button", { name: "Discard changes" }).click();
  await expect(trigger).toContainText(other);
  await expect(status).toHaveText(/Nothing is set up yet/);
  await button("Connections").click();
  await expect(page.locator("[data-ai-connection]")).toHaveCount(0);
});

test("slow usage and failed jobs leave AI settings editable", async ({ page }, info) => {
  const email = `ai-reads-${crypto.randomUUID()}@example.test`;
  const password = "Independent AI reads fixture";
  const created = await page.request.post("/api/v1/users/register", {
    data: { email, password, name: "Collection owner" },
  });
  expect(created.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
  const release = Promise.withResolvers<void>();
  await page.route("**/api/v1/groups/ai/usage**", async route => {
    await release.promise;
    await route.fulfill({ json: [] });
  });
  let retry = false;
  await page.route("**/api/v1/groups/ai/index/jobs", route =>
    retry ? route.fulfill({ json: {} }) : route.fulfill({ status: 500, json: {} })
  );
  try {
    await page.goto("/collection/ai");
    const button = (name: string) => page.getByRole("button", { name, exact: true });
    await button("Connections").click();
    await button("Add connection").click();
    await button("Search index").click();
    const jobs = page.locator("[data-ai-jobs]");
    await expect(jobs.getByRole("alert")).toBeVisible();
    await jobs.evaluate(el => el.scrollIntoView({ block: "center" }));
    await page.screenshot({ path: info.outputPath("job-retry.png") });
    retry = true;
    await jobs.getByRole("button", { name: "Retry" }).click();
    await expect(jobs.getByRole("alert")).toHaveCount(0);
    release.resolve();
    await expect(page.locator("[data-ai-actions] [role=status]")).toContainText("unsaved changes");
  } finally {
    release.resolve();
  }
});
