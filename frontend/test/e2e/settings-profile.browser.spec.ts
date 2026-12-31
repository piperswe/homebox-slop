import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "../playwright";
import { reloadCollections, signIn, type Account } from "./account";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.describe.configure({ timeout: 90_000 });

const main = (page: Page) => page.getByRole("main");
const wide = { width: 1440, height: 900 };
const phone = { width: 390, height: 844 };

/** Changes the answer about the server, and holds it back until `release` if asked to. */
async function serverStatus(page: Page, change: object, held = false) {
  const release = Promise.withResolvers<void>();
  if (!held) release.resolve();
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await release.promise;
    await route.fulfill({ response, json: { ...(await response.json()), ...change } });
  });
  return release.resolve;
}

async function self(account: Account) {
  return (await account.call<{ item: { id: string; name: string; email: string } }>("get", "/users/self")).item;
}

/** Members as the server lists them, with the signed-in user first. */
async function roster(page: Page, account: Account, role: "owner" | "user", others: object[] = []) {
  const { id, name, email } = await self(account);
  await page.route("**/api/v1/groups/members", route =>
    route.fulfill({ json: [{ id, name, email, role }, ...others] })
  );
}

const ada = { id: "0f95dfcf-66ef-42d1-acd8-80027ae50967", name: "Ada", email: "ada@example.test" };

