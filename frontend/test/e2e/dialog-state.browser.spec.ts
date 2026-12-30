import type { Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { pickMiddleOfMonth } from "./form-controls";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test.beforeEach(async ({ page }) => {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBeTruthy();
  await setSessionCookies(page, await response.json());
});

/** Reads the list of collections again without leaving the page: the sidebar does when it comes back. */
async function reloadCollections(page: Page) {
  const size = page.viewportSize()!;
  await page.setViewportSize({ width: 600, height: size.height });
  await expect(page.getByRole("combobox", { name: "Select collection" })).toHaveCount(0);
  const answered = page.waitForResponse(response => new URL(response.url()).pathname === "/api/v1/groups/all");
  await page.setViewportSize(size);
  await answered;
}

test("cancelled password change never restores typed passwords", async ({ page }) => {
  await page.goto("/profile");
  const button = page.getByRole("button", { name: "Change password", exact: true });
  await button.click();
  const dialog = page.getByRole("dialog");
  await dialog.locator("#current-password").fill("not-the-current-password");
  await dialog.locator("#new-password").fill("not-the-new-password");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await button.click();
  await expect(dialog.locator("#current-password")).toHaveValue("");
  await expect(dialog.locator("#new-password")).toHaveValue("");
});

test("cancelled template creation starts with empty defaults", async ({ page }) => {
  await page.goto("/templates");
  const create = page.getByRole("main").getByRole("button", { name: "Add", exact: true });
  await create.click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Template name").fill("Discard me");
  await dialog.locator("#defaultInsured").click();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await create.click();
  await expect(dialog.getByLabel("Template name")).toHaveValue("");
  await expect(dialog.locator("#defaultInsured")).toHaveAttribute("aria-checked", "false");
});

test("template creation validates values and a late result leaves the new form open", async ({ page }) => {
  const settled = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const submissions: { name: string; defaultQuantity: number }[] = [];
  await page.route("**/api/v1/templates", async route => {
    if (route.request().method() !== "POST") return route.fallback();
    const body = route.request().postDataJSON();
    submissions.push(body);
    if (submissions.length === 1) {
      await release.promise;
      await route.fulfill({ status: 201, json: body }).catch(() => undefined);
      settled.resolve();
      return;
    }
    return route.fulfill({ status: 400, json: { error: "Check fixture" } });
  });
  try {
    await page.goto("/templates");
    const create = page.getByRole("main").getByRole("button", { name: "Add", exact: true });
    await create.click();
    const dialog = page.getByRole("dialog");
    const submit = dialog.getByRole("button", { name: "Add", exact: true });
    const name = dialog.getByLabel("Template name");
    const quantity = dialog.getByLabel("Quantity");
    await expect(dialog.getByRole("combobox", { name: "Default location" })).toBeVisible();
    await name.fill(" ");
    await submit.click();
    await expect(page.getByText(/enter a template name/i)).toBeVisible();
    expect(submissions).toHaveLength(0);
    await name.fill("🧰".repeat(64));
    await submit.click();
    expect(submissions).toHaveLength(0);
    await name.fill("  First submission  ");
    await quantity.fill("");
    await submit.click();
    await expect.poll(() => submissions.length).toBe(1);
    expect(submissions[0]).toMatchObject({ name: "First submission", defaultQuantity: 1 });
    await expect(submit).toBeDisabled();
    await page.keyboard.press("Escape");
    await create.click();
    await name.fill("New independent draft");
    await quantity.fill("0.5");
    await submit.click();
    await expect.poll(() => submissions.length).toBe(2);
    expect(submissions[1]).toMatchObject({ name: "New independent draft", defaultQuantity: 0.5 });
    release.resolve();
    await settled.promise;
    await expect(name).toHaveValue("New independent draft");
  } finally {
    release.resolve();
  }
});

test("failed notifier creation retains the entered form for retry", async ({ page }) => {
  await page.route("**/api/v1/notifiers", async route => {
    if (route.request().method() === "POST") {
      await route.fulfill({ status: 400, json: { error: "Invalid URL" } });
    } else {
      await route.continue();
    }
  });
  await page.goto("/collection/notifiers");
  await page.getByRole("main").getByRole("button", { name: "Add", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Add notifier" });
  await dialog.getByLabel("Name", { exact: true }).fill("Retry notifier");
  await dialog.getByLabel("URL", { exact: true }).fill("https://example.invalid/notifier");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(page.getByText("Could not add the notifier", { exact: false })).toBeVisible();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByLabel("Name", { exact: true })).toHaveValue("Retry notifier");
  await expect(dialog.getByLabel("URL", { exact: true })).toHaveValue("https://example.invalid/notifier");
});

test("cancelled tag creation starts empty", async ({ page }) => {
  await page.goto("/tags");
  await page.getByRole("heading", { name: "Tags", exact: true }).waitFor();
  const openTag = async () => {
    await page.getByRole("button", { name: "Add", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Tag" }).click();
  };
  await openTag();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Tag name").fill("Discard tag");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await openTag();
  await expect(dialog.getByLabel("Tag name")).toHaveValue("");
});

test("tag form focuses its name, validates bytes, and accepts one submit shortcut", async ({ page }) => {
  let submissions = 0;
  await page.route("**/api/v1/tags", async route => {
    if (route.request().method() !== "POST") return route.continue();
    submissions++;
    return route.fulfill({ status: 400, json: { error: "Test submission" } });
  });
  await page.goto("/tags");
  await page.getByRole("button", { name: "Add", exact: true }).first().click();
  await page.getByRole("menuitem", { name: "Tag" }).click();
  const dialog = page.getByRole("dialog");
  const name = dialog.getByLabel(/^Tag name/);
  const description = dialog.getByLabel(/^Tag description/);
  await expect(name).toBeFocused();
  await expect(description).toHaveAttribute("maxlength", "1000");
  // The limit counts bytes, as the server does.
  await name.fill("é".repeat(127) + "a");
  expect(await name.evaluate(element => (element as HTMLInputElement).checkValidity())).toBe(true);
  await name.fill("é".repeat(128));
  expect(await name.evaluate(element => (element as HTMLInputElement).checkValidity())).toBe(false);
  await expect(dialog.getByText("256/255")).toBeVisible();
  await name.fill("One submission");
  expect(await name.evaluate(element => (element as HTMLInputElement).checkValidity())).toBe(true);
  await description.dispatchEvent("keydown", { key: "Enter", ctrlKey: true, isComposing: true });
  await description.dispatchEvent("keydown", { key: "Enter", ctrlKey: true, repeat: true });
  await description.dispatchEvent("keydown", { key: "Enter", metaKey: true });
  await expect.poll(() => submissions).toBe(1);
});

test("an invite response from a dismissed dialog cannot close its replacement", async ({ page }) => {
  let submissions = 0;
  let release!: () => void;
  const held = new Promise<void>(resolve => {
    release = resolve;
  });
  await page.route("**/api/v1/groups/invitations", async route => {
    if (route.request().method() !== "POST") return route.continue();
    submissions++;
    await held;
    return route.fulfill({
      status: 201,
      json: { id: "invite-fixture", token: "stale-invite", uses: 1, expiresAt: "2099-01-01" },
    });
  });
  await page.goto("/collection/invites");
  const inviteButton = page.getByRole("button", { name: "Add invite", exact: true });
  const dialog = page.getByRole("dialog", { name: "Add invite" });
  try {
    await inviteButton.click();
    const uses = dialog.getByRole("spinbutton");
    const submit = dialog.getByRole("button", { name: "Add", exact: true });
    await uses.fill("1.5");
    expect(await uses.evaluate(element => (element as HTMLInputElement).checkValidity())).toBe(false);
    await uses.fill("2");
    await submit.click();
    await expect.poll(() => submissions).toBe(1);
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await inviteButton.click();
    await expect(submit).toBeDisabled();
    release();
    await expect(submit).toBeEnabled();
    await expect(dialog).toBeVisible();
    await expect(page.getByText("stale-invite")).toHaveCount(0);
    expect(submissions).toBe(1);
  } finally {
    release();
  }
});

test("collection member errors and successful removal update the header and table together", async ({ page }) => {
  const self = await page.request.get("/api/v1/users/self");
  expect(self.ok()).toBeTruthy();
  const { item: user } = await self.json();
  const second = { id: "0f95dfcf-66ef-42d1-acd8-80027ae50967", name: "Another owner", email: "member@example.invalid" };
  const own = { id: user.id, name: user.name, email: user.email, role: "owner" };
  await page.route("**/api/v1/groups/all", route =>
    route.fulfill({ json: [{ id: user.defaultGroupId, name: "Home" }] })
  );
  let fail = true;
  await page.route("**/api/v1/groups/members", route => {
    expect(route.request().headers()["x-tenant"]).toBe(user.defaultGroupId);
    return fail
      ? route.fulfill({ status: 500, json: { error: "Membership is unavailable" } })
      : route.fulfill({ json: [own, { ...second, role: "owner" }] });
  });
  await page.route(`**/api/v1/groups/members/${second.id}`, route => {
    expect(route.request().headers()["x-tenant"]).toBe(user.defaultGroupId);
    return route.fulfill({ status: 204 });
  });
  await page.goto("/collection/members");
  await expect(page.getByRole("alert").filter({ hasText: "Membership is unavailable" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^(Delete|Leave) collection$/ })).toHaveCount(0);
  fail = false;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  // In the header, and in the row of one's own name.
  await expect(page.getByRole("button", { name: "Leave collection" })).toHaveCount(2);
  const ownRow = page.getByRole("row").filter({ hasText: user.email });
  await expect(ownRow.getByRole("button", { name: "Leave collection" })).toBeEnabled();

  const otherRow = page.getByRole("row", { name: /Another owner/ });
  await otherRow.getByRole("button", { name: "Remove Another owner" }).click();
  await page.getByRole("button", { name: "Remove member" }).click();
  await expect(otherRow).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^(Delete|Leave) collection$/ })).toHaveCount(0);
  // The last owner cannot leave.
  await expect(ownRow).toContainText("Owner");
  await expect(ownRow.getByRole("button")).toHaveCount(0);
});

test("the mounted member list ignores an earlier collection's response", async ({ page }) => {
  const self = await page.request.get("/api/v1/users/self");
  expect(self.ok()).toBeTruthy();
  const { item: user } = await self.json();
  const collectionName = `Members Fixture ${Date.now()}`;
  const created = await page.request.post("/api/v1/groups", { data: { name: collectionName } });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const original = user.defaultGroupId;
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  const requested: string[] = [];
  const owner = { id: user.id, name: user.name, email: user.email, role: "owner" };
  const oldMember = {
    id: "0f95dfcf-66ef-42d1-acd8-80027ae50967",
    name: "Earlier Member",
    email: "earlier@example.invalid",
    role: "user",
  };
  await page.route("**/api/v1/groups/members", async route => {
    const tenant = route.request().headers()["x-tenant"] ?? "";
    requested.push(tenant);
    if (tenant === original) {
      await held;
      return route.fulfill({ json: [owner, oldMember] }).catch(() => undefined);
    }
    expect(tenant).toBe(id);
    return route.fulfill({ headers: { "X-HB-Cache": "hit" }, json: [owner] });
  });
  await page.route("**/api/v1/groups", route =>
    route.request().method() === "POST" ? route.fulfill({ status: 201, json: { id } }) : route.fallback()
  );
  try {
    await page.goto("/collection/members");
    await expect.poll(() => requested).toContain(original);
    await page.evaluate(tenant => {
      const key = "homebox/active-collection";
      const oldValue = sessionStorage.getItem(key);
      sessionStorage.setItem(key, tenant);
      window.dispatchEvent(
        new StorageEvent("storage", { key, oldValue, newValue: tenant, storageArea: sessionStorage })
      );
    }, id);
    await reloadCollections(page);
    await expect.poll(() => requested).toContain(id);
    await expect(page.getByRole("row").filter({ hasText: user.email })).toBeVisible();
    release();
    await expect(page.getByText(oldMember.name, { exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /^(Delete|Leave) collection$/ })).toHaveCount(0);
  } finally {
    release();
    const response = await page.request.delete("/api/v1/groups", { headers: { "X-Tenant": id } });
    expect(response.ok(), await response.text()).toBeTruthy();
  }
});

test("used and expired collection invites hide and the one-time warning follows live tokens", async ({ page }) => {
  const token = "fixture-visible-invite";
  let tokenWasLogged = false;
  page.on("console", message => {
    if (message.text().includes(token)) tokenWasLogged = true;
  });
  let fail = true;
  const expiry = Date.now() + 60_000;
  await page.clock.install();
  await page.route("**/api/v1/groups/invitations", async route => {
    if (route.request().method() === "POST") {
      return route.fulfill({ status: 201, json: { id: "new", token, uses: 1, expiresAt: new Date(expiry) } });
    }
    return fail
      ? route.fulfill({ status: 500, json: { error: "Invite list is unavailable" } })
      : route.fulfill({
          json: [
            { id: "used", uses: 0, expiresAt: "2099-01-01T00:00:00Z" },
            { id: "expired", uses: 1, expiresAt: "2020-01-01T00:00:00Z" },
          ],
        });
  });
  await page.goto("/collection/invites");
  await expect(page.getByRole("alert").filter({ hasText: "Invite list is unavailable" })).toBeVisible();
  await expect(page.getByText("No invites", { exact: true })).toHaveCount(0);
  fail = false;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(page.getByText("No invites", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Add invite", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Add", exact: true }).click();
  const warning = page.getByText(/Invite tokens are only shown once/);
  await expect(warning).toBeVisible();
  await expect(page.getByText(token, { exact: true })).toBeVisible();
  await page.clock.fastForward(60_100);
  await expect(warning).toHaveCount(0);
  await expect(page.getByText("No invites", { exact: true })).toBeVisible();
  expect(tokenWasLogged).toBe(false);
});

test("a live invitation refresh retires an omitted local token", async ({ page }) => {
  const token = "fixture-omitted-invite";
  let cache = true;
  let finished = 0;
  await page.route("**/api/v1/groups/invitations", route => {
    if (route.request().method() === "POST") {
      return route.fulfill({ status: 201, json: { id: "omitted", token, uses: 1, expiresAt: null } });
    }
    finished++;
    return route.fulfill({ headers: cache ? { "X-HB-Cache": "hit" } : {}, json: [] });
  });
  await page.goto("/collection/invites");
  await page.getByRole("button", { name: "Add invite", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Add", exact: true }).click();
  const displayedToken = page.getByText(token, { exact: true });
  await expect(displayedToken).toBeVisible();
  const beforeRefresh = finished;
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect.poll(() => finished).toBeGreaterThan(beforeRefresh);
  await expect(page.getByRole("button", { name: "Add invite", exact: true })).toBeEnabled();
  await expect(displayedToken).toBeVisible();
  cache = false;
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(displayedToken).toHaveCount(0);
  await expect(page.getByText("No invites", { exact: true })).toBeVisible();
});

test("collection search reports no match and Enter selects the filtered collection", async ({ page }) => {
  const collectionName = `Selector Fixture ${Date.now()}`;
  const created = await page.request.post("/api/v1/groups", { data: { name: collectionName } });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  try {
    await page.goto("/home");
    const trigger = page.getByRole("combobox", { name: "Select collection", exact: true });
    await trigger.click();
    const search = page.getByPlaceholder(/Search collections/i);
    await expect(page.getByRole("option", { selected: true })).toHaveCount(1);
    await expect(page.getByRole("button", { name: "Add collection" })).toBeVisible();
    await search.fill("a collection that does not exist");
    await expect(page.getByText("No collection found")).toBeVisible();
    await search.fill(" ");
    await expect(page.getByRole("option", { name: collectionName })).toBeVisible();
    await search.fill(collectionName);
    await search.press("Enter");
    await expect(trigger).toContainText(collectionName);
  } finally {
    const deleted = await page.request.delete("/api/v1/groups", { headers: { "X-Tenant": id } });
    expect(deleted.ok(), await deleted.text()).toBeTruthy();
  }
});

test("version warning ignores invalid and dismissed versions, then shows a newer release", async ({ page }) => {
  let latest = "not-a-version";
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    const status = await response.json();
    await route.fulfill({
      response,
      json: { ...status, build: { ...status.build, version: "0.17.0" }, latest: { version: latest } },
    });
  });
  const alert = page.getByRole("alertdialog");
  await page.goto("/home");
  await expect(page.getByRole("heading", { name: "Home", exact: true })).toBeVisible();
  await expect(alert).toHaveCount(0);
  latest = "v0.18.0";
  await page.reload();
  await expect(alert).toContainText(latest);
  await alert.getByRole("button", { name: "Dismiss" }).click();
  await expect(alert).toBeHidden();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Home", exact: true })).toBeVisible();
  await expect(alert).toHaveCount(0);
  latest = "v0.19.0";
  await page.reload();
  await expect(alert).toContainText(latest);
});

test("cancelled entity type creation starts empty", async ({ page }) => {
  await page.goto("/collection/entity-types");
  const create = page.getByRole("main").getByRole("button", { name: "Add", exact: true });
  await create.click();
  const dialog = page.getByRole("dialog", { name: "Add item type" });
  // The accessible name includes the live character count; role matching
  // normalizes the whitespace around the label's separate spans.
  const name = dialog.getByRole("textbox", { name: /^Name\b/ });
  await name.fill("Discard type");
  await expect(name).toHaveValue("Discard type");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await create.click();
  await expect(name).toHaveValue("");
});

test("reports a failed clipboard fallback without blaming HTTP on localhost", async ({ page }) => {
  const created = await page.request.post("/api/v1/entities", {
    data: { name: "Clipboard fixture", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  await page.addInitScript(() => {
    let attempts = 0;
    Object.defineProperty(navigator, "clipboard", {
      value: {
        async writeText() {
          if (++attempts > 1) throw new Error("Clipboard unavailable");
        },
      },
    });
    document.execCommand = () => false;
  });

  await page.goto("/item/" + id);
  const overview = page.getByRole("tabpanel").filter({
    has: page.getByRole("heading", { name: "Details", exact: true }),
  });
  const button = overview.getByRole("button", { name: "Copy to clipboard", exact: true }).first();
  await button.click();
  await expect(button.locator("[data-copied]")).toHaveAttribute("data-copied", "true");
  await button.click();
  const failure = page.getByRole("alertdialog");
  await expect(failure).toContainText("Failed to copy text to clipboard");
  await expect(failure).not.toContainText("HTTPS is required");
});

test("cached collection count cannot authorize deletion with live membership", async ({ page }) => {
  const response = await page.request.get("/api/v1/users/self");
  const { item: user } = await response.json();
  await page.route("**/api/v1/groups/all", route =>
    route.fulfill({
      headers: { "X-HB-Cache": "hit" },
      json: [
        { id: user.defaultGroupId, name: "Home" },
        {
          id: "a6f5f1c5-fe9d-4d7e-b946-44b4b6ba8c00",
          name: "Cached collection",
        },
      ],
    })
  );
  await page.route("**/api/v1/groups/members", route =>
    route.fulfill({
      json: [{ id: user.id, name: user.name, email: user.email, role: "owner" }],
    })
  );
  await page.goto("/collection/members");
  await expect(page.getByRole("row").filter({ hasText: user.email })).toBeVisible();
  await expect(page.getByRole("button", { name: /^(Delete|Leave) collection$/ })).toHaveCount(0);
});

test("duplicate settings retain the current prefix and preserve trailing spaces in item requests", async ({ page }) => {
  const created = await page.request.post("/api/v1/entities", {
    data: { name: "Duplicate settings fixture", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  await page.goto("/profile?tab=adding");
  const profile = page.getByRole("tabpanel", { name: "Adding items" });
  const profileSwitch = profile.getByRole("switch", {
    name: "Enable custom prefix",
  });
  if (!(await profileSwitch.isChecked())) await profileSwitch.click();
  await profile.getByRole("textbox", { name: "Copy prefix" }).fill("PROFILE ");
  await profileSwitch.click();
  await expect(profile.getByRole("textbox", { name: "Copy prefix" })).toBeDisabled();
  await profileSwitch.click();
  await expect(profile.getByRole("textbox", { name: "Copy prefix" })).toHaveValue("PROFILE ");

  await page.route(`**/api/v1/entities/${id}/duplicate`, route =>
    route.fulfill({ status: 400, json: { error: "test stop" } })
  );
  await page.goto("/item/" + id);
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Duplicate", exact: true }).click({ modifiers: ["Shift"] });
  const draft = page.getByRole("dialog");
  const prefixSwitch = draft.getByRole("switch", {
    name: "Enable custom prefix",
  });
  if (!(await prefixSwitch.isChecked())) await prefixSwitch.click();
  const prefix = draft.getByRole("textbox", { name: "Copy prefix" });
  await draft
    .locator("label")
    .filter({ hasText: /^Copy prefix$/ })
    .click();
  await expect(prefix).toBeFocused();
  await prefix.fill("DUP ");
  const submitted = page.waitForRequest(request => request.url().endsWith("/" + id + "/duplicate"));
  await draft.getByRole("button", { name: "Duplicate", exact: true }).click();
  expect((await submitted).postDataJSON().copyPrefix).toBe("DUP ");
});

test("collection recovery preserves a surviving selection made during the reload", async ({ page }) => {
  const { item: user } = await (await page.request.get("/api/v1/users/self")).json();
  const create = async (name: string) => {
    const response = await page.request.post("/api/v1/groups", { data: { name } });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const survivor = await create("Selected survivor");
  const alternate = await create("First survivor");
  let release = () => {};
  const hold = new Promise<void>(resolve => (release = resolve));
  let deleted = false;
  let recovering = false;
  await page.route("**/api/v1/groups/all", async route => {
    if (deleted) {
      recovering = true;
      await hold;
    }
    const groups = [
      { id: alternate, name: "First survivor" },
      { id: survivor, name: "Selected survivor" },
    ];
    if (!deleted) groups.unshift({ id: user.defaultGroupId, name: "Initial collection" });
    await route.fulfill({ json: groups });
  });
  await page.route("**/api/v1/groups/members", route =>
    route.fulfill({ json: [{ id: user.id, name: user.name, email: user.email, role: "owner" }] })
  );
  await page.route("**/api/v1/groups", async route => {
    if (route.request().method() !== "DELETE") return route.fallback();
    deleted = true;
    return route.fulfill({ status: 204 });
  });

  try {
    await page.goto("/collection/members");
    const action = page.getByRole("button", { name: "Delete collection" });
    await expect(action).toBeEnabled();
    await page.evaluate(() => (document.body.dataset.recoveryFixture = "current-document"));
    await action.click();
    await page.getByRole("button", { name: "Delete collection" }).click();
    await expect.poll(() => recovering).toBe(true);
    await page.evaluate(tenant => {
      const key = "homebox/active-collection";
      const oldValue = sessionStorage.getItem(key);
      sessionStorage.setItem(key, tenant);
      window.dispatchEvent(
        new StorageEvent("storage", { key, oldValue, newValue: tenant, storageArea: sessionStorage })
      );
    }, survivor);
    release();
    await expect(page.getByRole("combobox", { name: "Select collection", exact: true })).toContainText(
      "Selected survivor"
    );
    await expect(page.locator("body")).toHaveAttribute("data-recovery-fixture", "current-document");
  } finally {
    release();
    for (const collection of [survivor, alternate]) {
      const response = await page.request.delete("/api/v1/groups", { headers: { "X-Tenant": collection } });
      expect(response.ok()).toBeTruthy();
    }
  }
});

test("maintenance uses completed calendar months and preserves rows during a failed refresh", async ({ page }) => {
  const item = await page.request.post("/api/v1/entities", {
    data: { name: "Maintenance figures fixture", quantity: 1 },
  });
  expect(item.ok()).toBeTruthy();
  const { id } = await item.json();
  const rows = [
    { name: "First January service", completedDate: "2025-01-03", cost: "60" },
    { name: "Second January service", completedDate: "2025-01-10", cost: "60" },
    { name: "February service", completedDate: "2025-02-04", cost: "60" },
  ].map((row, index) => ({
    ...row,
    id: `fixture-${index}`,
    itemID: id,
    countsAsSpend: true,
    effectiveStatus: "completed",
    scheduledDate: "",
    description: "",
    today: "2025-04-01",
  }));
  let fail = false;
  await page.route(`**/api/v1/entities/${id}/maintenance?*`, route => {
    const status = new URL(route.request().url()).searchParams.get("status");
    if (fail && status === "both") return route.fulfill({ status: 503, json: { error: "unavailable" } });
    return route.fulfill({ json: status === "scheduled" ? [] : rows });
  });
  await page.goto(`/item/${id}/maintenance`);
  await expect(page.getByTestId("maintenance-urgency-completed")).toContainText("3");
  await expect(page.getByText("Add your first entry")).toHaveCount(0);
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  await expect(page.getByText("First January service")).toBeVisible();
  await expect(page.getByText("Monthly average", { exact: true }).locator("../..")).toContainText("90");
  fail = true;
  await page.getByRole("button", { name: "Scheduled", exact: true }).click();
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(page.getByTestId("maintenance-urgency-completed")).toHaveCount(0);
  await expect(page.getByText("First January service")).toBeVisible();
});

test("insurance coverage follows the mounted collection selection", async ({ page }) => {
  const { item: user } = await (await page.request.get("/api/v1/users/self")).json();
  const created = await page.request.post("/api/v1/groups", { data: { name: "Current coverage" } });
  expect(created.ok()).toBeTruthy();
  const { id: alternate } = await created.json();
  const calls: string[] = [];
  let release = () => {};
  const hold = new Promise<void>(resolve => (release = resolve));
  await page.route("**/api/v1/groups/all", route =>
    route.fulfill({
      json: [
        { id: user.defaultGroupId, name: "Initial coverage" },
        { id: alternate, name: "Current coverage" },
      ],
    })
  );
  await page.route("**/api/v1/groups", route =>
    route.request().method() === "POST" ? route.fulfill({ status: 201, json: { id: alternate } }) : route.fallback()
  );
  await page.route("**/api/v1/coverage", async route => {
    const scope = route.request().headers()["x-tenant"];
    calls.push(scope ?? "");
    if (scope === user.defaultGroupId) await hold;
    await route
      .fulfill({
        json: {
          items: [
            {
              id: scope,
              name: scope === alternate ? "Current coverage fixture" : "Stale coverage fixture",
              insured: true,
              quantity: 1,
              value: 50,
              lifetimeWarranty: false,
              warrantyExpires: "",
            },
          ],
        },
      })
      .catch(() => undefined);
  });

  try {
    await page.goto("/insurance");
    await expect.poll(() => calls).toContain(user.defaultGroupId);
    await page.evaluate(tenant => {
      const key = "homebox/active-collection";
      const oldValue = sessionStorage.getItem(key);
      sessionStorage.setItem(key, tenant);
      window.dispatchEvent(
        new StorageEvent("storage", { key, oldValue, newValue: tenant, storageArea: sessionStorage })
      );
    }, alternate);
    await reloadCollections(page);
    await expect.poll(() => calls).toContain(alternate);
    await expect(page.getByText("Current coverage fixture")).toBeVisible();
    release();
    await expect(page.getByText("Stale coverage fixture")).toHaveCount(0);
  } finally {
    release();
    const response = await page.request.delete("/api/v1/groups", { headers: { "X-Tenant": alternate } });
    expect(response.ok()).toBeTruthy();
  }
});

test("maintenance creation retries only the definitively rejected target", async ({ page }) => {
  const targets: string[] = [];
  const search = `Maintenance batch retry ${crypto.randomUUID()}`;
  for (const suffix of ["saved", "rejected", "unknown"]) {
    const response = await page.request.post("/api/v1/entities", {
      data: { name: `${search} ${suffix}`, quantity: 1 },
    });
    expect(response.ok()).toBeTruthy();
    targets.push((await response.json()).id);
  }
  const [saved, rejected, unknown] = targets;
  const writes: string[] = [];
  await page.route(/\/api\/v1\/entities\/[^/]+\/maintenance$/, route => {
    if (route.request().method() !== "POST") return route.fallback();
    const id = new URL(route.request().url()).pathname.split("/").at(-2)!;
    expect(route.request().headers()["x-tenant"]).toBeTruthy();
    const attempts = writes.filter(target => target === id).length;
    writes.push(id);
    if (id === unknown) return route.fulfill({ status: 500, json: { error: "Could not confirm" } });
    if (id === rejected && attempts === 0) return route.fulfill({ status: 400, json: { error: "Please retry" } });
    return route.fulfill({ status: 201, json: { id: crypto.randomUUID() } });
  });
  await page.goto("/search?q=" + encodeURIComponent(search));
  const table = page.getByRole("table");
  const selections = table.getByRole("checkbox", { name: "Select row" });
  // The first settings that arrive for an account reset the view of a new browser.
  await expect(async () => {
    await page.getByRole("button", { name: "Table", exact: true }).click();
    await page.waitForFunction(() => !!localStorage.getItem("homebox/preferences/owner"), null, { timeout: 2000 });
    await expect(selections).toHaveCount(3, { timeout: 1000 });
  }).toPass();
  for (const checkbox of await selections.all()) await checkbox.click();
  await page.getByRole("region", { name: "Selected items" }).getByRole("button", { name: "More" }).click();
  await page.getByRole("menuitem", { name: "Add maintenance entry" }).click();
  const dialog = page.getByRole("dialog", { name: "Add entry" });
  await dialog.getByLabel("Entry name").fill("Maintenance retry test");
  await dialog.getByLabel("Estimated cost", { exact: true }).fill("2 invalid");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog.getByRole("alert").filter({ hasText: "valid decimal" })).toBeVisible();
  await expect(dialog.getByText("Enter a completed date or a scheduled date.")).toBeVisible();
  expect(writes).toHaveLength(0);
  await pickMiddleOfMonth(dialog.getByRole("textbox", { name: "Scheduled date", exact: true }));
  await dialog.getByLabel("Estimated cost", { exact: true }).fill(" 2.50 ");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog.getByRole("alert")).toContainText("Could not confirm");
  expect(writes.toSorted()).toEqual([saved, rejected, unknown].toSorted());
  await dialog.getByRole("button", { name: "Retry", exact: true }).click();
  await expect.poll(() => writes.length).toBe(4);
  expect(writes.at(-1)).toBe(rejected);
  await expect(dialog.getByRole("button", { name: "Retry", exact: true })).toBeDisabled();
  await expect(dialog.getByRole("alert")).toContainText("Could not confirm");
  await expect(dialog).toBeVisible();
});

test("a dispatched maintenance response cannot close a reopened editor", async ({ page }) => {
  const response = await page.request.post("/api/v1/entities", {
    data: { name: "Maintenance invocation fixture", quantity: 1 },
  });
  expect(response.ok()).toBeTruthy();
  const { id } = await response.json();
  const dispatched = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const answered = Promise.withResolvers<void>();
  await page.route(`**/api/v1/entities/${id}/maintenance`, async route => {
    if (route.request().method() !== "POST") return route.fallback();
    dispatched.resolve();
    await release.promise;
    await route.fulfill({ status: 201, json: { id: crypto.randomUUID() } }).catch(() => undefined);
    answered.resolve();
  });

  try {
    await page.goto(`/item/${id}/maintenance`);
    const add = page.getByRole("main").getByRole("button", { name: "Add", exact: true });
    await add.click();
    const dialog = page.getByRole("dialog", { name: "Add entry" });
    await dialog.getByLabel("Entry name").fill("First invocation");
    await pickMiddleOfMonth(dialog.getByRole("textbox", { name: "Scheduled date", exact: true }));
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    await dispatched.promise;
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await add.click();
    await dialog.getByLabel("Entry name").fill("Second invocation");
    release.resolve();
    await answered.promise;
    await expect(dialog.getByLabel("Entry name")).toHaveValue("Second invocation");
    await expect(dialog.getByRole("button", { name: "Add", exact: true })).toBeEnabled();
  } finally {
    release.resolve();
  }
});

test("maintenance edits preserve stored costs formatted in exponent notation", async ({ page }) => {
  const response = await page.request.post("/api/v1/entities", {
    data: { name: "Existing maintenance cost fixture", quantity: 1 },
  });
  expect(response.ok()).toBeTruthy();
  const { id } = await response.json();
  const created = await page.request.post(`/api/v1/entities/${id}/maintenance`, {
    data: {
      name: "Small stored cost",
      description: "",
      scheduledDate: "2025-01-01",
      completedDate: "",
      cost: "0.0000001",
    },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const entry = await created.json();
  expect(entry.cost).toBe("1e-7");
  await page.goto(`/item/${id}/maintenance`);
  const row = page.locator("div").filter({ has: page.getByText("Small stored cost", { exact: true }) });
  await row.getByRole("button", { name: "Edit", exact: true }).first().click();
  const dialog = page.getByRole("dialog", { name: "Edit entry" });
  await expect(dialog.getByLabel("Cost", { exact: true })).toHaveValue("1e-7");
  await dialog.getByLabel("Entry name").fill("Renamed small stored cost");
  await dialog.getByRole("button", { name: "Save", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText("Renamed small stored cost", { exact: true })).toBeVisible();
});

test("template updates preserve typed custom fields and submit numeric quantity once", async ({ page }) => {
  const response = await page.request.post("/api/v1/templates", {
    data: {
      name: "Typed template fixture",
      defaultQuantity: 1,
      fields: [
        { name: "Counter", type: "number", numberValue: 0 },
        { name: "Confirmed", type: "boolean", booleanValue: false },
        { name: "Recorded", type: "time", timeValue: "2025-04-02T03:04:05+02:00" },
        { name: "Description", type: "text", textValue: "typed fixture text" },
      ],
    },
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const { id } = await response.json();
  const initial = await (await page.request.get(`/api/v1/templates/${id}`)).json();
  const held = Promise.withResolvers<void>();
  const submissions: (typeof initial)[] = [];
  await page.route(`**/api/v1/templates/${id}`, async route => {
    if (route.request().method() !== "PUT") return route.fallback();
    submissions.push(route.request().postDataJSON());
    await held.promise;
    await route.continue();
  });

  try {
    await page.goto(`/template/${id}`);
    const numberDefinition = page
      .locator("dt")
      .filter({ hasText: /^Counter$/ })
      .locator("..");
    await expect(numberDefinition.locator("dd")).toHaveText("0");
    await expect(
      page
        .locator("dt")
        .filter({ hasText: /^Confirmed$/ })
        .locator("..")
        .locator("dd")
    ).toHaveText("No");
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Edit template" });
    await expect(dialog.getByRole("combobox", { name: "Default location" })).toBeVisible();
    await dialog.getByLabel("Quantity").fill("0.25");
    const submit = dialog.getByRole("button", { name: "Save", exact: true });
    await submit.click();
    await expect.poll(() => submissions.length).toBe(1);
    await expect(submit).toBeDisabled();
    await submit.evaluate(button => (button as HTMLButtonElement).form?.requestSubmit());
    expect(submissions).toHaveLength(1);
    const [patch] = submissions;
    expect(patch.defaultQuantity).toBe(0.25);
    for (const key of ["number", "boolean", "time", "text"]) {
      const original = initial.fields.find((field: { type: string }) => field.type === key);
      expect(patch.fields.find((field: { type: string }) => field.type === key)).toMatchObject({
        id: original.id,
        type: original.type,
        textValue: original.textValue,
        numberValue: original.numberValue ?? 0,
        booleanValue: original.booleanValue ?? false,
        timeValue: original.timeValue ?? null,
      });
    }
    held.resolve();
    await expect(dialog).toBeHidden();
    const stored = await (await page.request.get(`/api/v1/templates/${id}`)).json();
    expect(stored.defaultQuantity).toBe(0.25);
    expect(stored.fields).toEqual(initial.fields);

    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await dialog.locator('input[type="date"]').fill("2025-04-03");
    await dialog.getByRole("spinbutton", { name: "Default value" }).fill("");
    await dialog.getByRole("switch", { name: "Default value" }).click();
    await submit.click();
    await expect(dialog).toBeHidden();
    const changed = await (await page.request.get(`/api/v1/templates/${id}`)).json();
    expect(changed.fields.find((field: { type: string }) => field.type === "time").timeValue).toBe(
      "2025-04-03T00:00:00Z"
    );
    expect(changed.fields.find((field: { type: string }) => field.type === "number").numberValue).toBe(0);
    expect(changed.fields.find((field: { type: string }) => field.type === "boolean").booleanValue).toBe(true);
  } finally {
    held.resolve();
    await page.request.delete(`/api/v1/templates/${id}`);
  }
});

test("tag search preserves rejected text and selects only real catalog entries", async ({ page }) => {
  const tag = await page.request.post("/api/v1/tags", {
    data: { name: "Tag chooser fixture", description: "", color: "", icon: "" },
  });
  expect(tag.ok()).toBeTruthy();
  const { id } = await tag.json();
  const calls: string[] = [];
  let templatePosts = 0;
  await page.route("**/api/v1/templates", route => {
    if (route.request().method() !== "POST") return route.fallback();
    templatePosts++;
    return route.fulfill({ status: 400, json: { error: "Unexpected template submission" } });
  });
  await page.route("**/api/v1/tags", route => {
    if (route.request().method() !== "POST") return route.fallback();
    const { name } = route.request().postDataJSON();
    calls.push(name);
    if (calls.length === 1) return route.fulfill({ status: 400, json: { error: "Rejected tag" } });
    return route.fulfill({
      status: 201,
      json: { id: crypto.randomUUID(), name, description: "", color: "", icon: "" },
    });
  });

  try {
    await page.goto("/templates");
    await page.getByRole("main").getByRole("button", { name: "Add", exact: true }).click();
    await page.getByRole("dialog").getByLabel("Template name").fill("This template must stay a draft");
    const field = page.getByPlaceholder("Select tags");
    await field.fill(id);
    await field.press("Enter");
    await expect(field).toHaveValue(id);
    expect(calls).toHaveLength(0);
    expect(templatePosts).toBe(0);
    await field.fill("unmatched");
    await field.press(",");
    await expect(field).toHaveValue("unmatched,");
    await field.press("Escape");
    await expect(page.getByRole("option", { name: "Add unmatched," })).toHaveCount(0);
    await field.click();
    await expect(page.getByRole("option", { name: "Add unmatched," })).toBeVisible();
    await field.fill("  Retry scoped tag  ");
    await page.getByRole("option", { name: "Add Retry scoped tag" }).click();
    await expect(page.getByText("Could not add the tag", { exact: false })).toBeVisible();
    await expect(field).toHaveValue("  Retry scoped tag  ");
    await field.click();
    await page.getByRole("option", { name: "Add Retry scoped tag" }).click();
    await expect(field).toHaveValue("");
    await expect(page.getByText("Retry scoped tag", { exact: true })).toBeVisible();
    expect(calls).toEqual(["Retry scoped tag", "Retry scoped tag"]);
    expect(templatePosts).toBe(0);
    await field.fill("Tag chooser fixture");
    await field.press("ArrowDown");
    await field.press("Enter");
    await expect(page.getByText("Tag chooser fixture", { exact: true })).toBeVisible();
  } finally {
    await page.request.delete(`/api/v1/tags/${id}`);
  }
});

test("passkey status failure keeps listed credentials and blocks changes until retry", async ({ page }) => {
  let failStatus = true;
  let begins = 0;
  await page.route("**/api/v1/status", async route => {
    if (failStatus && new URL(page.url()).pathname === "/profile") {
      return route.fulfill({ status: 500, json: { error: "Status fixture unavailable" } });
    }
    const response = await route.fetch();
    const body = await response.json();
    return route.fulfill({ response, json: { ...body, demo: false, passkeys: { enabled: true, initialized: true } } });
  });
  await page.route("**/api/v1/users/self/passkeys", route =>
    route.fulfill({
      json: [{ id: "passkey-fixture", name: "Existing passkey fixture", createdAt: "2025-05-01T00:00:00Z" }],
    })
  );
  await page.route("**/api/v1/users/self/passkeys/register/begin", route => {
    begins++;
    return route.fulfill({ status: 400, json: { error: "Fixture blocks registration" } });
  });
  await page.goto("/profile");
  await expect(page.getByText("Existing passkey fixture")).toBeVisible();
  const alert = page.getByRole("alert").filter({ hasText: "Could not load passkeys." });
  await expect(alert).toBeVisible();
  await expect(page.getByTestId("add-passkey-button")).toBeDisabled();
  await expect(page.getByTestId("passkey-delete-button")).toBeDisabled();

  failStatus = false;
  await alert.getByRole("button", { name: "Retry" }).click();
  await expect(page.getByTestId("passkey-delete-button")).toBeEnabled();
  await page.getByTestId("add-passkey-button").click();
  await page.getByTestId("passkey-name-input").locator("input").fill("🧰".repeat(64));
  await page.getByTestId("passkey-submit-button").click();
  await expect(page.getByRole("dialog").getByRole("alert")).toContainText("255 UTF-8 bytes");
  expect(begins).toBe(0);
});

test("federated credential form keeps a literal claim key and rejects trimmed duplicate keys", async ({ page }) => {
  const issuer = "https://fixture-issuer.example.test";
  const submissions: unknown[] = [];
  await page.route("**/api/v1/users/self/federated-credentials/config", route =>
    route.fulfill({ json: { enabled: true, allowedIssuers: [issuer] } })
  );
  await page.route("**/api/v1/users/self/federated-credentials", route => {
    if (route.request().method() === "GET") return route.fulfill({ json: [] });
    const data = route.request().postDataJSON();
    submissions.push(data);
    return route.fulfill({ status: 400, json: { error: "Do not persist fixture" } });
  });
  await page.goto("/profile?tab=api");
  await page.getByRole("button", { name: "Add federated credential" }).click();
  const dialog = page.getByRole("dialog", { name: "Add federated credential" });
  await dialog.getByRole("textbox", { name: /^Name\b/ }).fill("Claim fixture");
  await dialog.getByRole("textbox", { name: /^Subject\b/ }).fill("fixture subject");
  const add = dialog.getByRole("button", { name: "Add condition" });
  await add.click();
  await add.click();
  const keys = dialog.getByRole("textbox", { name: "Claim", exact: true });
  const values = dialog.getByRole("textbox", { name: "Value", exact: true });
  await keys.nth(0).fill("__proto__");
  await keys.nth(1).fill(" __proto__ ");
  await values.nth(0).fill(" exact value ");
  await values.nth(1).fill("second value");
  await expect(dialog.getByRole("alert")).toContainText("Enter each claim key only once.");
  const submit = dialog.locator('button[type="submit"]');
  await expect(submit).toBeDisabled();
  expect(submissions).toHaveLength(0);
  await keys.nth(1).fill("another");
  await submit.click();
  await expect.poll(() => submissions.length).toBe(1);
  const payload = submissions[0] as { claimConditions: Record<string, string> };
  expect(Object.hasOwn(payload.claimConditions, "__proto__")).toBe(true);
  expect(payload.claimConditions["__proto__"]).toBe(" exact value ");
  expect(payload.claimConditions.another).toBe("second value");
});
