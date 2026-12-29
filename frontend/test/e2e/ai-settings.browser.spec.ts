import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";
import { choose, offered } from "./form-controls";

test.use({ serviceWorkers: "block" });
test("owners can set up, review and correct AI settings without outbound calls", async ({ page }, info) => {
  test.setTimeout(180000);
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
  const status = page.locator("[data-ai-actions] [role=status]");
  const alert = page.locator("[data-ai-actions] [role=alert]");
  const dialog = page.getByRole("alertdialog");
  const outbound: string[] = [];
  page.on("request", r => {
    if (/\/(probe|compare)$/.test(new URL(r.url()).pathname)) outbound.push(r.url());
  });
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
  await page.screenshot({ path: info.outputPath("owner-connections.png"), fullPage: true });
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
  await button("Review changes").click();
  const review = page.locator("[data-ai-review]");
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
  await expect(page.getByText("Open AI settings", { exact: true })).toHaveCount(0);
  await expect(page.locator("[data-ai-entry]")).toHaveCount(0);
  expect(adminReads).toBe(0);
  await page.route("**/api/v1/groups/statistics/search-index", route =>
    route.fulfill({ json: { enabled: false, build: { status: "paused", revision: 3, processed: 4, remaining: 2 } } })
  );
  await page.goto("/reports/search-index");
  await expect(page.getByText(/paused.*4 processed.*2 remaining/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Resume" })).toHaveCount(0);
  expect(adminReads).toBe(0);
});