test.describe("before signing in", () => {
  test("the form for a new account starts empty, also in the demo", async ({ page }) => {
    const release = await serverStatus(page, { demo: true, allowRegistration: true }, true);
    await page.goto("/?token=fixture-invite");
    const form = page.locator("#register-form");
    await expect(form.getByRole("heading", { level: 1, name: "Create an account" })).toBeVisible();
    release();
    await expect(form.getByTestId("confirm-register-button")).toBeDisabled();
    const values = () => form.locator("input").evaluateAll(all => all.map(input => (input as HTMLInputElement).value));
    // The login form has the demo account by now.
    await page.getByTestId("login-button").click();
    const login = page.locator("#login-form");
    await expect(login.getByLabel("Email", { exact: true })).toHaveValue("demo@example.com");
    await expect(login.getByLabel("Password", { exact: true })).toHaveValue("demodemo");
    await page.getByTestId("register-button").click();
    expect(await values()).toEqual(["", "", ""]);
  });

  test("a typed email comes along, and logs in to the new account", async ({ page }) => {
    await serverStatus(page, { demo: false, allowRegistration: true });
    const sent: Record<string, string>[] = [];
    await page.route("**/api/v1/users/register", route => {
      sent.push(route.request().postDataJSON());
      return route.fulfill({ status: 204 });
    });
    await page.goto("/");
    const login = page.locator("#login-form");
    await login.getByLabel("Email", { exact: true }).fill("ada@example.test");
    // In the card with the other ways in, not somewhere below it.
    await login.getByRole("button", { name: "Create an account" }).click();
    const form = page.locator("#register-form");
    await expect(form.getByLabel("What's your email?")).toHaveValue("ada@example.test");
    await form.getByLabel("What's your name?").fill("Ada");
    await form.getByLabel("Set your password").fill("correct horse battery staple");
    await form.getByTestId("confirm-register-button").click();
    await expect(login.getByLabel("Email", { exact: true })).toHaveValue("ada@example.test");
    await expect(login.getByLabel("Password", { exact: true })).toHaveValue("");
    expect(sent).toMatchObject([{ email: "ada@example.test", name: "Ada" }]);
  });

  test("an email corrected in one form is corrected in the other", async ({ page }) => {
    await serverStatus(page, { demo: false, allowRegistration: true });
    await page.goto("/");
    const old = page.locator("#login-form").getByLabel("Email", { exact: true });
    const own = page.locator("#register-form").getByLabel("What's your email?");
    await old.fill("ada@exmaple.test");
    await page.getByTestId("register-button").click();
    await own.fill("ada@example.test");
    await page.getByTestId("login-button").click();
    await expect(old).toHaveValue("ada@example.test");
    await old.fill("grace@example.test");
    await page.getByTestId("register-button").click();
    await expect(own).toHaveValue("grace@example.test");
  });

  test("the login form gets the email that was registered, whatever is typed while the server works", async ({
    page,
  }) => {
    await serverStatus(page, { demo: false, allowRegistration: true });
    let answer = Promise.withResolvers<void>();
    await page.route("**/api/v1/users/register", async route => {
      await answer.promise;
      await route.fulfill({ status: 204 });
    });
    await page.goto("/");
    const old = page.locator("#login-form").getByLabel("Email", { exact: true });
    const form = page.locator("#register-form");
    const own = form.getByLabel("What's your email?");
    const register = async () => {
      await page.getByTestId("register-button").click();
      await own.fill("ada@example.test");
      await form.getByLabel("What's your name?").fill("Ada");
      await form.getByLabel("Set your password").fill("correct horse battery staple");
      const sent = page.waitForRequest("**/api/v1/users/register");
      await form.getByTestId("confirm-register-button").click();
      await sent;
    };
    await register();
    await own.fill("someone@example.test");
    answer.resolve();
    await expect(old).toHaveValue("ada@example.test");

    // Whoever went back already is not disturbed.
    answer = Promise.withResolvers<void>();
    await register();
    await page.getByTestId("login-button").click();
    await old.fill("grace@example.test");
    const answered = page.waitForResponse("**/api/v1/users/register");
    answer.resolve();
    await answered;
    await expect(page.getByTestId("register-button")).toBeVisible();
    await expect(page.locator("#login-form").getByRole("button", { name: "Login", exact: true })).toBeEnabled();
    await expect(old).toHaveValue("grace@example.test");

    // Nor whoever fills in the form once more, for somebody else.
    answer = Promise.withResolvers<void>();
    await register();
    await page.getByTestId("login-button").click();
    await old.fill("grace@example.test");
    await page.getByTestId("register-button").click();
    // The password was for the first one.
    await expect(form.getByLabel("Set your password")).toHaveValue("");
    await form.getByLabel("What's your name?").fill("Grace");
    await form.getByLabel("Set your password").fill("another horse battery staple");
    const late = page.waitForResponse("**/api/v1/users/register");
    answer.resolve();
    await late;
    await expect(form.getByTestId("confirm-register-button")).toBeEnabled();
    await expect(own).toHaveValue("grace@example.test");
    await expect(form.getByLabel("What's your name?")).toHaveValue("Grace");
    await expect(form.getByLabel("Set your password")).toHaveValue("another horse battery staple");
  });

  test("where nobody can register, the login card says so", async ({ page }) => {
    await serverStatus(page, { allowRegistration: false });
    await page.goto("/");
    await expect(page.locator("#login-form")).toContainText("Registration disabled");
    await expect(page.getByTestId("register-button")).toHaveCount(0);
  });

  test("the pages look alike, and their links have names one can read", async ({ page }) => {
    for (const size of [wide, phone]) {
      await page.setViewportSize(size);
      for (const [path, title] of [
        ["/", "Login"],
        ["/forgot-password", "Reset your password"],
        ["/reset-password?token=x", "Reset your password"],
      ] as const) {
        await page.goto(path);
        await expect(page.getByRole("heading", { level: 1 })).toHaveText(title);
        await expect(page.getByRole("banner")).toContainText("Track, organize and manage your things.");
        await expect(page.getByRole("banner").getByRole("combobox", { name: "Language" })).toBeVisible();
        await expect(page.getByRole("contentinfo").getByRole("link")).toHaveText([
          "Connection diagnostics",
          /Read the docs/,
          /GitHub/,
          /Discord/,
          /developer/,
        ]);
        expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
      }
    }
  });

  test("the password bar is empty until something is typed, and then always has a colour", async ({ page }) => {
    await page.goto("/reset-password?token=x");
    const field = page.locator("#reset-password-new");
    const bar = page.getByRole("progressbar", { name: "Password strength" });
    const look = () =>
      bar.evaluate(element => {
        const fill = element.firstElementChild!;
        const [track, shown] = [element.getBoundingClientRect(), fill.getBoundingClientRect()];
        return { part: (shown.right - track.left) / track.width, colour: getComputedStyle(fill).backgroundColor };
      });
    await expect(page.getByText("Password strength", { exact: true })).toBeVisible();
    expect((await look()).part).toBeLessThan(0.02);
    for (const [password, level] of [
      ["aaaaaaaa", /Very weak|Weak/],
      ["Tr4il-mix", /Good|Weak|Strong/],
      ["correct horse battery staple", /strong/i],
    ] as const) {
      await field.fill(password);
      await expect(page.getByText(/^Password strength: /)).toHaveText(level);
      await expect.poll(async () => (await look()).part).toBeGreaterThan(0.03);
      expect((await look()).colour).not.toBe("rgba(0, 0, 0, 0)");
    }
  });
});

