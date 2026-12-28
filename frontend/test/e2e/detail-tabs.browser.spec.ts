import { expect, test } from "../playwright";
import type { Page } from "@playwright/test";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function collection(page: Page) {
  const email = `detail-tabs-${crypto.randomUUID()}@example.com`;
  const password = "Detail tab fixture password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Detail tabs", email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

async function cableItem(page: Page) {
  const group = await (await page.request.get("/api/v1/groups")).json();
  const settings = await page.request.put("/api/v1/groups", {
    data: { name: group.name, currency: group.currency, cablesEnabled: true },
  });
  expect(settings.ok()).toBe(true);
  const created = await page.request.post("/api/v1/entities", { data: { name: "Cable draft item", quantity: 1 } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();

  return id as string;
}

test("custom detail names do not replace built-in controls and link labels render on locations", async ({ page }) => {
  await collection(page);
  const types = (await (await page.request.get("/api/v1/entity-types")).json()) as {
    id: string;
    isLocation: boolean;
  }[];
  const room = await page.request.post("/api/v1/entities", {
    data: {
      name: "Field notes room",
      entityTypeId: types.find(type => type.isLocation)!.id,
      quantity: 1,
      fields: [
        { name: "Reference", type: "text", textValue: "[Parts list](https://example.com/parts)" },
        { name: "Reference", type: "text", textValue: "Second value" },
      ],
      notes: "Wrap this note",
    },
  });
  expect(room.ok(), await room.text()).toBeTruthy();
  const { id: locationID } = await room.json();
  const item = await page.request.post("/api/v1/entities", {
    data: {
      name: "Field names kit",
      quantity: 2,
      fields: [
        { name: "location", type: "text", textValue: "My custom location" },
        { name: "quantity", type: "text", textValue: "My custom quantity" },
      ],
    },
  });
  expect(item.ok(), await item.text()).toBeTruthy();
  const { id: itemID } = await item.json();

  await page.goto(`/item/${itemID}`);
  await expect(page.getByText("My custom location", { exact: true })).toBeVisible();
  await expect(page.getByText("My custom quantity", { exact: true })).toBeVisible();
  await page.goto(`/location/${locationID}?tab=details`);
  await expect(page.getByRole("link", { name: "Parts list" })).toHaveAttribute("href", "https://example.com/parts");
  await expect(page.getByText("Second value", { exact: true })).toBeVisible();
  await expect(page.locator(".markdown-container")).toHaveCSS("overflow-wrap", "break-word");
});

test("switches item tabs by keyboard, keeps URL history, and opens old financial links", async ({ page }) => {
  await collection(page);
  const created = await page.request.post("/api/v1/entities", { data: { name: "Tabbed kit", quantity: 1 } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();
  const update = await page.request.patch(`/api/v1/entities/${id}`, {
    data: { id, purchasePrice: 42, estimatedMarketValue: 30 },
  });
  expect(update.ok()).toBe(true);

  await page.setViewportSize({ width: 390, height: 820 });
  const path = `/item/${id}`;
  await page.goto(`${path}?sample=literal%2B%2520&tab=invalid`);
  const tabs = page.getByRole("tablist", { name: "Item sections" });
  const overview = tabs.getByRole("tab", { name: "Overview", exact: true });
  const attachments = tabs.getByRole("tab", { name: "Attachments" });
  await expect(overview).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("button", { name: "Record Video" })).toHaveCount(0);
  await overview.focus();
  await overview.press("ArrowRight");
  await expect(attachments).toBeFocused();
  await expect(overview).toHaveAttribute("aria-selected", "true");
  await attachments.press("Enter");
  await expect(attachments).toHaveAttribute("aria-selected", "true");
  await expect(page).toHaveURL(`${path}?sample=literal%2B%2520&tab=attachments`);
  await expect(page.getByRole("button", { name: "Record Video" })).toBeVisible();
  await page.goBack();
  await expect(overview).toHaveAttribute("aria-selected", "true");
  await page.goForward();
  await expect(attachments).toHaveAttribute("aria-selected", "true");
  const bar = tabs.locator("..");
  await expect(bar.getByRole("link", { name: "Maintenance" })).toBeVisible();
  await expect(bar.getByRole("link", { name: "Edit", exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Details", exact: true })).toHaveCount(0);
  expect(await bar.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);

  await page.goto(`${path}#purchase-details`);
  await expect(tabs.getByRole("tab", { name: "Financial" })).toHaveAttribute("aria-selected", "true");
  await expect(page.locator("#purchase-details")).toBeVisible();
  await overview.click();
  await expect(page).toHaveURL(path);
  await page.goBack();
  await expect(page).toHaveURL(`${path}?tab=financial`);
  await expect(page.locator("#purchase-details")).toBeVisible();
});

test("keeps a cable draft mounted through item tabs and Maintenance", async ({ page }) => {
  await collection(page);
  const id = await cableItem(page);

  await page.goto(`/item/${id}#cable-profile`);
  const tabs = page.getByRole("tablist", { name: "Item sections" });
  const equipment = tabs.getByRole("tab", { name: "Equipment" });
  const heading = page.getByRole("heading", { name: "Cable profile for Cable draft item" });
  await expect(equipment).toHaveAttribute("aria-selected", "true");
  await expect(heading).toBeFocused();
  await page.getByRole("button", { name: "Add cable profile" }).click();
  const colors = page.getByLabel("Colors", { exact: true });
  await colors.fill("Draft violet");
  await tabs.getByRole("tab", { name: "Overview", exact: true }).click();
  await expect(colors).toBeHidden();
  await equipment.click();
  await expect(colors).toHaveValue("Draft violet");
  await page.locator("#main-content").getByRole("link", { name: "Maintenance", exact: true }).click();
  await expect(tabs).toHaveCount(0);
  await expect(page.getByRole("tabpanel")).toHaveCount(0);
  await expect(colors).toBeVisible();
  await expect(colors).toHaveValue("Draft violet");
  await expect(page.locator("#main-content a[aria-current=page]").filter({ hasText: "Maintenance" })).toBeVisible();
  await page.getByRole("link", { name: "Equipment", exact: true }).press("Enter");
  await expect(equipment).toBeFocused();
  await expect(equipment).toHaveAttribute("aria-selected", "true");
  await expect(colors).toHaveValue("Draft violet");

  await page.route(
    url => url.pathname === "/api/v1/groups" && url.searchParams.has("live"),
    route => route.fulfill({ status: 503, json: { error: "Unavailable" } }),
    { times: 1 }
  );
  const cable = page.getByRole("region", { name: "Cable profile", exact: true });
  await cable.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(cable.getByText("Could not load cable details.")).toBeVisible();
  await expect(equipment).toHaveAttribute("aria-selected", "true");
  await cable.getByRole("button", { name: "Reload", exact: true }).click();
  await expect(cable.getByRole("button", { name: "Add cable profile" })).toBeVisible();
});

test("clears a tab request when the user chooses Overview before Equipment loads", async ({ page }) => {
  await collection(page);
  const id = await cableItem(page);
  const gate = Promise.withResolvers<void>();
  await page.route("**/api/v1/cable-definitions?*", async route => {
    await gate.promise;
    await route.continue();
  });
  try {
    const path = `/item/${id}`;
    await page.goto(`${path}?tab=equipment`);
    const tabs = page.getByRole("tablist", { name: "Item sections" });
    const overview = tabs.getByRole("tab", { name: "Overview", exact: true });
    await expect(overview).toHaveAttribute("aria-selected", "true");
    await overview.click();
    await expect(page).toHaveURL(path);
    gate.resolve();
    await expect(tabs.getByRole("tab", { name: "Equipment" })).toBeVisible();
    await expect(overview).toHaveAttribute("aria-selected", "true");
  } finally {
    gate.resolve();
  }
});

test("shows location contents first and links straight to location notes or files", async ({ page }) => {
  await collection(page);
  const types = (await (await page.request.get("/api/v1/entity-types")).json()) as {
    id: string;
    isLocation: boolean;
  }[];
  const location = await page.request.post("/api/v1/entities", {
    data: { name: "Tabbed room", entityTypeId: types.find(type => type.isLocation)!.id, quantity: 1 },
  });
  expect(location.status()).toBe(201);
  const room = await location.json();
  const { id } = room;
  const update = await page.request.put(`/api/v1/entities/${id}`, {
    data: { ...room, entityTypeId: room.entityType.id, tagIds: [], notes: "Room tab notes" },
  });
  expect(update.ok()).toBe(true);
  const item = await page.request.post("/api/v1/entities", {
    data: { name: "Stored item", parentId: id, entityTypeId: types.find(type => !type.isLocation)!.id, quantity: 1 },
  });
  expect(item.status()).toBe(201);
  const upload = await page.request.post(`/api/v1/entities/${id}/attachments`, {
    multipart: {
      name: "Room notes.txt",
      file: { name: "Room notes.txt", mimeType: "text/plain", buffer: Buffer.from("Fixture room document") },
    },
  });
  expect(upload.ok()).toBe(true);

  const path = `/location/${id}`;
  await page.goto(`${path}?tab=missing`);
  const tabs = page.getByRole("tablist", { name: "Location sections" });
  await expect(tabs.getByRole("tab", { name: "Contents" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("link", { name: "Stored item" })).toBeVisible();
  await expect(page.getByText("Room tab notes")).toBeHidden();
  await tabs.getByRole("tab", { name: "Details" }).click();
  await expect(page).toHaveURL(`${path}?tab=details`);
  await expect(page.getByText("Room tab notes")).toBeVisible();
  await page.goto(`${path}?tab=attachments`);
  await expect(page.getByRole("link", { name: "Stored item" })).toBeHidden();
  await page.getByRole("button", { name: "View text file" }).click();
  await expect(page.getByRole("dialog", { name: "Room notes.txt" })).toContainText("Fixture room document");

  await page.route(
    url => url.pathname === "/api/v1/entities" && url.searchParams.get("parentIds") === id,
    route => route.fulfill({ status: 503, json: { error: "Unavailable" } })
  );
  await page.goto(path);
  await expect(tabs.getByRole("tab", { name: "Contents" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tabpanel", { name: "Contents" })).toContainText("Failed to load items");
});
