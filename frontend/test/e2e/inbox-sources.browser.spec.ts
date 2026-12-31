import { expect, test } from "../playwright";
import { setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block", viewport: { width: 1440, height: 960 } });
test.slow();
const day = (offset: number) => new Date(Date.now() + offset * 86400000).toISOString().slice(0, 10);
test("maintenance and warranty actions update the shared inbox", async ({ page, request, baseURL }) => {
  const { session, headers } = await setupGarage(page.request, "UTC");
  await setSessionCookies(page, session);
  const invitation = await page.request.post("/api/v1/groups/invitations", {
    headers: { ...headers, Origin: baseURL! },
    data: { uses: 1, expiresAt: new Date(Date.now() + 86400000).toISOString() },
  });
  expect(invitation.ok()).toBeTruthy();
  const email = "inbox-" + crypto.randomUUID() + "@example.com",
    password = "Another fictional member";
  const registration = await request.post("/api/v1/users/register", {
    data: {
      email,
      password,
      name: "Morgan",
      token: (await invitation.json()).token,
    },
  });
  expect(registration.status()).toBe(204);
  const second = await (
    await request.post("/api/v1/users/login", {
      data: { username: email, password },
    })
  ).json();
  const created = await page.request.post("/api/v1/entities", {
    headers,
    data: { name: "Workshop air compressor", quantity: 1 },
  });
  const root = "/api/v1/entities/" + (await created.json()).id;
  const { parent, tags: _tags, ...item } = await (await page.request.get(root, { headers })).json();
  const saved = await page.request.put(root, {
    headers,
    data: {
      ...item,
      parentId: parent?.id,
      tagIds: [],
      warrantyExpires: day(10),
    },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  for (const name of ["Drain the tank", "Inspect the air filter"]) {
    const response = await page.request.post(root + "/maintenance", {
      headers,
      data: { name, scheduledDate: day(-1), cost: "0" },
    });
    expect(response.ok(), await response.text()).toBeTruthy();
  }
  await page.goto("/inbox");
  const badge = page.locator('[data-nav-group="start"] [data-sidebar="menu-badge"]');
  await expect(badge).toHaveText("3");
  const row = (name: string) => page.getByRole("listitem").filter({ hasText: name });
  await expect(row("Drain the tank")).toBeVisible();
  if (process.env.INBOX_SCREENSHOTS)
    await page.screenshot({
      animations: "disabled",
      path: "../docs/superpowers/screenshots/m5/inbox.png",
    });
  await row("Drain the tank").getByRole("button", { name: "Done", exact: true }).click();
  await expect(badge).toHaveText("2");
  await page.goto("/maintenance");
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  await expect(page.getByRole("heading", { name: /Drain the tank/ })).toBeVisible();
  await page.goto("/inbox");
  const completed = await page.request.get("/api/v1/maintenance?status=completed", { headers });
  expect(await completed.json()).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        name: "Drain the tank",
        effectiveStatus: "completed",
      }),
    ])
  );
  await page.getByRole("button", { name: /Maintenance 1/ }).click();
  await row("Inspect the air filter")
    .getByRole("button", { name: /Snooze/ })
    .click();
  await expect(badge).toHaveText("1");
  await page.reload();
  await expect(badge).toHaveText("1");
  await expect(page.getByText("Inspect the air filter")).toHaveCount(0);
  const shared = await request.get("/api/v1/inbox", {
    headers: { Authorization: second.token },
  });
  expect(await shared.json()).toEqual([expect.objectContaining({ source: "warranty" })]);
  await page.getByRole("button", { name: "Dismiss", exact: true }).click();
  await expect(badge).toHaveCount(0);
  await expect(page.getByText("Nothing is waiting on you.")).toBeVisible();
});