test.describe("collection", () => {
  test("members have roles, and only what can be done is offered", async ({ page, request }) => {
    const account = await signIn(page, request);
    const { name } = await self(account);
    await roster(page, account, "owner", [{ ...ada, role: "user" }]);
    await page.goto("/collection/members");
    const row = (text: string) => main(page).getByRole("row").filter({ hasText: text });
    await expect(main(page).getByRole("columnheader", { name: "Role" })).toBeVisible();
    await expect(row(name)).toContainText("You");
    await expect(row(name)).toContainText("Owner");
    // The only owner can neither leave nor be removed.
    await expect(row(name).getByRole("button")).toHaveCount(0);
    await expect(row(ada.email)).toContainText("Member");
    await expect(row(ada.email).getByRole("button")).toHaveAccessibleName("Remove Ada");

    await page.unroute("**/api/v1/groups/members");
    await roster(page, account, "user", [{ ...ada, role: "owner" }]);
    await page.reload();
    await expect(row(name)).toContainText("Member");
    await expect(row(name).getByRole("button")).toHaveAccessibleName("Leave collection");
    await expect(row(ada.email).getByRole("button")).toHaveCount(0);
    await expect(main(page).getByRole("link", { name: "Add invite" })).toHaveCount(0);
  });

  test("a member reads the settings and invites of an owner without changing them", async ({ page, request }) => {
    const owner = await signIn(page, request);
    const expiresAt = new Date(Date.now() + 86_400_000).toISOString();
    const invite = await owner.call<{ token: string }>("post", "/groups/invitations", { uses: 5, expiresAt });
    const email = `member-${randomUUID()}@example.test`;
    const password = "fixture account password";
    await expect(async () => {
      const data = { name: "Member", email, password, token: invite.token };
      expect((await request.post("/api/v1/users/register", { data })).status()).toBe(204);
    }).toPass({ intervals: [5_000], timeout: 60_000 });
    const login = await request.post("/api/v1/users/login", { data: { username: email, password } });
    await setSessionCookies(page, await login.json());

    await page.goto("/collection/invites");
    await expect(page.getByText("Only an owner of the collection can add or delete invites.")).toBeVisible();
    await expect(main(page).getByRole("row").nth(1)).toBeVisible();
    await expect(main(page).getByRole("table").getByRole("button")).toHaveCount(0);
    await expect(main(page).getByRole("button", { name: "Add invite" })).toHaveCount(0);

    await page.goto("/collection/settings");
    await expect(page.getByText("Only an owner of the collection can change these settings.")).toBeVisible();
    await expect(page.getByRole("textbox", { name: "Name", exact: true })).toBeDisabled();
    await expect(page.getByRole("combobox", { name: "Garage time zone" })).toBeDisabled();
    await expect(page.getByRole("checkbox", { name: /^Turn on Garage/ })).toBeDisabled();
    await expect(page.getByRole("button", { name: "Save", exact: true })).toHaveCount(0);

    await page.goto("/collection/tools");
    await expect(page.getByRole("heading", { name: "Inventory actions" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Wipe inventory" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Upload and restore" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Start backup" })).toBeEnabled();
  });

  test("Add invite on Members opens the form of Invites once", async ({ page, request }) => {
    await signIn(page, request);
    const release = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups/invitations", async route => {
      if (route.request().method() === "GET") await release.promise;
      await route.fallback();
    });
    await page.goto("/collection/members");
    await main(page).getByRole("link", { name: "Add invite" }).click();
    await expect(page).toHaveURL(/\/collection\/invites\?add=1$/);
    const dialog = page.getByRole("dialog", { name: "Add invite" });
    await expect(main(page).getByText("Loading")).toBeVisible();
    await expect(dialog).toHaveCount(0);
    release.resolve();
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText("The link is shown only once");
    await expect(page).toHaveURL(/\/collection\/invites$/);

    // Its answer could be shown nowhere else.
    await page.goBack();
    await expect(page).toHaveURL(/\/collection\/members$/);
    await expect(dialog).toHaveCount(0);
    await page.goForward();
    await expect(main(page).getByText("No invites")).toBeVisible();
    await expect(dialog).toHaveCount(0);
  });

  test("the link of a new invite is not lost by leaving too early", async ({ page, request }) => {
    await signIn(page, request);
    const asked = Promise.withResolvers<void>();
    const release = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups/invitations", async route => {
      if (route.request().method() !== "POST") return route.fallback();
      const response = await route.fetch();
      asked.resolve();
      await release.promise;
      await route.fulfill({ response });
    });
    await page.goto("/collection/members");
    await main(page).getByRole("link", { name: "Add invite" }).click();
    const dialog = page.getByRole("dialog", { name: "Add invite" });
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    await asked.promise;
    await page.evaluate(() => history.back());
    await page.waitForTimeout(500);
    await expect(page).toHaveURL(/\/collection\/invites$/);
    release.resolve();
    await expect(dialog).toHaveCount(0);
    await expect(main(page).getByText(/Invite tokens are only shown once/)).toBeVisible();
    await expect(main(page).getByRole("row").nth(1).getByRole("button", { name: "Copy invite link" })).toBeVisible();
    await main(page).getByRole("link", { name: "Members", exact: true }).click();
    await expect(page).toHaveURL(/\/collection\/members$/);
  });

  test("an older invite offers a new link like it, also on a phone", async ({ page, request }) => {
    const account = await signIn(page, request);
    const expiresAt = new Date(Date.now() + 3 * 86_400_000);
    expiresAt.setSeconds(0, 0);
    await account.call("post", "/groups/invitations", { uses: 4, expiresAt: expiresAt.toISOString() });
    await page.setViewportSize(phone);
    await page.goto("/collection/invites");
    const row = main(page).getByRole("row").nth(1);
    await expect(row).toContainText("Shown only once, when it was added");
    await expect(row).toContainText("Remaining uses: 4");
    const again = row.getByRole("button", { name: "New link" });
    await expect(again).toBeInViewport({ ratio: 1 });
    await expect(row.getByRole("button", { name: "Delete" })).toBeInViewport({ ratio: 1 });
    await again.click();
    const dialog = page.getByRole("dialog", { name: "Add invite" });
    await expect(dialog).toContainText("The older one works until it expires, is used up, or you delete it.");
    await expect(dialog.getByRole("spinbutton")).toHaveValue("4");
    const sent = page.waitForRequest(call => call.method() === "POST" && call.url().endsWith("/groups/invitations"));
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    const body = (await sent).postDataJSON() as { uses: number; expiresAt: string };
    expect(body.uses).toBe(4);
    expect(new Date(body.expiresAt).toISOString()).toBe(expiresAt.toISOString());
    await expect(main(page).getByRole("row")).toHaveCount(3);
  });

  test("no heading of a table breaks inside a word", async ({ page, request }) => {
    const account = await signIn(page, request);
    const expiresAt = new Date(Date.now() + 86_400_000).toISOString();
    await account.call("post", "/groups/invitations", { uses: 4, expiresAt });
    const backup = { id: "a", createdAt: "2026-12-26T00:00:00Z" };
    await page.route("**/api/v1/group/exports", route =>
      route.fulfill({
        json: {
          items: [
            {
              ...backup,
              kind: "export",
              status: "completed",
              progress: 100,
              sizeBytes: 123456789,
              artifactPath: "a.zip",
            },
            { ...backup, id: "b", kind: "export", status: "running", progress: 40, sizeBytes: 0 },
          ],
        },
      })
    );
    for (const path of ["members", "invites", "tools"]) {
      await page.goto(`/collection/${path}`);
      await expect(main(page).getByRole("row").nth(1)).toBeVisible();
      for (const width of [360, 390, 820]) {
        await page.setViewportSize({ width, height: 900 });
        const broken = () =>
          main(page)
            .locator("th")
            .evaluateAll(heads =>
              heads.flatMap(head => {
                const texts = document.createTreeWalker(head, NodeFilter.SHOW_TEXT);
                const found: string[] = [];
                while (texts.nextNode()) {
                  const text = texts.currentNode as Text;
                  for (const word of text.data.matchAll(/\S+/g)) {
                    const range = document.createRange();
                    range.setStart(text, word.index);
                    range.setEnd(text, word.index + word[0].length);
                    if (new Set([...range.getClientRects()].map(box => Math.round(box.top))).size > 1)
                      found.push(word[0]);
                  }
                }
                return found;
              })
            );
        await expect.poll(broken, `${path} at ${width}px`).toEqual([]);
        expect(
          await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
        ).toBe(0);
      }
      // The uses stand below the token, each on a line of its own.
      if (path !== "invites") continue;
      await page.setViewportSize(phone);
      const uses = main(page).getByText("Remaining uses: 4");
      const [token, below] = [main(page).getByText("Shown only once, when it was added"), uses];
      expect((await below.boundingBox())!.x).toBe((await token.boundingBox())!.x);
    }
  });

  test("the time zone is chosen from a list, and one the browser does not list stays", async ({ page, request }) => {
    const account = await signIn(page, request);
    // The database of the server knows more names than a browser lists.
    const zone = "Etc/GMT+5";
    const group = await account.call<{ name: string; currency: string }>("get", "/groups");
    await account.call("put", "/groups", {
      name: group.name,
      currency: group.currency,
      garage: { enabled: true, timeZone: zone, remindersPaused: true },
    });
    const save = async () => {
      const sent = page.waitForRequest(call => call.method() === "PUT" && call.url().endsWith("/api/v1/groups"));
      await page.getByRole("button", { name: "Save", exact: true }).click();
      const request = await sent;
      expect((await request.response())!.ok()).toBe(true);
      return request.postDataJSON().garage as { timeZone?: string };
    };
    await page.goto("/collection/settings");
    const picker = page.getByRole("combobox", { name: "Garage time zone" });
    await expect(picker).toHaveText(zone);
    expect((await save()).timeZone).toBe(zone);

    await picker.click();
    const search = page.getByPlaceholder("Search for a city or region");
    await search.fill("nowhere at all");
    await expect(page.getByText("No time zone with this name.")).toBeVisible();
    await search.fill("new york");
    await expect(page.getByRole("option")).toHaveCount(1);
    await search.press("ArrowDown");
    await search.press("Enter");
    await expect(picker).toHaveText("America/New York");
    await expect(picker).toBeFocused();
    expect((await save()).timeZone).toBe("America/New_York");

    // Known to browsers, but in no list of theirs.
    await picker.click();
    await search.fill("Etc/GMT+5");
    await page.getByRole("option", { name: "Etc/GMT+5" }).click();
    expect((await save()).timeZone).toBe("Etc/GMT+5");

    await picker.click();
    await page.getByRole("option", { name: "Server time zone" }).click();
    expect((await save()).timeZone).toBe("");
  });

  test("the server's time zone is only asked for by choosing it", async ({ page, request }) => {
    const account = await signIn(page, request);
    const { name, currency } = await account.call<{ name: string; currency: string }>("get", "/groups");
    // UTC was chosen once, and Garage is off again. The server keeps the zone for the next time.
    for (const enabled of [true, false])
      await account.call("put", "/groups", {
        name,
        currency,
        garage: { enabled, timeZone: "UTC", remindersPaused: true },
      });
    const save = async () => {
      const sent = page.waitForRequest(call => call.method() === "PUT" && call.url().endsWith("/api/v1/groups"));
      await page.getByRole("button", { name: "Save", exact: true }).click();
      const request = await sent;
      expect((await request.response())!.ok()).toBe(true);
      await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
      return request.postDataJSON().garage as { timeZone?: string };
    };
    await page.goto("/collection/settings");
    const picker = page.getByRole("combobox", { name: "Garage time zone" });
    await expect(picker).toHaveText("Server time zone");
    expect(await save()).not.toHaveProperty("timeZone");
    // Also when it is chosen while something else is being saved.
    let answer = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups", async route => {
      if (route.request().method() !== "PUT") return route.fallback();
      const response = await route.fetch();
      await answer.promise;
      await route.fulfill({ response });
    });
    const button = page.getByRole("button", { name: "Save", exact: true });
    const sent = page.waitForRequest(call => call.method() === "PUT" && call.url().endsWith("/api/v1/groups"));
    await button.click();
    expect((await sent).postDataJSON().garage).not.toHaveProperty("timeZone");
    await picker.click();
    await page.getByRole("option", { name: "Server time zone" }).click();
    answer.resolve();
    await expect(button).toBeEnabled();
    expect((await save()).timeZone).toBe("");
    // Once is enough.
    expect(await save()).not.toHaveProperty("timeZone", "");

    // The answer with the old zone does not take the place of a choice that was made after the click.
    await account.call("put", "/groups", {
      name,
      currency,
      garage: { enabled: false, timeZone: "UTC", remindersPaused: true },
    });
    await page.reload();
    await page.getByRole("checkbox", { name: "Turn on Garage for this collection" }).check();
    answer = Promise.withResolvers<void>();
    const turnedOn = page.waitForRequest(call => call.method() === "PUT" && call.url().endsWith("/api/v1/groups"));
    await button.click();
    const response = (await turnedOn).response();
    await picker.click();
    await page.getByRole("option", { name: "Server time zone" }).click();
    answer.resolve();
    expect((await (await response)!.json()).garage).toMatchObject({ enabled: true, timeZone: "UTC" });
    await expect(button).toBeEnabled();
    await expect(picker).toHaveText("Server time zone");
    expect((await save()).timeZone).toBe("");
  });

  test("the tools work on the collection on screen, and leave out what it cannot use", async ({ page, request }) => {
    const account = await signIn(page, request);
    const shelf = await account.location("Shelf");
    const item = await account.item("Tape", shelf);
    const stored = await account.get(item);
    await account.call("put", `/entities/${item}`, {
      ...stored,
      entityTypeId: stored.entityType!.id,
      parentId: shelf,
      tagIds: [],
      fields: [{ name: "UPC", type: "text", textValue: "x", numberValue: 0, booleanValue: false }],
    });
    const other = await account.call<{ id: string }>("post", "/groups", { name: "Second home" });
    const tenants: string[] = [];
    const reads: Record<string, string[]> = { fields: [], exports: [] };
    page.on("request", sent => {
      const kind = /\/(fields|exports)$/.exec(new URL(sent.url()).pathname)?.[1];
      if (kind) reads[kind]!.push(sent.headers()["x-tenant"] ?? "");
    });
    await page.route("**/api/v1/actions/ensure-asset-ids", async route => {
      tenants.push((await route.request().headerValue("X-Tenant")) ?? "");
      await route.fulfill({ json: { completed: 0 } });
    });
    await page.goto("/collection/tools");
    await expect(page.getByTestId("copy-barcodes-field")).toBeVisible();
    const fill = page.getByRole("button", { name: "Fill in asset IDs" });
    const backup = page.getByRole("button", { name: "Start backup" });
    const confirm = page.getByRole("alertdialog");
    await fill.click();
    await expect(confirm).toBeVisible();
    await page.evaluate(id => {
      const key = "homebox/active-collection";
      const oldValue = sessionStorage.getItem(key);
      sessionStorage.setItem(key, id);
      window.dispatchEvent(new StorageEvent("storage", { key, oldValue, newValue: id, storageArea: sessionStorage }));
    }, other.id);
    // The question was about the first home. That is still the one in the header, so nothing can be done to either.
    await expect(confirm).toHaveCount(0);
    await expect(page.getByTestId("collection-name")).not.toHaveText("Second home");
    for (const button of [fill, backup]) await expect(button).toBeDisabled();
    expect(reads.exports).not.toContain(other.id);
    await reloadCollections(page);
    await expect(page.getByTestId("collection-name")).toHaveText("Second home");
    // The second home has no custom field.
    await expect(page.getByTestId("copy-barcodes-field")).toHaveCount(0);
    await expect(fill).toBeEnabled();
    await expect(backup).toBeEnabled();
    expect(reads.fields!.at(-1)).toBe(other.id);
    expect(reads.exports!.at(-1)).toBe(other.id);
    expect(tenants).toEqual([]);
    await fill.click();
    await confirm.getByRole("button").last().click();
    await expect.poll(() => tenants).toEqual([other.id]);
  });

  test("the wipe question closes with the page, and its answer is for its own collection", async ({
    page,
    request,
  }) => {
    const account = await signIn(page, request);
    await serverStatus(page, { demo: false });
    const other = await account.call<{ id: string }>("post", "/groups", { name: "Second home" });
    const answer = Promise.withResolvers<void>();
    const tenants: string[] = [];
    await page.route("**/api/v1/actions/wipe-inventory", async route => {
      tenants.push((await route.request().headerValue("X-Tenant")) ?? "");
      await answer.promise;
      await route.fulfill({ json: { completed: 12 } });
    });
    await page.goto("/collection/members");
    await page.getByRole("link", { name: "Tools", exact: true }).click();
    await expect(page.getByTestId("collection-name")).toHaveText(/Home$/); // not "Loading…"
    const name = (await page.getByTestId("collection-name").textContent())!.trim();
    const wipe = page.getByRole("button", { name: "Wipe inventory", exact: true });
    const dialog = page.getByRole("alertdialog");
    await wipe.click();
    await dialog.getByRole("textbox").fill(name);
    await page.goBack();
    await expect(page).toHaveURL(/members$/);
    await expect(dialog).toHaveCount(0);
    await page.goForward();
    await wipe.click();
    await dialog.getByRole("textbox").fill(name);
    await dialog.getByRole("button", { name: "Wipe inventory" }).click();
    await expect.poll(() => tenants.length).toBe(1);
    expect(tenants).toEqual([(await account.call<{ id: string }>("get", "/groups")).id]);
    await page.evaluate(id => {
      const key = "homebox/active-collection";
      const oldValue = sessionStorage.getItem(key);
      sessionStorage.setItem(key, id);
      window.dispatchEvent(new StorageEvent("storage", { key, oldValue, newValue: id, storageArea: sessionStorage }));
    }, other.id);
    await reloadCollections(page);
    await expect(page.getByTestId("collection-name")).toHaveText("Second home");
    const answered = page.waitForResponse("**/api/v1/actions/wipe-inventory");
    answer.resolve();
    await answered;
    await expect(wipe).toBeEnabled();
    // Time for a message that must not come.
    await page.evaluate(() => new Promise(done => setTimeout(done, 300)));
    await expect(page.getByText(/^Successfully wiped inventory/)).toHaveCount(0);
  });

  test("an import that takes long leaves the next one alone", async ({ page, request }) => {
    await signIn(page, request);
    const answer = Promise.withResolvers<void>();
    await page.route("**/api/v1/entities/import", async route => {
      await answer.promise;
      await route.fulfill({ status: 204 });
    });
    await page.goto("/collection/members");
    const tools = page.getByRole("link", { name: "Tools", exact: true });
    const dialog = page.getByRole("dialog");
    const csv = (name: string) => ({ name, mimeType: "text/csv", buffer: Buffer.from("HB.name\nTape\n") });
    const pick = async (name: string) => {
      await page.getByRole("button", { name: "Import inventory", exact: true }).click();
      await dialog.locator('input[type="file"]').setInputFiles(csv(name));
    };
    await tools.click();
    await pick("first.csv");
    const sent = page.waitForRequest("**/api/v1/entities/import");
    await dialog.locator('button[type="submit"]').click();
    await sent;
    await page.goBack();
    await expect(dialog).toHaveCount(0);
    await page.goForward();
    await pick("second.csv");
    answer.resolve();
    await expect(page.getByText("Import successful!")).toBeVisible();
    await expect(dialog.locator('input[type="file"]')).toHaveValue(/second\.csv$/);
  });

  test("a question does not outlive the session that asked it", async ({ page, request }) => {
    await signIn(page, request);
    let actions = 0;
    await page.route("**/api/v1/actions/**", route => {
      actions++;
      return route.fulfill({ json: { completed: 0 } });
    });
    await page.goto("/collection/tools");
    const confirm = page.getByRole("alertdialog");
    await page.getByRole("button", { name: "Fill in asset IDs" }).click();
    await expect(confirm).toBeVisible();
    // The session ends in the background.
    await page.route("**/api/v1/groups/all", route =>
      route.fulfill({ status: 401, json: { error: "authorization header or query is required" } })
    );
    await reloadCollections(page);
    const login = page.locator("#login-form");
    await expect(login).toBeVisible();
    // The page to log in has no room for questions. The next page would show it again, to whoever is there.
    await page.unroute("**/api/v1/groups/all");
    const next = { email: `next-${randomUUID()}@example.test`, password: "correct horse battery staple" };
    // The server may count sign-ups.
    await expect(async () => {
      const added = await request.post("/api/v1/users/register", { data: { name: "Next", ...next } });
      expect(added.ok()).toBe(true);
    }).toPass({ intervals: [5_000], timeout: 60_000 });
    await login.getByLabel("Email", { exact: true }).fill(next.email);
    await login.getByLabel("Password", { exact: true }).fill(next.password);
    await login.getByRole("button", { name: "Login", exact: true }).click();
    await expect(page.getByText("Welcome, Next")).toBeVisible();
    await expect(page.locator('[role="alertdialog"]')).toHaveCount(0);
    expect(actions).toBe(0);
  });

  test("nothing is changed while the collection is unknown", async ({ page, request }) => {
    await signIn(page, request);
    const release = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups/all", async route => {
      await release.promise;
      await route.fallback();
    });
    await page.goto("/collection/tools");
    for (const name of ["Import inventory", "Fill in asset IDs", "Wipe inventory", "Upload and restore"]) {
      await expect(page.getByRole("button", { name, exact: true })).toBeDisabled();
    }
    release.resolve();
    await expect(page.getByRole("button", { name: "Import inventory", exact: true })).toBeEnabled();
    await expect(page.getByRole("button", { name: "Fill in asset IDs", exact: true })).toBeEnabled();
  });
});

