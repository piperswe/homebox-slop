import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.skip(process.env.E2E_ENRICH !== "true", "Requires the scripted enrichment provider");
test.use({ serviceWorkers: "block", viewport: { width: 1440, height: 900 } });

test("keeping a name resolves the shared question for both collection members", async ({ page, request, baseURL }) => {
  test.setTimeout(120_000);
  // Only the configured suite needs the model fixture.
  const fixture = "../enrich-fixture";
  const { configureEnrichment } = await import(fixture);
  const api = page.request;
  const owner = await configureEnrichment(api);
  await setSessionCookies(page, owner);
  const headers = { Authorization: owner.token, Origin: baseURL! };
  const invitation = await api.post("/api/v1/groups/invitations", {
    headers,
    data: { uses: 1, expiresAt: new Date(Date.now() + 86400000).toISOString() },
  });
  expect(invitation.ok()).toBeTruthy();

  const email = `inbox-${crypto.randomUUID()}@example.com`;
  const password = "Second inbox member password";
  const registered = await request.post("/api/v1/users/register", {
    data: {
      email,
      password,
      name: "Second member",
      token: (await invitation.json()).token,
    },
  });
  expect(registered.status()).toBe(204);
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password },
  });
  expect(login.ok()).toBeTruthy();
  const second = await login.json();
  // Other scenarios can leave unrelated decisions in this shared collection.
  const before = await (await api.get("/api/v1/inbox", { headers })).json();
  const types = await (await api.get("/api/v1/entity-types", { headers })).json();
  const name = "Fictum drill " + crypto.randomUUID().slice(0, 8);
  const item = await api.post("/api/v1/entities", {
    headers,
    data: {
      entityTypeId: types.find((type: { isLocation: boolean }) => !type.isLocation).id,
      name,
      description: "Fictum cordless workshop drill",
      quantity: 1,
    },
  });
  expect(item.ok()).toBeTruthy();
  const itemId = (await item.json()).id;
  const batch = await api.post("/api/v1/enrichment/batches", {
    headers,
    data: {
      explicit: true,
      itemIds: [itemId],
      stages: ["identify", "record"],
    },
  });
  expect(batch.ok(), await batch.text()).toBeTruthy();
  await expect
    .poll(
      async () =>
        (await (await api.get("/api/v1/inbox", { headers })).json()).some(
          (row: { itemId: string }) => row.itemId === itemId
        ),
      { timeout: 60_000 }
    )
    .toBe(true);
  const shared = await request.get("/api/v1/inbox", { headers: { Authorization: second.token } });
  expect(await shared.json()).toEqual(expect.arrayContaining([expect.objectContaining({ itemId })]));
  await page.goto("/home");
  const start = page.locator('[data-nav-group="start"]');
  const badge = start.locator('[data-sidebar="menu-badge"]');
  // The suite's specs share one collection, so name what is waiting when the count is off.
  const waiting: { source: string; statement: string; itemName: string }[] = await (
    await api.get("/api/v1/inbox", { headers })
  ).json();
  const dbg = JSON.stringify(waiting.map(row => [row.source, row.statement, row.itemName]));
  await expect(badge, dbg).toHaveText(String(before.length + 1));
  await start.getByRole("link", { name: "Inbox" }).click();
  const row = page.getByRole("listitem").filter({ has: page.getByRole("link", { name, exact: true }) });
  await expect(row).toContainText(`${name} → ${name} (enriched)`);
  await row.getByRole("button", { name: "Keep", exact: true }).click();
  await expect(row).toHaveCount(0);
  if (before.length) await expect(badge).toHaveText(String(before.length));
  else await expect(badge).toHaveCount(0);
  await setSessionCookies(page, second);
  await page.reload();
  await expect(page.getByRole("link", { name, exact: true })).toHaveCount(0);
  if (!before.length) await expect(page.getByText("Nothing is waiting on you.")).toBeVisible();
  const resolved = await request.get("/api/v1/inbox", { headers: { Authorization: second.token } });
  expect(await resolved.json()).not.toEqual(expect.arrayContaining([expect.objectContaining({ itemId })]));
});
