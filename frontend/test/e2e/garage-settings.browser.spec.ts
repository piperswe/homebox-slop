import { adaptiveDetail } from "./garage-fixture";
import { readFile } from "node:fs/promises";
import { allowLocaleFallback, expect, test, type Locator, type Page, type Request } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
async function saveCableProfile(page: Page) {
  if (adaptiveDetail) {
    await page.getByRole("button", { name: "Save changes", exact: true }).click();
    await expect(page.getByRole("tab", { name: "Specifications" })).toHaveAttribute("aria-selected", "true");
  } else {
    await page.getByText("Save cable profile").click();
    await expect(page.getByText("Cable profile saved.")).toBeVisible();
  }
}
async function cableTab(page: Page, name: string) {
  if (adaptiveDetail) await page.getByRole("tab", { name, exact: true }).click();
}

async function registerOwner(page: Page) {
  const email = `garage-${crypto.randomUUID()}@example.com`;
  const password = "Garage fixture password";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Garage Owner", email, password },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
}

async function addCollection(page: Page, name: string) {
  const response = await page.request.post("/api/v1/groups", { data: { name } });
  expect(response.ok()).toBeTruthy();
  return (await response.json()) as { id: string };
}

async function switchPreferredCollection(page: Page, id: string) {
  await page.evaluate(collectionId => {
    const key = "homebox/active-collection";
    const oldValue = sessionStorage.getItem(key);
    sessionStorage.setItem(key, collectionId);
    window.dispatchEvent(
      new StorageEvent("storage", { key, oldValue, newValue: collectionId, storageArea: sessionStorage })
    );
  }, id);
}

test("the operator controls adaptive detail on group reads and writes", async ({ page }) => {
  await registerOwner(page);
  const expected =
    process.env.HBOX_ADAPTIVE_ITEM_DETAIL === "true" && process.env.HBOX_FORCE_LEGACY_ITEM_DETAIL !== "true";
  const response = await page.request.get("/api/v1/groups");
  expect(response.ok()).toBeTruthy();
  const group = await response.json();
  expect(group.adaptiveItemDetail).toBe(expected);
  const saved = await page.request.put("/api/v1/groups", {
    data: { name: group.name, currency: group.currency },
  });
  expect(saved.ok()).toBeTruthy();
  expect((await saved.json()).adaptiveItemDetail).toBe(expected);
});

test("Cable Library clears a cancelled search when switching to a disabled collection", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  const save = page.getByRole("button", { name: "Update Group" });
  await save.click();
  expect((await updated).ok()).toBeTruthy();
  await expect(save).toBeEnabled();
  const destination = await addCollection(page, "Disabled library");
  const errors: string[] = [];
  page.on("pageerror", err => errors.push(err.message));
  let release!: () => void;
  const held = new Promise<void>(resolve => {
    release = resolve;
  });
  await page.route("**/cables/search", async route => {
    await held;
    await route.abort().catch(() => {});
  });
  try {
    await page.goto("/cables");
    await expect(page.getByText("Searching…", { exact: true })).toBeVisible();
    await switchPreferredCollection(page, destination.id);
    await expect(page.getByText("Cable Library is unavailable in this collection.")).toBeVisible();
    await expect(page.getByText("Searching…", { exact: true })).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    release();
  }
});

test("Cable Library is opt-in and independent of Garage", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  const enabled = page.getByRole("checkbox", { name: "Enable Cable Library for this collection" });
  await expect(enabled).not.toBeChecked();
  for (const value of [true, false]) {
    await enabled.setChecked(value);
    const saved = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
    await page.getByRole("button", { name: "Update Group" }).click();
    expect((await saved).ok()).toBeTruthy();
    await expect(page.getByRole("button", { name: "Update Group" })).toBeEnabled();
    await page.reload();
    await expect(enabled).toBeChecked({ checked: value });
    await expect(page.getByRole("checkbox", { name: "Enable Garage for this collection" })).not.toBeChecked();
  }
});

test("collection owners can opt into Garage and preserve settings across reloads", async ({ page }) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  await page.goto("/collection/settings");

  const enabled = page.getByRole("checkbox", { name: "Enable Garage for this collection" });
  const paused = page.getByRole("checkbox", { name: "Pause Garage reminders" });
  const zone = page.getByRole("textbox", { name: "Garage time zone (IANA)" });
  await expect(enabled).not.toBeChecked();
  await expect(paused).toBeChecked();
  await expect(zone).toHaveValue("");
  await expect(zone).toHaveAttribute("placeholder", "Server time zone");
  await enabled.check();
  await zone.fill("America/Chicago");

  const saved = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await saved).ok()).toBeTruthy();
  await page.reload();
  await expect(enabled).toBeChecked();
  await expect(paused).toBeChecked();
  await expect(zone).toHaveValue("America/Chicago");
});