test("capture review consumes a draft link once and reports a missing draft", async ({ page, request }) => {
  const { session, headers } = await setupGarage(request, "UTC");
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Brookfield utility van", quantity: 1 },
  });
  const { id } = await created.json();
  const root = "/api/v1/entities/" + id;
  const profile = await request.put(root + "/vehicle", {
    headers,
    data: { kind: "automobile", requestKey: crypto.randomUUID() },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto("/garage/" + id + "?tab=more&section=imports");
  await page.getByRole("button", { name: "Capture documents and mileage" }).click();
  await page.getByLabel("Add original file").setInputFiles({
    name: "workshop.csv",
    mimeType: "text/csv",
    buffer: Buffer.from("kind,date,value,unit,title,source_id\nhistory,2025-01-08,,,Replace wiper blades,c\n"),
  });
  await page.getByRole("button", { name: "Save original to item" }).click();
  await expect(page.getByLabel("Original attachment")).not.toHaveAttribute("data-value", "");
  await page.getByRole("button", { name: "Check the file" }).click();
  await expect(page.getByRole("heading", { name: "Review draft" })).toBeVisible();
  const draft = (await (await request.get(root + "/capture", { headers })).json())[0];
  await page.goto("/inbox");
  await page.getByRole("button", { name: "Review", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Review draft" })).toBeVisible();
  await expect(page).not.toHaveURL(/draft=/);
  await page.reload();
  await expect(page.getByRole("button", { name: "Capture documents and mileage" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Review draft" })).toHaveCount(0);
  await page.goto("/inbox");
  await page.getByRole("button", { name: "Discard draft" }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("for everyone");
  if (process.env.INBOX_SCREENSHOTS)
    await page.screenshot({
      animations: "disabled",
      path: "../docs/superpowers/screenshots/m5/discard.png",
    });
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await page.getByRole("button", { name: "Discard draft" }).click();
  await dialog.getByRole("button").filter({ hasNotText: "Cancel" }).last().click();
  await expect(page.getByText("Nothing is waiting on you.")).toBeVisible();
  await page.goto("/garage/" + id + "?tab=more&section=imports&draft=" + draft.id);
  await expect(page.getByText("That draft is no longer available.")).toBeVisible();
});

test("a matching serial opens both items and dismissal clears the item notice", async ({ page, request }) => {
  const { session, headers } = await setupGarage(request, "UTC");
  await setSessionCookies(page, session);
  for (const [name, serialNumber] of [
    ["Travel camera", "CAM-7316"],
    ["Studio camera", "cam 7316"],
  ]) {
    const created = await request.post("/api/v1/entities", {
      headers,
      data: { name, quantity: 1 },
    });
    const root = "/api/v1/entities/" + (await created.json()).id;
    const { parent, tags: _tags, ...item } = await (await request.get(root, { headers })).json();
    const saved = await request.put(root, {
      headers,
      data: { ...item, parentId: parent?.id, tagIds: [], serialNumber },
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
  }
  await page.goto("/inbox");
  await expect(page.getByText("Possible duplicate")).toBeVisible();
  await page.getByRole("button", { name: "Open first item" }).click();
  const panel = page.getByTestId("enrichment-panel");
  await expect(panel.getByText("Possible duplicate")).toBeVisible();
  const other = panel.getByRole("link", {
    name: /Travel camera.*Studio camera|Studio camera.*Travel camera/,
  });
  const href = await other.getAttribute("href");
  expect(href).not.toBe(new URL(page.url()).pathname);
  await other.click();
  await expect(page).toHaveURL(url => url.pathname === href);
  await expect(panel.getByText("Possible duplicate")).toBeVisible();
  if (process.env.INBOX_SCREENSHOTS)
    await panel.screenshot({
      animations: "disabled",
      path: "../docs/superpowers/screenshots/m5/duplicate.png",
    });
  await panel.getByRole("button", { name: "Not a duplicate" }).click();
  await expect(panel.getByText("Possible duplicate")).toHaveCount(0);
  await page.goto("/inbox");
  await expect(page.getByText("Nothing is waiting on you.")).toBeVisible();
});
