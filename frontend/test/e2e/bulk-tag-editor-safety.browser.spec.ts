import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
async function fixture(page: Page) {
  const email = `bulk-tags-${randomUUID()}@example.test`;
  const password = "Synthetic bulk tag regression password";
  const registration = await page.request.post("/api/v1/users/register", {
    data: { name: "Synthetic bulk tags", email, password, token: "" },
  });
  expect(registration.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  const createTag = async (name: string, parentId?: string) => {
    const response = await page.request.post("/api/v1/tags", {
      data: { name, description: "", color: "#112233", icon: "", parentId },
    });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const parent = await createTag("Electronics fixture");
  const nested = await createTag("Nested fixture", parent);
  const stale = await createTag("Added since listing");
  const unrelated = await createTag("Unrelated server tag");
  const add = await createTag("Add this fixture");
  const createItem = async (name: string, tagIds: string[]) => {
    const response = await page.request.post("/api/v1/entities", { data: { name, quantity: 1, tagIds } });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const first = await createItem("Bulk tag fixture A", [parent, nested]);
  const second = await createItem("Bulk tag fixture B", [parent]);
  const readTags = async (id: string) => {
    const response = await page.request.get(`/api/v1/entities/${id}`);
    expect(response.ok()).toBeTruthy();
    return (await response.json()).tags.map((tag: { id: string }) => tag.id).sort() as string[];
  };
  const writeTags = async (id: string, tagIds: string[]) => {
    const response = await page.request.patch(`/api/v1/entities/${id}`, { data: { id, tagIds } });
    expect(response.ok()).toBeTruthy();
  };
  await page.goto("/search?q=Bulk%20tag%20fixture");
  await page.getByRole("button", { name: "Card", exact: true }).click();
  await expect(page.getByRole("checkbox", { name: "Select Card" })).toHaveCount(2);
  const bar = page.getByRole("region", { name: "Selected items" });
  await page.locator("#selectable-subtitle").getByRole("checkbox", { name: "Select All" }).click();
  await expect(bar).toContainText("2 selected");
  const open = async () => {
    await bar.getByRole("button", { name: "Tag", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Change Item Details" });
    await expect(dialog).toBeVisible();
    return dialog;
  };
  return { parent, nested, stale, unrelated, add, first, second, createTag, readTags, writeTags, open };
}

test("full catalog blocks duplicate and remove creation, retains hierarchy and new tag chips", async ({ page }) => {
  const f = await fixture(page);
  const dialog = await f.open();
  const add = dialog.getByRole("combobox", { name: "Add Tags" });
  const remove = dialog.getByRole("combobox", { name: "Remove Tags" });
  const tagPosts: string[] = [];
  page.on("request", req => {
    if (req.method() === "POST" && new URL(req.url()).pathname === "/api/v1/tags")
      tagPosts.push(req.postDataJSON().name);
  });
  await add.fill("Electronics fixture");
  await expect(page.getByRole("listbox").last()).toBeVisible();
  await expect(page.getByRole("option", { name: "Create Electronics fixture", exact: true })).toHaveCount(0);
  await expect(page.getByRole("option", { name: "Electronics fixture", exact: true })).toHaveCount(0);
  await remove.fill("Never Used fixture");
  await expect(page.getByRole("listbox").last()).toBeVisible();
  await expect(page.getByRole("option", { name: "Create Never Used fixture", exact: true })).toHaveCount(0);
  await remove.press("Enter");
  await expect(dialog.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  expect(tagPosts).toEqual([]);
  await add.fill("Nested fixture");
  const nested = page.getByRole("option", { name: /Nested fixture.*Electronics fixture/ });
  await expect(nested).toBeVisible();
  await nested.click();
  await expect(dialog.getByText("Nested fixture", { exact: true })).toBeVisible();

  // Keep the tag-store refresh pending after create. The returned tag must
  // immediately label its chip and block another create for the same name.
  const release = Promise.withResolvers<void>();
  const catalogPath = (url: URL) => url.pathname === "/api/v1/tags";
  await page.route(catalogPath, async route => {
    if (route.request().method() === "GET") await release.promise;
    await route.continue();
  });
  try {
    await add.fill("New synthetic fixture");
    await page.getByRole("option", { name: "Create New synthetic fixture", exact: true }).click();
    await expect(dialog.getByText("New synthetic fixture", { exact: true })).toBeVisible();
    await add.fill("New synthetic fixture");
    await expect(page.getByRole("option", { name: "Create New synthetic fixture", exact: true })).toHaveCount(0);
    expect(tagPosts).toEqual(["New synthetic fixture"]);
  } finally {
    release.resolve();
  }
  await page.keyboard.press("Escape");
  await expect(dialog.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
  await dialog.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Tags Changed", { exact: true })).toBeVisible();
  const catalog = await (await page.request.get("/api/v1/tags")).json();
  const newId = catalog.find((tag: { name: string }) => tag.name === "New synthetic fixture").id as string;
  expect(await f.readTags(f.first)).toEqual([f.parent, f.nested, newId].sort());
  expect(await f.readTags(f.second)).toEqual([f.parent, f.nested, newId].sort());
});

test("remove choices and save use live membership, preserving unrelated changes and ignoring cached GETs", async ({
  page,
}) => {
  const f = await fixture(page);
  const old = await (await page.request.get(`/api/v1/entities/${f.first}`)).json();
  await f.writeTags(f.first, [f.parent, f.nested, f.stale]);
  let liveReads = 0;
  let cacheReads = 0;
  await page.route(
    url => [f.first, f.second].some(id => url.pathname === `/api/v1/entities/${id}`),
    async route => {
      if (route.request().method() !== "GET") return route.continue();
      if (new URL(route.request().url()).searchParams.get("live") === "1") {
        liveReads++;
        return route.continue();
      }
      cacheReads++;
      return route.fulfill({ json: old, headers: { "X-HB-Cache": "hit" } });
    }
  );
  const dialog = await f.open();
  const remove = dialog.getByRole("combobox", { name: "Remove Tags" });
  await remove.fill("Added since listing");
  await page.getByRole("option", { name: "Added since listing", exact: true }).click();
  const add = dialog.getByRole("combobox", { name: "Add Tags" });
  await add.fill("Add this fixture");
  await page.getByRole("option", { name: "Add this fixture", exact: true }).click();
  await page.keyboard.press("Escape");
  await f.writeTags(f.first, [f.parent, f.nested, f.stale, f.unrelated]);
  await dialog.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Tags Changed", { exact: true })).toBeVisible();
  expect(liveReads).toBeGreaterThanOrEqual(4);
  expect(cacheReads).toBe(0);
  expect(await f.readTags(f.first)).toEqual([f.parent, f.nested, f.unrelated, f.add].sort());
  expect(await f.readTags(f.second)).toEqual([f.parent, f.add].sort());
});

test("a live detail failure on save preserves the failed target and reports partial success", async ({ page }) => {
  const f = await fixture(page);
  const dialog = await f.open();
  const picker = dialog.getByRole("combobox", { name: "Add Tags" });
  await picker.fill("Add this fixture");
  await page.getByRole("option", { name: "Add this fixture", exact: true }).click();
  await page.keyboard.press("Escape");
  await page.route(
    url => url.pathname === `/api/v1/entities/${f.second}` && url.searchParams.get("live") === "1",
    route => route.fulfill({ status: 500, json: { message: "Synthetic live lookup failure" } })
  );
  await dialog.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("1 of 2 failed", { exact: true })).toBeVisible();
  expect(await f.readTags(f.first)).toEqual([f.parent, f.nested, f.add].sort());
  expect(await f.readTags(f.second)).toEqual([f.parent]);
});

test("tag choices wait for the live catalog and update when the store changes while open", async ({ page }) => {
  const f = await fixture(page);
  const requested = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === "/api/v1/tags" && url.searchParams.get("live") === "1",
    async route => {
      requested.resolve();
      await release.promise;
      await route.continue();
    }
  );
  const dialog = await f.open();
  try {
    await requested.promise;
    await expect(dialog.getByRole("status")).toBeVisible();
    await expect(dialog.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
    await expect(dialog.getByRole("combobox", { name: "Add Tags" })).toHaveCount(0);
  } finally {
    release.resolve();
  }
  const add = dialog.getByRole("combobox", { name: "Add Tags" });
  await expect(add).toBeVisible();
  await f.createTag("External while open fixture");
  await add.fill("External while open fixture");
  await expect(page.getByRole("option", { name: "External while open fixture", exact: true })).toBeVisible();
  await expect(page.getByRole("option", { name: "Create External while open fixture", exact: true })).toHaveCount(0);
});