test("changing collections invalidates an open restore confirmation", async ({ page }) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  const destination = await addCollection(page, "Second restore collection");

  const imports: string[] = [];
  await page.route("**/api/v1/group/import", async route => {
    imports.push((await route.request().headerValue("X-Tenant")) ?? "");
    await route.fulfill({ status: 202 });
  });
  const initial = page.waitForResponse(r => r.url().endsWith("/api/v1/group/exports") && r.ok());
  await page.goto("/collection/tools");
  expect(await (await initial).request().headerValue("X-Tenant")).not.toBe(destination.id);
  const currency = page.getByRole("textbox", { name: /confirm restore currency/i });
  const chooseArchive = async () => {
    await currency.fill("USD");
    await expect(currency).toHaveValue("USD");
    const picking = page.waitForEvent("filechooser");
    await page.getByRole("button", { name: "Upload & Restore" }).click();
    await (
      await picking
    ).setFiles({ name: "fixture.zip", mimeType: "application/zip", buffer: Buffer.from("fixture") });
    await expect(page.getByText(/Restore using USD/)).toBeVisible();
  };
  const confirmRestore = page.getByRole("alertdialog").getByRole("button", { name: "Confirm" });

  await chooseArchive();
  const switched = page.waitForRequest(
    async r => r.url().endsWith("/api/v1/group/exports") && (await r.headerValue("X-Tenant")) === destination.id
  );
  await switchPreferredCollection(page, destination.id);
  await switched;
  await confirmRestore.click();
  await expect(currency).toHaveValue("");

  await chooseArchive();
  const sent = page.waitForResponse(r => r.url().endsWith("/api/v1/group/import"));
  await confirmRestore.click();
  expect((await sent).status()).toBe(202);
  expect(imports).toEqual([destination.id]);
});

test("changing collections discards the old settings save response", async ({ page }) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  const destination = await addCollection(page, "Second settings collection");
  const initial = page.waitForResponse(
    async r =>
      r.url().endsWith("/api/v1/groups") &&
      r.request().method() === "GET" &&
      r.ok() &&
      Boolean(await r.request().headerValue("X-Tenant"))
  );
  await page.goto("/collection/settings");
  const former = await (await initial).request().headerValue("X-Tenant");
  expect(former).toBeTruthy();
  expect(former).not.toBe(destination.id);

  let finish!: () => void;
  const pending = new Promise<void>(resolve => (finish = resolve));
  await page.route("**/api/v1/groups", async route => {
    if (route.request().method() !== "PUT") {
      await route.continue();
      return;
    }
    await pending;
    // The browser may have already canceled the request when the selection changed.
    await route.fulfill({ json: { id: former, name: "Late save", currency: "EUR" } }).catch(() => {});
  });

  const enabled = page.getByRole("checkbox", { name: "Enable Garage for this collection" });
  await enabled.check();
  const isSave = (r: Request) => r.url().endsWith("/api/v1/groups") && r.method() === "PUT";
  const save = page.waitForRequest(isSave);
  const canceled = page.waitForEvent("requestfailed", { predicate: isSave });
  await page.getByRole("button", { name: "Update Group" }).click();
  expect(await (await save).headerValue("X-Tenant")).toBe(former);

  try {
    const switched = page.waitForResponse(
      async r =>
        r.url().endsWith("/api/v1/groups") &&
        r.request().method() === "GET" &&
        r.ok() &&
        (await r.request().headerValue("X-Tenant")) === destination.id
    );
    await switchPreferredCollection(page, destination.id);
    await switched;
    await expect(page.getByRole("textbox", { name: "Name", exact: true })).toHaveValue("Second settings collection");
  } finally {
    finish();
  }
  // WebKit reports cancellation while Chromium and Firefox report an abort.
  expect((await canceled).failure()?.errorText).toMatch(/aborted|cancelled/i);
  await expect(enabled).not.toBeChecked();
  await expect(page.getByRole("textbox", { name: "Name", exact: true })).toHaveValue("Second settings collection");
});

test("wipe stays bound to the named collection in its tab", async ({ page, context }) => {
  const requests: string[] = [];
  await context.route("**/api/v1/actions/wipe-inventory**", async route => {
    requests.push((await route.request().headerValue("X-Tenant")) ?? "");
    await route.fulfill({ json: { completed: 0 } });
  });
  await context.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), demo: false } });
  });
  await registerOwner(page);
  const other = await addCollection(page, "Other collection");
  await page.goto("/collection/members");
  const header = page.getByText(/Manage Collection - /).first();
  await expect(header).toBeVisible();
  const name = (await header.innerText()).split("Manage Collection - ")[1]!;
  const active = await page.evaluate(() => sessionStorage.getItem("homebox/active-collection"));
  expect(active).toBeTruthy();
  expect(active).not.toBe(other.id);
  const second = await context.newPage();
  await second.goto("/collection/members");
  await second.evaluate(id => {
    const key = "homebox/preferences/location";
    localStorage.setItem(key, JSON.stringify({ ...JSON.parse(localStorage.getItem(key) ?? "{}"), collectionId: id }));
  }, other.id);
  await page.getByText("Tools", { exact: true }).first().click();
  const wipe = page.getByRole("button", { name: "Wipe Inventory" });
  await wipe.click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText(name);
  await dialog.getByRole("button", { name: "Confirm" }).click();
  await expect.poll(() => requests).toEqual([active]);
  await wipe.click();
  await expect(dialog).toBeVisible();
  await switchPreferredCollection(page, other.id);
  await expect(dialog).toBeHidden();
  expect(requests).toEqual([active]);
});