test.describe("profile", () => {
  test("tabs keep the page short, and the address names the tab", async ({ page, request }) => {
    await signIn(page, request);
    await page.setViewportSize(phone);
    await page.goto("/profile");
    const tab = (name: string) => page.getByRole("tab", { name, exact: true });
    await expect(page.getByRole("tab")).toHaveText(["Account", "Display", "Adding items", "API access", "This device"]);
    await expect(tab("Account")).toHaveAttribute("aria-selected", "true");
    await expect(page.getByRole("button", { name: "Delete account" })).toBeVisible();
    await expect(page.getByText(/Invite users|Looking for notifiers/)).toHaveCount(0);
    await tab("Display").click();
    await expect(page).toHaveURL(/\/profile\?tab=display$/);

    // The previews are shown when they are asked for, and then the chosen one stays. A new account follows the device.
    const themes = page.locator("button[data-theme]");
    await expect(page.getByTestId("theme-system")).toBeChecked();
    await expect(themes).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThan(3000);
    const more = page.getByRole("button", { name: /^Show all \d+ themes$/ });
    await more.click();
    await expect(themes).toHaveCount(29);
    await page.locator('button[data-theme="garden"]').click();
    await page.getByRole("button", { name: "Show less" }).click();
    await expect(themes).toHaveCount(1);
    await expect(themes).toHaveText(/Garden/);
    await page.goBack();
    await expect(tab("Account")).toHaveAttribute("aria-selected", "true");
  });

  test("on and off settings are switches that say what they are about", async ({ page, request }) => {
    await signIn(page, request);
    await page.emulateMedia({ colorScheme: "dark" });
    await page.goto("/profile?tab=display");
    for (const name of ["Old header", "Crop photos to fill their frame"]) {
      const control = page.getByRole("switch", { name });
      await expect(control).not.toBeChecked();
      await control.click();
      await expect(control).toBeChecked();
      await control.click();
      await expect(control).not.toBeChecked();
    }
    const system = page.getByRole("switch", { name: "Follow the light or dark setting of this device" });
    const root = page.locator("html");
    if (!(await system.isChecked())) await system.click();
    await expect(root).toHaveAttribute("data-theme", "night");
    // Turned off, what is on screen stays, now also by day.
    await system.click();
    await expect(system).not.toBeChecked();
    await page.emulateMedia({ colorScheme: "light" });
    await expect(root).toHaveAttribute("data-theme", "night");
    await expect(page.locator('button[data-theme="night"]')).toHaveAttribute("aria-pressed", "true");
  });

  test("the choices of the product lookup wait until it is on", async ({ page, request }) => {
    await signIn(page, request);
    await page.goto("/profile?tab=adding");
    const lookup = page.getByRole("switch", { name: "Look products up in outside databases" });
    const images = page.getByRole("switch", { name: "Download product images" });
    const databases = page.getByRole("group", { name: "Product databases" });
    const first = databases.getByRole("checkbox").first();
    if (await lookup.isChecked()) await lookup.click();
    const chosen = await first.isChecked();
    await expect(images).toBeDisabled();
    await expect(first).toBeDisabled();
    await expect(databases).toHaveAccessibleDescription("Turn on the lookup to use these.");
    await lookup.click();
    await expect(images).toBeEnabled();
    await expect(first).toBeEnabled();
    await expect(first).toBeChecked({ checked: chosen });
    await expect(page.getByText("Turn on the lookup to use these.")).toHaveCount(0);
  });

  test("leaving a tab closes what was open in it", async ({ page, request }) => {
    await signIn(page, request);
    await page.route("**/api/v1/users/self/federated-credentials/config", route =>
      route.fulfill({ json: { enabled: true, allowedIssuers: ["https://issuer.example.test"] } })
    );
    await page.route("**/api/v1/users/self/federated-credentials", route => route.fulfill({ json: [] }));
    await page.goto("/profile");
    await page.getByRole("tab", { name: "API access" }).click();
    const add = page.getByRole("button", { name: "Add federated credential" });
    const dialog = page.getByRole("dialog", { name: "Add federated credential" });
    await add.click();
    await expect(dialog).toBeVisible();
    await page.goBack();
    await expect(page.getByRole("tab", { name: "Account" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog).toHaveCount(0);
    await page.goForward();
    await expect(add).toBeVisible();
    await expect(dialog).toHaveCount(0);
  });

  test("a new API key asks for its name first", async ({ page, request }) => {
    await signIn(page, request);
    await page.goto("/profile?tab=api");
    await page.getByRole("button", { name: "Add API key" }).click();
    const dialog = page.getByRole("dialog", { name: "Add API key" });
    const name = dialog.getByRole("textbox", { name: /^Name/ });
    await expect(name).toBeFocused();
    const access = dialog.getByRole("combobox", { name: "Cable library access" });
    await expect(access).toHaveText("No access");
    expect((await name.boundingBox())!.y).toBeLessThan((await access.boundingBox())!.y);
  });
});

test("Home shows a dozen locations and two dozen tags until asked for all", async ({ page, request }) => {
  const account = await signIn(page, request);
  for (let n = 1; n <= 14; n++) await account.location(`Zone ${n}`);
  for (let n = 1; n <= 26; n++) await account.tag(`Label ${n}`);
  const locations = (await account.call<unknown[]>("get", "/entities/tree")).length;
  const tags = (await account.call<unknown[]>("get", "/tags")).length;
  await page.setViewportSize(phone);
  await page.goto("/home");
  const tagLinks = main(page).locator('a[href^="/tag/"]');
  const locationLinks = main(page).locator('a[href^="/location/"]');
  await expect(tagLinks).toHaveCount(24);
  await expect(locationLinks).toHaveCount(12);
  await main(page)
    .getByRole("button", { name: `Show all ${tags} tags` })
    .click();
  await expect(tagLinks).toHaveCount(tags);
  await main(page)
    .getByRole("button", { name: `Show all ${locations} locations` })
    .click();
  await expect(locationLinks).toHaveCount(locations);
  await main(page).getByRole("button", { name: "Show less" }).click();
  await expect(locationLinks).toHaveCount(12);
});

test("a page with one section has no tab bar, and losing the second one keeps the focus", async ({ page, request }) => {
  const account = await signIn(page, request);
  const room = await account.location("Room");
  const upload = await request.post(`/api/v1/entities/${room}/attachments`, {
    headers: account.headers,
    multipart: {
      name: "Plan.txt",
      file: { name: "Plan.txt", mimeType: "text/plain", buffer: Buffer.from("Room plan") },
    },
  });
  expect(upload.ok()).toBe(true);
  await page.goto(`/location/${room}?tab=attachments`);
  await expect(page.getByRole("tab")).toHaveText(["Contents", "Attachments"]);
  await page.getByRole("button", { name: "View text file" }).click();
  await page.getByRole("dialog", { name: "Plan.txt" }).getByRole("button", { name: "Delete" }).click();
  await page.getByRole("alertdialog").getByRole("button").last().click();
  await expect(page.getByRole("heading", { name: "Items", exact: true })).toBeVisible();
  await expect(page.getByRole("tablist")).toHaveCount(0);
  await expect(page.getByRole("tabpanel")).toHaveCount(0);
  const panel = page.locator("[data-state=active]", { has: page.getByRole("heading", { name: "Items", exact: true }) });
  await expect(panel.last()).toBeFocused();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Items", exact: true })).toBeVisible();
  await expect(page.getByRole("tablist")).toHaveCount(0);
});
