import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function loginFixture(page: Page) {
  const email = `hierarchy-${randomUUID()}@example.test`;
  const password = "HierarchyFixturePass123";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { email, password, name: "Hierarchy Test" },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

async function createTag(page: Page, name: string, parentId?: string) {
  const created = await page.request.post("/api/v1/tags", {
    data: { name, description: "", color: "", icon: "", parentId },
  });
  expect(created.ok()).toBe(true);
  return (await created.json()) as { id: string; name: string };
}

test("editing a tag while its list is loading preserves the parent until explicitly cleared", async ({ page }) => {
  await loginFixture(page);
  const parent = await createTag(page, "Hierarchy parent tag");
  const child = await createTag(page, "Hierarchy child tag", parent.id);

  const release = Promise.withResolvers<void>();
  const requested = Promise.withResolvers<void>();
  await page.route("**/api/v1/tags", async route => {
    requested.resolve();
    await release.promise;
    await route.continue();
  });
  try {
    await page.goto(`/tag/${child.id}`);
    await requested.promise;
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("combobox", { name: "Parent Tag" })).toContainText(parent.name);
    await dialog.getByLabel("Tag Name").fill("Renamed hierarchy child");
    const submitted = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === `/api/v1/tags/${child.id}` && response.request().method() === "PUT"
    );
    await dialog.getByRole("button", { name: "Update", exact: true }).click();
    const response = await submitted;
    expect(response.ok()).toBe(true);
    expect(response.request().postDataJSON().parentId).toBe(parent.id);
    expect((await response.json()).parentId).toBe(parent.id);
  } finally {
    release.resolve();
  }

  await expect(page.getByRole("dialog")).toBeHidden();
  const breadcrumb = page.getByRole("navigation", { name: "Parent tags" });
  await expect(breadcrumb.getByRole("link", { name: parent.name })).toBeVisible();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  const dialog = page.getByRole("dialog");
  const parentSelector = dialog.getByRole("combobox", { name: "Parent Tag" });
  await expect(parentSelector).toContainText(parent.name);
  await parentSelector.getByRole("button", { name: "Clear", exact: true }).click();
  const submitted = page.waitForResponse(
    response => new URL(response.url()).pathname === `/api/v1/tags/${child.id}` && response.request().method() === "PUT"
  );
  await dialog.getByRole("button", { name: "Update", exact: true }).click();
  const response = await submitted;
  expect(response.ok()).toBe(true);
  expect(response.request().postDataJSON().parentId).toBeNull();
  const detached = await response.json();
  expect(detached.parent ?? null).toBeNull();
  expect([null, "00000000-0000-0000-0000-000000000000"]).toContain(detached.parentId ?? null);

  await expect(breadcrumb).toHaveCount(0);

  // A later explicit parent selection still works after reopening the root
  // tag returned by the API as an empty UUID.
  await expect(dialog).toBeHidden();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(parentSelector).toContainText("Select Tags");
  await parentSelector.click();
  await page.getByRole("option", { name: parent.name, exact: true }).click();
  const reattached = page.waitForResponse(
    response => new URL(response.url()).pathname === `/api/v1/tags/${child.id}` && response.request().method() === "PUT"
  );
  await dialog.getByRole("button", { name: "Update", exact: true }).click();
  const attached = await reattached;
  expect(attached.ok()).toBe(true);
  expect(attached.request().postDataJSON().parentId).toBe(parent.id);
  expect((await attached.json()).parentId).toBe(parent.id);
  await expect(breadcrumb.getByRole("link", { name: parent.name })).toBeVisible();
  await expect(breadcrumb.getByRole("link", { name: "Renamed hierarchy child" })).toHaveCount(0);
});

test("expanded table rows link item and location parents to their matching routes", async ({ page }) => {
  await loginFixture(page);
  const tag = await createTag(page, "Table hierarchy");
  const typesResponse = await page.request.get("/api/v1/entity-types");
  expect(typesResponse.ok()).toBe(true);
  const types: { id: string; isLocation: boolean }[] = await typesResponse.json();
  const create = async (name: string, isLocation: boolean, opts: Record<string, unknown> = {}) => {
    const response = await page.request.post("/api/v1/entities", {
      data: { name, quantity: 1, entityTypeId: types.find(t => t.isLocation === isLocation)!.id, ...opts },
    });
    expect(response.status()).toBe(201);
    return (await response.json()) as { id: string; name: string };
  };
  const room = await create("Table parent room", true);
  const kit = await create("Table parent item", false, { parentId: room.id });
  const child = await create("Table child item", false, { parentId: kit.id, tagIds: [tag.id] });
  const other = await create("Table child in room", false, { parentId: room.id, tagIds: [tag.id] });

  await page.goto(`/tag/${tag.id}`);
  await page.getByRole("button", { name: "Table", exact: true }).click();
  for (const [item, parent, path] of [
    [child, kit, `/item/${kit.id}`],
    [other, room, `/location/${room.id}`],
  ] as const) {
    const row = page.getByRole("row").filter({ has: page.getByRole("link", { name: item.name, exact: true }) });
    await row.getByRole("button", { name: "Open menu" }).click();
    await page.getByRole("menuitem", { name: "Toggle Expand" }).click();
    const expanded = page.getByRole("heading", { name: item.name, exact: true }).locator("..");
    await expect(expanded.getByRole("link", { name: parent.name, exact: true })).toHaveAttribute("href", path);
  }
  const expanded = page.getByRole("heading", { name: child.name, exact: true }).locator("..");
  await expanded.getByRole("link", { name: kit.name, exact: true }).click();
  await expect(page).toHaveURL(`/item/${kit.id}`);
});