test("Cable Library saves a branching converter and an endpoint-free spool", async ({ page }) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Update Group" })).toBeEnabled();
  await page.addInitScript(() => Object.defineProperty(crypto, "randomUUID", { value: undefined }));
  for (const name of ["USB-C harness", "Wire reel"]) {
    const created = await page.request.post("/api/v1/entities", { data: { name, quantity: 1 } });
    expect(created.ok()).toBeTruthy();
    const { id } = await created.json();
    if (name === "Wire reel") {
      const url = "/api/v1/entities/" + id;
      const item = await (await page.request.get(url)).json();
      const priced = await page.request.put(url, {
        data: { ...item, purchasePrice: 100, entityTypeId: item.entityType.id, tagIds: [] },
      });
      expect(priced.ok()).toBeTruthy();
    }
    await page.goto(`/item/${id}?tab=equipment`);
    const profilePanel = page.getByRole("region", { name: "Cable profile" });
    const panel = adaptiveDetail
      ? profilePanel.or(page.getByRole("tabpanel", { name: /^(Testing|Stock|Compatibility)$/ }))
      : profilePanel;
    if (name === "Wire reel") await panel.getByLabel("Template").selectOption("bulk_wire_spool");
    await panel.getByText("Add cable profile").click();
    if (name === "USB-C harness") {
      await panel.getByText("Add endpoint").click();
      await panel
        .getByLabel(/Connector ·/)
        .last()
        .fill("wireless.qi");
      await panel.getByText("Add path").click();
      await panel.getByLabel("Path type").selectOption("conversion");
      await panel.getByLabel("Converter details").fill("Buck");
      await panel.getByText("Add channel").click();
      await panel.getByRole("textbox", { name: "Signal" }).fill("Power");
    }
    await saveCableProfile(page);
    await page.reload();
    if (name === "Wire reel") {
      await cableTab(page, "Stock");
      await panel.getByText("Measure wire stock").click();
      await panel.getByLabel("Remaining millimetres").fill("0");
      await panel.getByLabel("Measurement source", { exact: true }).fill("Reel empty");
      await cableTab(page, "Testing");
      await panel.getByText("Record cable test").click();
      await panel.getByRole("combobox", { name: "Test preset" }).selectOption("Documented claim");
      await panel.getByRole("combobox", { name: "Property", exact: true }).selectOption("wire.gauge");
      await panel.getByRole("combobox", { name: "Support", exact: true }).selectOption("supported");
      await panel.getByLabel("Value (AWG)").fill("16");
      await panel.getByText("Preview test").click();
      await panel.getByText("Confirm test").click();
      await expect(panel.getByText("Cable test saved.")).toBeVisible();
      await cableTab(page, "Stock");
      await expect(panel.getByText("Record measurement")).toBeDisabled();
      await panel.getByText("Stock changed. Use the updated balance").click();
      await expect(panel.getByLabel("Measurement source", { exact: true })).toHaveValue("Reel empty");
      await panel.getByText("Record measurement").click();
      await expect(panel.getByText("Remaining · 0 mm")).toBeVisible();
      await panel.getByText("Measure wire stock").click();
      await panel.getByLabel("Remaining millimetres").fill("10000");
      await panel.getByLabel("Measurement source", { exact: true }).fill("Restocked");
      await panel.getByLabel("Record increased balance as restock").check();
      await panel.getByText("Record measurement").click();
      await panel.getByText("Cut wire", { exact: true }).click();
      await panel.getByLabel("Lead name").fill("Bench lead");
      await panel.getByLabel("Cut length (mm)").fill("2000");
      await panel.getByLabel("Trimming waste (mm)").fill("100");
      await panel.getByLabel("Cut measurement source").fill("Tape");
      await panel.getByText("Preview cut").click();
      await expect(panel.getByText("After cut · 7.9 m remaining")).toBeVisible();
      const purchase = page.locator("#purchase-details");
      await expect(purchase).toContainText("100");
      await panel.getByText("Confirm cut").click();
      await expect(purchase).toContainText(/79/);
      await expect(panel.getByText("Remaining · 7.9 m")).toBeVisible();
      await panel.getByText("Cut wire", { exact: true }).click();
      await panel.getByLabel("Reverse the latest cut").check();
      await panel.getByLabel("Reason for reversal").fill("Wrong spool selected");
      await panel.getByText("Preview reversal").click();
      await expect(panel.getByText("After reversal · 10 m remaining")).toBeVisible();
      await panel.getByText("Confirm reversal").click();
      await expect(purchase).toContainText("100");
      await expect(panel.getByText("Remaining · 10 m")).toBeVisible();
      async function stockSearch(available: boolean) {
        await page.goto("/cables");
        await page.getByLabel("Describe a cable").fill("16 AWG spool with enough wire for 10 ft");
        await page.getByRole("button", { name: "Interpret filters" }).click();
        await page.getByRole("button", { name: "Search cables" }).click();
        if (available) await expect(page.getByRole("link", { name: /Wire reel/ })).toBeVisible();
        else await expect(page.getByText(/No cable matched/)).toBeVisible();
        await page.goto(`/item/${id}?tab=${adaptiveDetail ? "stock" : "equipment"}`);
      }
      await stockSearch(true);
      await panel.getByText("Measure wire stock").click();
      await panel.getByLabel("Remaining millimetres").fill("");
      await panel.getByLabel("Measurement source", { exact: true }).fill("Unrecorded earlier cuts");
      await panel.getByText("Record measurement").click();
      await expect(panel.getByText("Remaining · Unknown")).toBeVisible();
      await panel.getByText("Cut wire", { exact: true }).click();
      await panel.getByLabel("Lead name").fill("Test lead");
      await panel.getByLabel("Cut length (mm)").fill("500");
      await panel.getByLabel("Cut measurement source").fill("Ruler");
      await panel.getByLabel("Share of spool value").fill("12.5");
      await panel.getByText("Preview cut").click();
      await expect(panel.getByText("After cut · Remaining length unknown")).toBeVisible();
      await panel.getByText("Confirm cut").click();
      await expect(panel.getByText("Confirm cut")).toHaveCount(0);
      await panel.getByText("Measure wire stock").click();
      await expect(panel.getByText(/explicit share 1250/)).toBeVisible();
      await stockSearch(false);
    }
    await cableTab(page, "Specifications");
    await panel.getByText("Edit cable profile").click();
    await expect(panel.getByLabel(/Connector ·/)).toHaveCount(name === "Wire reel" ? 0 : 3);
    if (name === "USB-C harness") {
      await expect(panel.getByRole("textbox", { name: "Signal" })).toHaveValue("Power");
      await expect(panel.getByLabel("Converter details")).toHaveValue("Buck");
      await expect(panel.getByLabel("Termination").last()).toHaveValue("contactless");
    }
  }
});

