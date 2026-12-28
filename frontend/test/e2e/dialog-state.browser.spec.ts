import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test.beforeEach(async ({ page }) => {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBeTruthy();
  await setSessionCookies(page, await response.json());
});

test("cancelled password change never restores typed passwords", async ({ page }) => {
  await page.goto("/profile");
  const button = page.getByRole("button", { name: "Change Password", exact: true });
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
  const create = page.getByRole("main").getByRole("button", { name: "Create", exact: true });
  await create.click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Template Name").fill("Discard me");
  await dialog.locator("#defaultInsured").click();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await create.click();
  await expect(dialog.getByLabel("Template Name")).toHaveValue("");
  await expect(dialog.locator("#defaultInsured")).toHaveAttribute("aria-checked", "false");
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
  await page.getByRole("main").getByRole("button", { name: "Create", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Create Notifier" });
  await dialog.getByLabel("Name", { exact: true }).fill("Retry notifier");
  await dialog.getByLabel("URL", { exact: true }).fill("https://example.invalid/notifier");
  await dialog.getByRole("button", { name: "Submit", exact: true }).click();
  await expect(page.getByText("Failed to create notifier", { exact: false })).toBeVisible();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByLabel("Name", { exact: true })).toHaveValue("Retry notifier");
  await expect(dialog.getByLabel("URL", { exact: true })).toHaveValue("https://example.invalid/notifier");
});

test("cancelled tag creation starts empty", async ({ page }) => {
  await page.goto("/tags");
  await page.getByRole("heading", { name: "Tags", exact: true }).waitFor();
  const openTag = async () => {
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Tag" }).click();
  };
  await openTag();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Tag Name").fill("Discard tag");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await openTag();
  await expect(dialog.getByLabel("Tag Name")).toHaveValue("");
});

test("tag form focuses its name, validates bytes, and accepts one submit shortcut", async ({ page }) => {
  let submissions = 0;
  await page.route("**/api/v1/tags", async route => {
    if (route.request().method() !== "POST") return route.continue();
    submissions++;
    return route.fulfill({ status: 400, json: { error: "Test submission" } });
  });
  await page.goto("/tags");
  await page.getByRole("button", { name: "Create", exact: true }).first().click();
  await page.getByRole("menuitem", { name: "Tag" }).click();
  const dialog = page.getByRole("dialog");
  const name = dialog.getByLabel(/^Tag Name/);
  const description = dialog.getByLabel(/^Tag Description/);
  await expect(name).toBeFocused();
  await expect(description).toHaveAttribute("maxlength", "1000");
  await name.fill("é".repeat(26));
  expect(await name.evaluate(element => (element as HTMLInputElement).checkValidity())).toBe(false);
  await expect(dialog.getByText("52/50")).toBeVisible();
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
  const inviteButton = page.getByRole("button", { name: "Create Invite", exact: true });
  const dialog = page.getByRole("dialog", { name: "Create Invite" });
  try {
    await inviteButton.click();
    const uses = dialog.getByRole("spinbutton");
    const submit = dialog.getByRole("button", { name: "Create", exact: true });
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
  await expect(page.getByRole("button", { name: "Collection action unavailable" })).toBeDisabled();
  fail = false;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(page.getByRole("button", { name: "Leave Collection" })).toBeEnabled();

  const otherRow = page.getByRole("row", { name: /Another owner/ });
  await otherRow.getByRole("button", { name: "Delete" }).click();
  await page.getByRole("button", { name: "Confirm" }).click();
  await expect(otherRow).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Collection action unavailable" })).toBeDisabled();
  await expect(
    page.getByRole("row").filter({ hasText: user.email }).getByRole("button", { name: "Delete" })
  ).toBeDisabled();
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
    const selector = page.getByRole("combobox", { name: "Select Collection", exact: true });
    await selector.click();
    await page.getByRole("button", { name: "Create New Collection" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Collection Name").fill("Reload available collections");
    await page.evaluate(tenant => {
      const key = "homebox/active-collection";
      const oldValue = sessionStorage.getItem(key);
      sessionStorage.setItem(key, tenant);
      window.dispatchEvent(
        new StorageEvent("storage", { key, oldValue, newValue: tenant, storageArea: sessionStorage })
      );
    }, id);
    await dialog.getByRole("button", { name: "Create and Add Another" }).click();
    await expect.poll(() => requested).toContain(id);
    await page.keyboard.press("Escape");
    await expect(page.getByRole("row").filter({ hasText: user.email })).toBeVisible();
    release();
    await expect(page.getByText(oldMember.name, { exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Collection action unavailable" })).toBeDisabled();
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

  await page.getByRole("button", { name: "Create Invite", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Create", exact: true }).click();
  const warning = page.getByText(/Invite tokens are only shown once/);
  await expect(warning).toBeVisible();
  await expect(page.getByText(token, { exact: true })).toBeVisible();
  await page.clock.fastForward(60_100);
  await expect(warning).toHaveCount(0);
  await expect(page.getByText("No invites", { exact: true })).toBeVisible();
  expect(tokenWasLogged).toBe(false);
});

test("collection search reports no match and Enter selects the filtered collection", async ({ page }) => {
  const collectionName = `Selector Fixture ${Date.now()}`;
  const created = await page.request.post("/api/v1/groups", { data: { name: collectionName } });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  try {
    await page.goto("/home");
    const trigger = page.getByRole("combobox", { name: "Select Collection", exact: true });
    await trigger.click();
    const search = page.getByPlaceholder(/Search collections/i);
    await expect(page.getByRole("option", { selected: true })).toHaveCount(1);
    await expect(page.getByRole("button", { name: "Create New Collection" })).toBeVisible();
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
  const create = page.getByRole("heading", { name: "Entity Types", exact: true }).locator("..").getByRole("button", {
    name: "Create",
    exact: true,
  });
  await create.click();
  const dialog = page.getByRole("dialog", { name: "Create Entity Type" });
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

test("cached collection count cannot authorize deletion with live membership", async ({
  page,
}) => {
  const response = await page.request.get("/api/v1/users/self");
  const { item: user } = await response.json();
  await page.route("**/api/v1/groups/all", (route) =>
    route.fulfill({
      headers: { "X-HB-Cache": "hit" },
      json: [
        { id: user.defaultGroupId, name: "Home" },
        {
          id: "a6f5f1c5-fe9d-4d7e-b946-44b4b6ba8c00",
          name: "Cached collection",
        },
      ],
    }),
  );
  await page.route("**/api/v1/groups/members", (route) =>
    route.fulfill({
      json: [
        { id: user.id, name: user.name, email: user.email, role: "owner" },
      ],
    }),
  );
  await page.goto("/collection/members");
  await expect(
    page.getByRole("row").filter({ hasText: user.email }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Collection action unavailable" }),
  ).toBeDisabled();
});

test("duplicate settings retain the current prefix and preserve trailing spaces in item requests", async ({
  page,
}) => {
  const created = await page.request.post("/api/v1/entities", {
    data: { name: "Duplicate settings fixture", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  await page.goto("/profile");
  await page
    .getByRole("button", { name: "Duplicate Settings", exact: true })
    .click();
  const profile = page.getByRole("dialog");
  const profileSwitch = profile.getByRole("switch", {
    name: "Enable Custom Prefix",
  });
  if (!(await profileSwitch.isChecked())) await profileSwitch.click();
  await profile.getByRole("textbox", { name: "Copy Prefix" }).fill("PROFILE ");
  await profileSwitch.click();
  await expect(
    profile.getByRole("textbox", { name: "Copy Prefix" }),
  ).toBeDisabled();
  await profileSwitch.click();
  await expect(
    profile.getByRole("textbox", { name: "Copy Prefix" }),
  ).toHaveValue("PROFILE ");
  await page.keyboard.press("Escape");

  await page.route(`**/api/v1/entities/${id}/duplicate`, (route) =>
    route.fulfill({ status: 400, json: { error: "test stop" } }),
  );
  await page.goto("/item/" + id);
  await page.getByRole("button", { name: "More actions" }).click();
  await page
    .getByRole("menuitem", { name: "Duplicate", exact: true })
    .click({ modifiers: ["Shift"] });
  const draft = page.getByRole("dialog");
  const prefixSwitch = draft.getByRole("switch", {
    name: "Enable Custom Prefix",
  });
  if (!(await prefixSwitch.isChecked())) await prefixSwitch.click();
  const prefix = draft.getByRole("textbox", { name: "Copy Prefix" });
  await draft
    .locator("label")
    .filter({ hasText: /^Copy Prefix$/ })
    .click();
  await expect(prefix).toBeFocused();
  await prefix.fill("DUP ");
  const submitted = page.waitForRequest((request) =>
    request.url().endsWith("/" + id + "/duplicate"),
  );
  await draft.getByRole("button", { name: "Duplicate", exact: true }).click();
  expect((await submitted).postDataJSON().copyPrefix).toBe("DUP ");
});
