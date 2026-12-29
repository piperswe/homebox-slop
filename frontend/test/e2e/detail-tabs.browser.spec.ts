import { adaptiveDetail } from "./garage-fixture";
import { expect, test } from "../playwright";
import type { Locator, Page } from "@playwright/test";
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

async function expectToolbarAlignment(bar: Locator, wrapped: boolean) {
  const controls = await bar
    .getByRole("tab")
    .or(bar.getByRole("link"))
    .evaluateAll(elements =>
      elements.map(element => {
        const { top, height } = element.getBoundingClientRect();
        const range = document.createRange();
        range.selectNodeContents(element);
        const text = range.getBoundingClientRect();
        return {
          label: element.textContent?.trim(),
          top,
          height,
          textOffset: text.top + text.height / 2 - top - height / 2,
        };
      })
    );
  const [reference] = controls;
  if (!reference) throw new Error("Expected item toolbar controls");
  const rows = new Set(controls.map(control => Math.round(control.top))).size;
  expect(rows > 1).toBe(wrapped);
  expect(await bar.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
  for (const control of controls) {
    expect(control.height, `${control.label} hit height`).toBeGreaterThanOrEqual(40);
    expect(Math.abs(control.height - reference.height), `${control.label} height difference`).toBeLessThanOrEqual(1);
    expect(
      Math.abs(control.textOffset - reference.textOffset),
      `${control.label} label center relative to its control`
    ).toBeLessThanOrEqual(1);
  }
}

test("aligns item toolbar labels and hit areas on desktop and mobile", async ({ page }) => {
  await collection(page);
  const group = await (await page.request.get("/api/v1/groups")).json();
  const settings = await page.request.put("/api/v1/groups", {
    data: { name: group.name, currency: group.currency, garage: { enabled: true, remindersPaused: true } },
  });
  expect(settings.ok()).toBe(true);
  const created = await page.request.post("/api/v1/entities", { data: { name: "Toolbar kit", quantity: 1 } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();
  const update = await page.request.patch(`/api/v1/entities/${id}`, { data: { id, purchasePrice: 42 } });
  expect(update.ok()).toBe(true);
  const child = await page.request.post("/api/v1/entities", {
    data: { name: "Toolbar kit component", quantity: 1, parentId: id },
  });
  expect(child.status()).toBe(201);

  const path = `/item/${id}`;
  const tabs = page.getByRole("tablist", { name: "Item sections" });
  const bar = tabs.locator("..");
  await page.setViewportSize({ width: 1280, height: 820 });
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/profile");
  await page.getByTestId("theme-system").click();
  await page.goto(path);
  await expect(tabs.getByRole("tab")).toHaveText([
    "Overview",
    "Attachments",
    "Financial",
    "Equipment",
    "Ownership",
    "Contents",
    ...(adaptiveDetail ? ["Issues", "Maintenance"] : []),
  ]);
  const maintenance = bar.getByRole(adaptiveDetail ? "tab" : "link", { name: "Maintenance", exact: true });
  const edit = (adaptiveDetail ? page : bar).getByRole("link", { name: "Edit", exact: true });
  if (!adaptiveDetail) await expect(maintenance).toHaveAttribute("href", `${path}/maintenance`);
  await expect(edit).toHaveAttribute("href", `${path}/edit`);

  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme });
    await expect(page.locator("html")).toHaveAttribute("data-theme", colorScheme === "light" ? "homebox" : "night");
    for (const width of [1280, 390]) {
      await test.step(`${colorScheme} at ${width}px`, async () => {
        await page.setViewportSize({ width, height: 820 });
        await expectToolbarAlignment(bar, width === 390);
      });
    }
  }

  await maintenance.press("Enter");
  const current = adaptiveDetail
    ? maintenance
    : page.getByRole("link", { name: "Maintenance", exact: true }).and(page.locator("[aria-current=page]"));
  await expect(current).toBeVisible();
  if (adaptiveDetail) await expect(current).toHaveAttribute("aria-selected", "true");
  await expectToolbarAlignment(adaptiveDetail ? bar : current.locator(".."), true);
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
  await expect(bar.getByRole(adaptiveDetail ? "tab" : "link", { name: "Maintenance" })).toBeVisible();
  await expect((adaptiveDetail ? page : bar).getByRole("link", { name: "Edit", exact: true })).toBeVisible();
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
  if (adaptiveDetail) {
    await page.getByRole("button", { name: "Cancel", exact: true }).first().click();
    const prompt = page.getByRole("alertdialog");
    await expect(prompt).toContainText("Discard unsaved changes?");
    await prompt.getByRole("button", { name: "Cancel" }).click();
    await expect(colors).toHaveValue("Draft violet");
    await page.getByRole("button", { name: "Cancel", exact: true }).first().click();
    await prompt.getByRole("button", { name: "Confirm" }).click();
    await expect(equipment).toHaveAttribute("aria-selected", "true");
    await expect(page.getByRole("button", { name: "Add cable profile" })).toBeVisible();
    return;
  }
  await tabs.getByRole("tab", { name: "Overview", exact: true }).click();
  await expect(colors).toBeHidden();
  await equipment.click();
  await expect(colors).toHaveValue("Draft violet");
  if (adaptiveDetail) {
    await tabs.getByRole("tab", { name: "Maintenance" }).click();
    await expect(page.getByRole("tabpanel", { name: "Maintenance" })).toBeVisible();
    await expect(colors).toBeHidden();
    await equipment.focus();
    await equipment.press("Enter");
  } else {
    await page.locator("#main-content").getByRole("link", { name: "Maintenance", exact: true }).click();
    await expect(tabs).toHaveCount(0);
    await expect(page.getByRole("tabpanel")).toHaveCount(0);
    await expect(colors).toBeVisible();
    await expect(colors).toHaveValue("Draft violet");
    await expect(page.locator("#main-content a[aria-current=page]").filter({ hasText: "Maintenance" })).toBeVisible();
    await page.getByRole("link", { name: "Equipment", exact: true }).press("Enter");
  }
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

test("US04 keeps unsaved inventory edits through a connectivity transition", async ({ page }) => {
  await collection(page);
  const item = await page.request.post("/api/v1/entities", { data: { name: "Mounted item", quantity: 1 } });
  const { id } = await item.json();
  await page.goto("/item/" + id + "/edit/");
  const name = page.getByRole("textbox", { name: /^Name / });
  await name.fill("Unsaved name");
  await page.context().setOffline(true);
  await expect(page.getByTestId("offline-banner")).toBeVisible({ timeout: 15000 });
  await page.context().setOffline(false);
  await page
    .getByTestId("offline-banner")
    .getByRole("button", { name: "Retry connection" })
    .click({ timeout: 1500 })
    .catch(() => undefined);
  await expect(page.getByTestId("offline-banner")).toHaveCount(0, { timeout: 15000 });
  await expect(name).toHaveValue("Unsaved name");
});

test("legacy presentation opens links saved during the adaptive pilot", async ({ page }) => {
  test.skip(adaptiveDetail, "Legacy and force-legacy presentations only");
  await collection(page);
  const id = await cableItem(page);
  await page.goto("/item/" + id + "?qr&tab=testing");
  await expect(page.getByRole("tab", { name: "Equipment" })).toHaveAttribute("aria-selected", "true");
  await expect(page).toHaveURL(/\?qr&tab=equipment#cable-profile$/);
  await page.goto("/item/" + id + "?tab=files");
  await expect(page.getByRole("tab", { name: "Attachments" })).toHaveAttribute("aria-selected", "true");
  const group = await (await page.request.get("/api/v1/groups")).json();
  expect(
    (
      await page.request.put("/api/v1/groups", {
        data: { name: group.name, currency: group.currency, garage: { enabled: true, timeZone: "UTC" } },
      })
    ).ok()
  ).toBeTruthy();
  expect(
    (
      await page.request.put("/api/v1/entities/" + id + "/vehicle", {
        data: { kind: "automobile", requestKey: crypto.randomUUID() },
      })
    ).ok()
  ).toBeTruthy();
  await page.goto("/item/" + id + "?tab=more&section=activity");
  await expect(page).toHaveURL(new RegExp("/garage/" + id + "\\?tab=activity$"));
  await expect(page.getByRole("tab", { name: "Activity" })).toHaveAttribute("aria-selected", "true");
});

test("legacy stock conflict refreshes profile fields before editing", async ({ page }) => {
  test.skip(adaptiveDetail, "Legacy profile editor only");
  await collection(page);
  const id = await cableItem(page);
  const root = "/api/v1/entities/" + id;
  const profile = root + "/cable-profile";
  const stock = root + "/wire-stock";
  const initial = await page.request.put(profile, {
    data: {
      requestKey: crypto.randomUUID(),
      profile: { kind: "bulk_wire_spool", lengthMm: 10000, lengthEvidence: "marked" },
    },
  });
  expect(initial.ok(), await initial.text()).toBeTruthy();
  await page.goto("/item/" + id + "?tab=equipment");
  const panel = page.getByRole("region", { name: "Cable profile" });
  await panel.getByText("Measure wire stock").click();
  await panel.getByLabel("Remaining millimetres").fill("8500");
  await panel.getByLabel("Measurement source", { exact: true }).fill("Workshop");
  const first = await initial.json();
  const concurrent = await page.request.put(profile, {
    data: {
      requestKey: crypto.randomUUID(),
      expectedRevision: first.revision,
      profile: { ...first.profile, colors: "Green" },
    },
  });
  expect(concurrent.ok(), await concurrent.text()).toBeTruthy();
  await page.route("**/cable-profile?**", route => route.fulfill({ status: 503, json: {} }), { times: 1 });
  const conflict = page.waitForResponse(r => new URL(r.url()).pathname === stock && r.request().method() === "POST");
  await panel.getByText("Record measurement").click();
  expect((await conflict).status()).toBe(409);
  const edit = panel.getByRole("button", { name: "Edit cable profile" });
  await expect(edit).toBeDisabled();
  await panel.getByRole("alert").getByRole("button", { name: "Retry" }).click();
  await expect(panel.getByLabel("Remaining millimetres")).toHaveValue("8500");
  await edit.click();
  await expect(panel.getByLabel("Colors")).toHaveValue("Green");
  await panel.getByLabel("Original spool length").fill("11000");
  await panel.getByRole("button", { name: "Save cable profile" }).click();
  await expect(panel.getByText("Cable profile saved.")).toBeVisible();
  expect((await (await page.request.get(profile)).json()).profile).toMatchObject({ colors: "Green", lengthMm: 11000 });
});

test("warranty-only details and template capture preserve meaningful typed values", async ({ page }) => {
  await collection(page);
  const name = "é".repeat(124);
  const created = await page.request.post("/api/v1/entities", {
    data: {
      name,
      quantity: 1,
      fields: [
        { type: "number", name: "Counted amount", numberValue: 0 },
        { type: "boolean", name: "Inspected", booleanValue: false },
        { type: "time", name: "Recorded at", timeValue: "2026-01-02T03:04:00Z" },
      ],
    },
  });
  expect(created.status()).toBe(201);
  const item = await created.json();
  const { id } = item;
  const baseUpdate = { ...item, tagIds: [] };
  const saved = await page.request.put(`/api/v1/entities/${id}`, {
    data: { ...baseUpdate, warrantyDetails: "Coverage from the manufacturer" },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  await page.goto(`/item/${id}`);
  const showEmpty = page.getByRole("switch", { name: "Show Empty" });
  if ((await showEmpty.getAttribute("aria-checked")) === "true") await showEmpty.click();
  await page.getByRole("tab", { name: "Financial" }).click();
  await expect(page.getByText("Coverage from the manufacturer", { exact: true })).toBeVisible();
  const purchaseAndSale = await page.request.put(`/api/v1/entities/${id}`, {
    data: {
      ...baseUpdate,
      warrantyDetails: "Coverage from the manufacturer",
      soldNotes: "Notes without a sale date",
      purchaseFrom: "Original seller",
    },
  });
  expect(purchaseAndSale.ok(), await purchaseAndSale.text()).toBeTruthy();
  await page.reload();
  await expect(page.getByText("Notes without a sale date", { exact: true })).toBeVisible();
  await expect(page.locator("#purchase-details").getByText("Purchase Price", { exact: true })).toHaveCount(0);
  await expect(page.getByText("Sold Price", { exact: true })).toHaveCount(0);

  await page.getByRole("button", { name: "More actions", exact: true }).click();
  const posted = page.waitForResponse(r => r.url().endsWith("/api/v1/templates") && r.request().method() === "POST");
  await page.getByRole("menuitem", { name: "Save as Template" }).click();
  const template = await posted;
  expect(template.ok(), await template.text()).toBeTruthy();
  const body = template.request().postDataJSON();
  expect(Buffer.byteLength(body.name, "utf8")).toBeLessThanOrEqual(255);
  expect(body.name).toMatch(/^Template: é+$/);
  expect(body.defaultName).toBe(name);
  expect(body.defaultLocationId).toBeUndefined();
  expect(body.includeWarrantyFields).toBe(true);
  expect(body.includeSoldFields).toBe(true);
  expect(body.fields).toEqual([
    expect.objectContaining({ type: "number", numberValue: 0 }),
    expect.objectContaining({ type: "boolean", booleanValue: false }),
    expect.objectContaining({ type: "time", timeValue: "2026-01-02T03:04:00Z" }),
  ]);
  const stored = await template.json();
  const roundTrip = await page.request.get(`/api/v1/templates/${stored.id}`);
  expect(roundTrip.ok()).toBeTruthy();
  expect((await roundTrip.json()).fields).toMatchObject(
    body.fields.map(({ id: _id, ...field }: { id: string }) => field)
  );
});

test("item toolbar stays current with a query and trailing slash and copies updated query encoding", async ({
  page,
}) => {
  await collection(page);
  const created = await page.request.post("/api/v1/entities", {
    data: { name: "Shareable route fixture", quantity: 1 },
  });
  expect(created.status()).toBe(201);
  const { id } = await created.json();
  const path = `/item/${id}`;
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: async (text: string) => sessionStorage.setItem("fixture-clipboard", text) },
    });
  });
  for (const [segment, title] of [
    ["edit", "Edit"],
    ["maintenance", "Maintenance"],
  ] as const) {
    await page.goto(`${path}/${segment}/?fixture=one`);
    if (adaptiveDetail && segment === "edit") {
      await expect(page.getByRole("button", { name: "Save changes", exact: true })).toBeVisible();
      continue;
    }
    await expect(page.locator("#main-content").getByRole("link", { name: title, exact: true })).toHaveAttribute(
      "aria-current",
      "page"
    );
  }
  await page.goto(`${path}?fixture=one`);
  await expect(page.getByRole("tab", { name: "Overview" })).toBeVisible();
  const changed = `${path}?fixture=literal%2B%2520`;
  await page.evaluate(async target => {
    const root = document.getElementById("__nuxt") as HTMLElement & {
      __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<unknown> } } } };
    };
    await root.__vue_app__.config.globalProperties.$router.push(target);
  }, changed);
  await page.getByRole("button", { name: "Copy to clipboard", exact: true }).first().click();
  await expect
    .poll(() => page.evaluate(() => sessionStorage.getItem("fixture-clipboard")))
    .toMatch(new RegExp(`${changed.replace("?", "\\?")}$`));
});