test("Cable Library round trips a proprietary connector and a modular tip", async ({ page }) => {
  // These multi-page round trips can exceed the default test budget on hosted WebKit.
  test.setTimeout(60_000);
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Update Group" })).toBeEnabled();
  const create = async (name: string) => {
    const response = await page.request.post("/api/v1/entities", { data: { name, quantity: 1 } });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const tip = await create("Camera tip");
  const id = await create("Modular lead");
  await page.goto(`/item/${id}?tab=equipment`);
  const profilePanel = page.getByRole("region", { name: "Cable profile" });
  const panel = adaptiveDetail
    ? profilePanel.or(page.getByRole("tabpanel", { name: /^(Testing|Stock|Compatibility)$/ }))
    : profilePanel;
  await panel.getByText("Add cable profile").click();
  await panel.getByText("Add a collection connector (owners)").click();
  await panel.getByLabel("Custom connector name").fill("Camera dock");
  await panel.getByText("Create collection connector").click();
  await expect(panel.getByText("Camera dock added to the connector list.")).toBeVisible();
  const custom = await panel.locator("datalist option").filter({ hasText: "Camera dock" }).getAttribute("value");
  await panel
    .getByLabel(/Connector ·/)
    .first()
    .fill(custom!);
  await panel
    .getByLabel(/Connector ·/)
    .last()
    .fill("modular.tip");
  await panel.getByLabel("Termination").last().selectOption("tip_interface");
  await panel.getByText("Add configuration").click();
  await panel.getByRole("textbox", { name: "Configuration" }).fill("Camera");
  await panel.getByText("Add tip").click();
  await panel.getByLabel("Tip interface").selectOption({ label: "B" });
  await panel.getByRole("searchbox", { name: "Search Component" }).fill("Camera tip");
  const picker = panel.getByRole("combobox", { name: "Component", exact: true });
  await picker.selectOption(tip);
  await saveCableProfile(page);
  await page.reload();
  await panel.getByText("Edit cable profile").click();
  await expect(picker).toHaveValue(tip);
  await expect(panel.getByLabel(/Connector ·/).first()).toHaveValue(custom!);
  await page.goto("/cables");
  await page.getByLabel("Require an available detachable tip").check();
  await page.getByRole("button", { name: "Search cables", exact: true }).click();
  await expect(page.getByText("Configuration · Camera")).toBeVisible();
  await expect(page.getByRole("link", { name: "Camera tip", exact: true })).toHaveAttribute(
    "href",
    adaptiveDetail ? `/item/${tip}#cable-profile` : `/item/${tip}?tab=equipment`
  );

  allowLocaleFallback("nb-NO");
  await page.addInitScript(() => {
    const key = "homebox/preferences/location";
    const preferences = JSON.parse(localStorage.getItem(key) ?? "{}");
    localStorage.setItem(key, JSON.stringify({ ...preferences, language: "nb-NO" }));
  });
  await page.goto("/cables");
  await expect(page.getByRole("heading", { name: "Kabelbibliotek" })).toBeVisible();
  await expect(page.getByText(/1 profil\b/)).toBeVisible();
  const kind = page.getByRole("combobox", { name: "Type", exact: true });
  await kind.selectOption({ label: "Kabel" });
  const connector = page.getByRole("combobox", { name: "Kontakt A", exact: true });
  await connector.selectOption({ label: "Camera dock" });
  const search = page.waitForRequest(request => request.url().endsWith("/cables/search"));
  await page.getByRole("button", { name: "Søk etter kabler" }).click();
  expect((await search).postDataJSON()).toMatchObject({ kind: "cable", stock: false, from: { connector: custom } });

  await page.getByText("Kompatibilitetssøk", { exact: true }).click();
  await page.getByRole("combobox", { name: "Tilkoblingstype for kilde" }).selectOption({ label: "Plugg" });
  const finder = page.waitForRequest(request => request.url().endsWith("/cables/find"));
  await page.getByRole("button", { name: "Finn kompatible kabler" }).click();
  expect((await finder).postDataJSON()).toMatchObject({
    source: { termination: "plug", deviceId: null, portId: null },
    includeUnknown: false,
  });
  await page.goto(`/item/${id}?tab=equipment`);
  await cableTab(page, "Specifications");
  await expect(page.getByRole("region", { name: "Kabelprofil", exact: true })).toContainText("Camera dock");
  await expect(page.getByRole("tab", { name: "Overview", exact: true })).toBeVisible();
});

test("Cable Library previews a mixed test and preserves correction history", async ({ page, browserName }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Update Group" })).toBeEnabled();
  const created = await page.request.post("/api/v1/entities", { data: { name: "USB-C test lead", quantity: 1 } });
  const { id } = await created.json();
  await page.goto(`/item/${id}?tab=equipment`);
  await page.getByText("Add cable profile").click();
  await saveCableProfile(page);
  await cableTab(page, "Testing");
  const panel = page.getByRole("region", { name: "Cable evidence" });
  await page.setViewportSize({ width: 375, height: 812 });
  await panel.getByRole("button", { name: "Record cable test" }).press("Enter");
  await panel.getByRole("button", { name: "Cancel test" }).click();
  await expect(panel.getByRole("button", { name: "Record cable test" })).toBeFocused();
  await panel.getByRole("button", { name: "Record cable test" }).press("Enter");
  await expect(panel.getByLabel("Test preset")).toBeFocused();
  await panel.getByLabel("Setup, target and orientation").fill("Port A to B");
  if (adaptiveDetail) await page.route("**/cable-profile?**", r => r.fulfill({ status: 503, json: {} }), { times: 1 });
  await panel
    .getByLabel("Upload evidence to item")
    .setInputFiles({ name: "meter.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4\n%%EOF") });
  await expect(panel.getByText("Attachment saved on item.")).toBeVisible();
  if (adaptiveDetail) {
    const failure = page.getByRole("alert").filter({ hasText: "Could not load cable details." });
    await failure.getByRole("button").click();
    await expect(failure).toHaveCount(0);
    await expect(panel.getByLabel("Setup, target and orientation")).toHaveValue("Port A to B");
  }
  const marker = panel.getByRole("group", { name: "Measurement 1" });
  await marker.getByRole("combobox", { name: "Property", exact: true }).selectOption("power.rating");
  await marker.getByRole("combobox", { name: "Support", exact: true }).selectOption("supported");
  await marker.getByLabel("Value (mW)").fill("240000");
  await marker.getByRole("combobox", { name: "Outcome" }).selectOption("pass");
  await panel.getByText("Add measurement").click();
  const wire = panel.getByRole("group", { name: "Measurement 2" });
  await wire.getByRole("combobox", { name: "Evidence source" }).selectOption("continuity");
  await wire.getByRole("combobox", { name: "Property", exact: true }).selectOption("electrical.continuity");
  await wire.getByRole("combobox", { name: "Support", exact: true }).selectOption("supported");
  await wire.getByRole("combobox", { name: "Value", exact: true }).selectOption({ label: "Yes" });
  await wire.getByRole("combobox", { name: "Outcome" }).selectOption("pass");
  await panel.getByText("Preview test").click();
  await expect(panel.getByText("Preview after submission")).toBeFocused();
  // WebKit uses Option-Tab to include buttons in keyboard navigation.
  const nextControl = browserName === "webkit" ? "Alt+Tab" : "Tab";
  await page.keyboard.press(nextControl);
  await expect(panel.getByRole("button", { name: "Revise" })).toBeFocused();
  await page.keyboard.press(nextControl);
  await expect(panel.getByRole("button", { name: "Confirm test" })).toBeFocused();
  expect((await (await page.request.get(`/api/v1/entities/${id}/cable-tests`)).json()).results).toHaveLength(0);
  await page.keyboard.press("Enter");
  await expect(panel.getByText("Cable test saved.")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Record cable test" })).toBeFocused();
  await page.reload();
  await expect(panel.getByText(/Continuity.*Verified/).first()).toBeVisible();
  await expect(
    panel.getByText("Rated power · 240 W · Marker · Supported · Pass", { exact: true }).first()
  ).toBeVisible();
  await panel.getByText(/Test history/).click();
  await panel.getByText("Correct run").first().click();
  await panel.getByLabel("Raw readout").fill("Corrected operator notes");
  await panel.getByText("Preview test").click();
  await panel.getByText("Confirm test").click();
  await expect(panel.getByText(/Test history \(4 observations\)/)).toBeVisible();
  const other = await page.request.post("/api/v1/entities", { data: { name: "Unprofiled item", quantity: 1 } });
  const next = await other.json();
  await cableTab(page, "Overview");
  const code = page.getByLabel("Asset ID or Homebox QR link");
  await code.fill("https://foreign.invalid/item/" + next.id);
  await code.press("Enter");
  await expect(page.getByText("No unique single item found in this collection.")).toBeVisible();
  await expect(code).toBeFocused();
  await expect(code).toHaveAttribute("aria-invalid", "true");
  await code.fill("/item/" + next.id);
  await code.press("Enter");
  await expect(page.getByText("Add cable profile")).toBeVisible();
  await expect(page).toHaveURL(new RegExp(next.id + "#cable-profile$"));
  await expect(page.getByRole("heading", { name: /Cable profile for Unprofiled item/ })).toBeFocused();
  await code.fill("/item/" + id);
  await code.press("Enter");
  await cableTab(page, "Testing");
  await expect(panel.getByText(/Test history \(4 observations\)/)).toBeVisible();
});

test("Cable Library restores exact filters and keeps declarations separate from verification", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Update Group" })).toBeEnabled();
  const created = await page.request.post("/api/v1/entities", { data: { name: "Marker fixture", quantity: 1 } });
  const { id } = await created.json();
  const profile = await page.request.put(`/api/v1/entities/${id}/cable-profile`, {
    data: {
      expectedRevision: 0,
      requestKey: crypto.randomUUID(),
      profile: {
        kind: "cable",
        lengthMm: 1000,
        lengthEvidence: "marked",
        endpoints: ["A", "B"].map(label => ({
          label,
          id: crypto.randomUUID(),
          connector: "usb.c",
          role: "unknown",
          termination: "plug",
        })),
      },
    },
  });
  expect(profile.ok()).toBeTruthy();
  const testRun = await page.request.post(`/api/v1/entities/${id}/cable-tests`, {
    data: {
      method: "E-marker reader",
      conditions: "bench\nsecond line",
      observedAt: new Date().toISOString(),
      expectedRevision: 1,
      requestKey: crypto.randomUUID(),
      measurements: [
        { source: "marker", property: "usb.pd", boolValue: true, status: "supported", outcome: "pass" },
        {
          source: "marker",
          property: "power.rating",
          unit: "mW",
          numberValue: 240000,
          status: "supported",
          outcome: "pass",
        },
      ],
    },
  });
  expect(testRun.ok()).toBeTruthy();
  await page.goto("/cables");
  await expect(page.getByText(/1 profile\b/)).toBeVisible();
  const item = page.getByRole("link", { name: /Marker fixture/ });
  await expect(item).toBeVisible();
  const download = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download this page as summary CSV" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toBe("cable-summary.csv");
  const csv = await readFile(await file.path(), "utf8");
  expect(csv).toContain("Marker fixture");
  expect(csv).toContain("power.rating · 240000 · mW · marker · supported · pass");
  await page.getByLabel("Describe a cable").fill("USB-C to USB-C marker 240 W under 2m");
  await page.getByRole("button", { name: "Interpret filters" }).click();
  await expect(page.getByLabel("Maximum length")).toHaveValue("1999");
  await page.getByRole("button", { name: "Search cables" }).click();
  await expect(item).toBeVisible();
  await expect(page).toHaveURL(/power.rating/);
  await page.reload();
  await expect(page.getByLabel("Maximum length")).toHaveValue("1999");
  await expect(item).toBeVisible();
  await page.setViewportSize({ width: 390, height: 850 });
  const observations = page.locator("article details").filter({ hasText: "2 observations" });
  await observations.locator("summary").click();
  await expect(observations.getByRole("listitem")).toHaveCount(2);
  const power = observations.getByRole("listitem").filter({ hasText: "Rated power" });
  await expect(power.getByText("240 W")).toBeVisible();
  await expect(power.getByText("Matched")).toBeVisible();
  await expect(observations.getByText("bench second line")).toHaveText("bench second line");
  expect(await observations.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await page.setViewportSize({ width: 1280, height: 850 });
  await page.getByRole("combobox", { name: "Evidence", exact: true }).selectOption("verified");
  await page.getByRole("button", { name: "Search cables" }).click();
  await expect(page.getByText(/No cable matched/)).toBeVisible();
  await expect(item).toHaveCount(0);

  allowLocaleFallback("nb-NO");
  await page.addInitScript(() => {
    const key = "homebox/preferences/location";
    const preferences = JSON.parse(localStorage.getItem(key) ?? "{}");
    localStorage.setItem(key, JSON.stringify({ ...preferences, language: "nb-NO" }));
  });
  await page.goto("/cables");
  await expect(page.getByRole("heading", { name: "1 treff" })).toBeVisible();
  const localizedDownload = page.waitForEvent("download");
  await page.getByRole("button", { name: "Last ned denne siden som CSV-sammendrag" }).click();
  expect(await readFile(await (await localizedDownload).path(), "utf8")).toBe(csv);
  await item.click();
  await cableTab(page, "Testing");
  const localizedPanel = page.getByRole("region", {
    name: adaptiveDetail ? "Kabeldokumentasjon" : "Kabelprofil",
    exact: true,
  });
  await expect(localizedPanel.getByText("Nominell effekt · 240 W · Markør · Støttet · Bestått").first()).toBeVisible();
});

test("Cable Library converts a pair and retains the chosen identity", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Update Group" })).toBeEnabled();

  const created = await page.request.post("/api/v1/entities", { data: { name: "USB-C pair", quantity: 1 } });
  const { id } = await created.json();
  await page.goto(`/item/${id}?tab=equipment`);
  const profilePanel = page.getByRole("region", { name: "Cable profile" });
  const panel = adaptiveDetail
    ? profilePanel.or(page.getByRole("tabpanel", { name: /^(Testing|Stock|Compatibility)$/ }))
    : profilePanel;
  await panel.getByText("Batch creation and lot conversion").click();
  await panel.getByLabel("Split this pair", { exact: false }).check();
  await panel.getByText("Prepare units").click();
  await panel.getByLabel("Unit name").first().fill("Red cable");
  await panel.getByLabel("Unit name").last().fill("Black cable");
  const originalAsset = panel.getByRole("radio", { name: "Keep original asset on unit 2" });
  await originalAsset.check();
  expect((await originalAsset.boundingBox())!.width).toBeLessThanOrEqual(24);
  await panel.getByText("Preview batch").click();
  await expect(panel.getByText(/Unit 2 · Original asset/)).toBeVisible();
  await panel.getByText("Confirm batch").click();
  await expect(panel.getByText("Edit cable profile")).toBeVisible();
  await page.reload();
  await expect(page.getByText("Black cable", { exact: true }).first()).toBeVisible();

  await page.goto("/cables");
  await page.getByLabel("Select this page").check();
  const selected = page.getByRole("region", { name: "Selected cables" });
  await expect(selected.getByText("2 selected on this page")).toBeVisible();
  await selected.getByLabel("New colors").fill("Black and red");
  await selected.getByText("Preview edits").click();
  await expect(selected.getByText(/Black and red · Ready/)).toHaveCount(2);
  await selected.getByText("Confirm edits").click();
  await expect(selected.getByText(/Black and red · Saved/)).toHaveCount(2);
  await expect(selected.getByRole("button", { name: "Retry unsaved rows" })).toHaveCount(0);
  const detail = await page.request.get(`/api/v1/entities/${id}/cable-profile`);
  expect((await detail.json()).profile.colors).toBe("Black and red");
});

test("Cable Library finds a directional lead from a device port and records history", async ({ page }) => {
  // These multi-page round trips can exceed the default test budget on hosted WebKit.
  test.setTimeout(60_000);
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Update Group" })).toBeEnabled();

  const create = async (name: string) => {
    const res = await page.request.post("/api/v1/entities", { data: { name, quantity: 1 } });
    expect(res.ok()).toBeTruthy();
    return (await res.json()).id;
  };
  const device = await create("Desk charger");
  const id = await create("Desk lead");
  const endpoints = ["A", "B"].map(label => ({
    id: crypto.randomUUID(),
    label,
    connector: "usb.c",
    termination: "plug",
    role: "unknown",
  }));
  const profile = await page.request.put(`/api/v1/entities/${id}/cable-profile`, {
    data: {
      requestKey: crypto.randomUUID(),
      expectedRevision: 0,
      profile: {
        kind: "cable",
        lengthEvidence: "marked",
        lengthMm: 1200,
        endpoints,
        paths: [
          {
            id: crypto.randomUUID(),
            from: endpoints[0]!.id,
            to: endpoints[1]!.id,
            kind: "direct",
            direction: "forward",
            protocols: ["USB"],
          },
        ],
      },
    },
  });
  expect(profile.ok()).toBeTruthy();
  await page.goto(`/item/${device}?tab=equipment`);
  const profilePanel = page.getByRole("region", { name: "Cable profile" });
  const panel = adaptiveDetail
    ? profilePanel.or(page.getByRole("tabpanel", { name: /^(Testing|Stock|Compatibility)$/ }))
    : profilePanel;
  await panel.getByText("Device ports and connections").click();
  await panel.getByText("Add port").click();
  await panel.getByLabel("Port label").fill("Desk output");
  await panel.getByLabel("Maximum voltage (mV)").fill("5000");
  await panel.getByLabel("Port connector").selectOption("usb.c");
  await panel.getByLabel("Port role").selectOption("source");
  await panel.getByText("Save port").click();
  if (adaptiveDetail) {
    await expect(panel.getByText("Desk output", { exact: true })).toBeVisible();
    await page.route(
      "**/entities/" + device + "/detail-context",
      async route => {
        const response = await route.fetch();
        await route.fulfill({
          response,
          json: { ...(await response.json()), cableAccess: "read", canSetupCable: false },
        });
      },
      { times: 1 }
    );
    await page.reload();
    await panel.getByText("Device ports and connections").click();
    await expect(panel.getByText("Desk output", { exact: true })).toBeVisible();
    await expect(panel.getByRole("button", { name: /Add port|Edit port|Connect cable/ })).toHaveCount(0);
  }
  await panel.getByText("Find a cable", { exact: true }).click();
  const find = page.getByRole("button", { name: "Find compatible cables" });
  await expect(page.getByRole("combobox", { name: "source port", exact: true }).locator("option:checked")).toHaveText(
    /Desk output/
  );
  await page.getByLabel("Input (mV)").fill("9000");
  await find.click();
  await expect(page.getByText(/No available route meets/)).toBeVisible();
  await page.getByLabel("Input (mV)").fill("5000");
  await find.click();
  await expect(page.getByText("Documented connector and path match")).toBeVisible();
  await page.goto(`/item/${device}?tab=equipment`);
  await panel.getByText("Device ports and connections").click();
  await panel.getByText("Connect cable", { exact: true }).click();
  await panel.getByLabel("Search Cable item").fill("Desk lead");
  await panel.getByRole("combobox", { name: "Cable item", exact: true }).selectOption(id);
  await panel.getByLabel("Connected endpoint").selectOption(endpoints[0]!.id);
  await panel.getByText("Record connection", { exact: true }).click();
  await expect(panel.getByText("In use", { exact: true })).toBeVisible();
  await page.goto(`/item/${id}?tab=${adaptiveDetail ? "compatibility" : "equipment"}`);
  await panel.getByText("Device ports and connections").click();
  await panel.getByText("Disconnect", { exact: true }).click();
  await expect(panel.getByText(/^Disconnected /)).toBeVisible();
  await page.goto(`/item/${device}?tab=equipment`);
  await panel.getByText("Device ports and connections").click();
  await expect(panel.getByText(/^Disconnected /)).toBeVisible();
  await panel.getByText("Edit port", { exact: true }).click();
  await expect(panel.getByText(/This port is kept for connection history/)).toBeVisible();
  await expect(panel.getByText("Remove unused port")).toHaveCount(0);
  await panel.getByLabel("Port role").selectOption("sink");
  await panel.getByLabel("Port label").fill("Desk input");
  await panel.getByText("Save port").click();
  await expect(panel.getByText("Desk input", { exact: true })).toBeVisible();
  await panel.getByText("Find a cable", { exact: true }).click();
  await expect(
    page.getByRole("combobox", { name: "destination port", exact: true }).locator("option:checked")
  ).toHaveText(/Desk input/);
  await find.click();
  await expect(page.getByText("Documented connector and path match")).toBeVisible();
});