test("item financial details show confirmed zero purchase and sale prices", async ({ page }) => {
  await collection(page);
  const group = await (await page.request.get("/api/v1/groups")).json();
  const settings = await page.request.put("/api/v1/groups", {
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(settings.ok()).toBeTruthy();
  const reply = await page.request.post("/api/v1/entities", {
    data: { name: "Recorded zero-cost vehicle", quantity: 1 },
  });
  expect(reply.status()).toBe(201);
  const { id } = await reply.json();
  const entity = `/api/v1/entities/${id}`;
  const vehicle = await page.request.put(`${entity}/vehicle`, {
    data: { kind: "automobile", requestKey: "recorded-zero-profile", expectedRevision: 0 },
  });
  expect(vehicle.ok(), await vehicle.text()).toBeTruthy();
  const before = await (await page.request.get(`${entity}/ownership-costs`)).json();
  const purchase = await page.request.put(`${entity}/ownership-costs/purchase`, {
    data: {
      date: "2025-03-01",
      amountMinor: 0,
      requestKey: "recorded-zero-purchase",
      expectedUpdatedAt: before.itemUpdatedAt,
    },
  });
  expect(purchase.ok(), await purchase.text()).toBeTruthy();
  const purchased = await purchase.json();
  const sale = await page.request.put(`${entity}/ownership-costs/disposition`, {
    data: {
      kind: "sale",
      precision: "unknown",
      amountMinor: 0,
      reviewDisposition: true,
      requestKey: "recorded-zero-sale",
      expectedUpdatedAt: purchased.itemUpdatedAt,
    },
  });
  expect(sale.ok(), await sale.text()).toBeTruthy();

  await page.goto(`/item/${id}`);
  const showEmpty = page.getByRole("switch", { name: "Show Empty" });
  if ((await showEmpty.getAttribute("aria-checked")) === "true") await showEmpty.click();
  await page.getByRole("tab", { name: adaptiveDetail ? "Ownership" : "Financial" }).click();
  await expect(page.locator("#purchase-details").getByText("Purchase Price", { exact: true })).toBeVisible();
  await expect(page.getByText("Sold Price", { exact: true })).toBeVisible();
});