async function expectCableBoundary(control: Locator) {
  await expect(control).toBeVisible();
  const appearance = await control.evaluate(element => {
    const rgb = (css: string) => css.match(/[\d.]+/g)!.map(Number);
    const blend = (front: number[], back: number[]) => {
      const alpha = front[3] ?? 1;
      return back.slice(0, 3).map((value, i) => front[i]! * alpha + value * (1 - alpha));
    };
    const luminance = (color: number[]) =>
      color.slice(0, 3).reduce((light, channel, i) => {
        const normalized = channel / 255;
        const linear = normalized <= 0.04045 ? normalized / 12.92 : ((normalized + 0.055) / 1.055) ** 2.4;
        return light + linear * [0.2126, 0.7152, 0.0722][i]!;
      }, 0);
    const contrast = (first: number[], second: number[]) => {
      const sorted = [luminance(first), luminance(second)].sort((a, b) => b - a);
      return (sorted[0]! + 0.05) / (sorted[1]! + 0.05);
    };

    const style = getComputedStyle(element);
    const surfaces = [];
    for (let parent = element.parentElement; parent; parent = parent.parentElement) {
      surfaces.push(rgb(getComputedStyle(parent).backgroundColor));
    }
    const surface = surfaces.reduceRight((back, front) => blend(front, back), [255, 255, 255]);
    const fill = blend(rgb(style.backgroundColor), surface);
    const border = blend(rgb(style.borderTopColor), fill);
    const bounds = element.getBoundingClientRect();
    return {
      borderWidth: parseFloat(style.borderTopWidth),
      contrast: Math.min(contrast(border, fill), contrast(border, surface)),
      inViewport: bounds.left >= 0 && bounds.right <= document.documentElement.clientWidth + 1,
    };
  });
  expect(appearance.borderWidth).toBeGreaterThanOrEqual(1);
  expect(appearance.contrast).toBeGreaterThanOrEqual(3);
  expect(appearance.inViewport).toBeTruthy();
}

test("Cable Library keeps control boundaries on desktop and mobile in light and dark themes", async ({
  page,
  browserName,
}) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Enable Cable Library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Update Group" }).click();
  expect((await updated).ok()).toBeTruthy();
  const created = await page.request.post("/api/v1/entities", { data: { name: "Theme fixture cable", quantity: 1 } });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const profile = await page.request.put(`/api/v1/entities/${id}/cable-profile`, {
    data: {
      expectedRevision: 0,
      requestKey: crypto.randomUUID(),
      profile: {
        kind: "cable",
        lengthMm: 1000,
        lengthEvidence: "marked",
        endpoints: ["A", "B"].map(label => ({
          label,
          id: crypto.randomUUID(),
          connector: "usb.c",
          role: "unknown",
          termination: "plug",
        })),
      },
    },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();

  await page.addInitScript(() => {
    const key = "homebox/preferences/location";
    const preferences = JSON.parse(localStorage.getItem(key) ?? "{}");
    localStorage.setItem(key, JSON.stringify({ ...preferences, theme: "system" }));
  });
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 850 });
    for (const colorScheme of ["light", "dark"] as const) {
      await page.emulateMedia({ colorScheme });
      await page.goto("/cables");
      await expect(page.locator("html")).toHaveAttribute("data-theme", colorScheme === "light" ? "homebox" : "night");
      await expect(page.getByRole("heading", { name: "1 result" })).toBeVisible();
      await expect(page.getByRole("link", { name: /Theme fixture cable/ })).toBeVisible();
      await expectCableBoundary(page.getByRole("button", { name: "Download this page as summary CSV" }));
      const scanner = page.getByLabel("Asset ID or Homebox QR link");
      const scan = page.getByRole("button", { name: "Scan next item" });
      const description = page.getByLabel("Describe a cable");
      await expectCableBoundary(scanner);
      await expectCableBoundary(scan);
      await expectCableBoundary(description);
      await expectCableBoundary(page.getByRole("combobox", { name: "Inventory", exact: true }));
      await description.focus();
      await expect(description).toBeFocused();
      await expect(description).toHaveCSS("box-shadow", /rgba?\(/);
      const nextControl = browserName === "webkit" ? "Alt+Tab" : "Tab";
      await page.keyboard.press(nextControl);
      await expect(page.getByRole("button", { name: "Interpret filters" })).toBeFocused();
      await page.keyboard.press(nextControl);
      await expect(page.getByRole("combobox", { name: "Inventory", exact: true })).toBeFocused();
      const search = page.getByRole("button", { name: "Search cables" });
      await expect(search).toBeEnabled();
      await expect(search).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
      await page.getByRole("searchbox", { name: "Name, model or description" }).fill("no matching theme fixture");
      await search.click();
      await expect(page.getByRole("heading", { name: "0 results" })).toBeVisible();
      await expect(page.getByText(/No cable matched/)).toBeVisible();
      await page.getByText("Compatibility finder", { exact: true }).press("Enter");
      await expectCableBoundary(page.getByRole("combobox", { name: "source connector", exact: true }));
    }
  }

  await page.goto("/cables?filters=" + encodeURIComponent(JSON.stringify({ offset: 25 })));
  await expect(page.getByText("This results page is empty. Go to a previous page.")).toBeVisible();
  await page.getByRole("button", { name: "Previous" }).click();
  await expect(page.getByRole("link", { name: /Theme fixture cable/ })).toBeVisible();

  await page.setViewportSize({ width: 390, height: 850 });
  await page.goto(`/item/${id}?tab=equipment`);
  const profilePanel = page.getByRole("region", { name: "Cable profile" });
  const panel = adaptiveDetail
    ? profilePanel.or(page.getByRole("tabpanel", { name: /^(Testing|Stock|Compatibility)$/ }))
    : profilePanel;
  await cableTab(page, "Testing");
  await panel.getByRole("button", { name: "Record cable test" }).click();
  await expectCableBoundary(panel.getByRole("combobox", { name: "Test preset" }));

  const unprofiled = await page.request.post("/api/v1/entities", {
    data: { name: "Unprofiled theme fixture", quantity: 1 },
  });
  expect(unprofiled.ok()).toBeTruthy();
  await page.goto(`/item/${(await unprofiled.json()).id}?tab=equipment`);
  await expectCableBoundary(panel.getByRole("combobox", { name: "Template", exact: true }));
});
