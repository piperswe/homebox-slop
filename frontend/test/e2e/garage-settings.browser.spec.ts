import { readFile } from "node:fs/promises";
import { allowLocaleFallback, expect, test, type Locator, type Page, type Request } from "../playwright";
import { reloadCollections } from "./account";
import { setSessionCookies } from "./session";
import { choose, fillLength } from "./form-controls";

test.use({ serviceWorkers: "block" });
// The cable forms are slow to draw in WebKit on a runner without a graphics card.
test.setTimeout(90_000);
async function saveCableProfile(page: Page) {
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("tab", { name: "Cable", exact: true })).toHaveAttribute("aria-selected", "true");
}
async function cableTab(page: Page) {
  await page.getByRole("tab", { name: /^(Cable|Kabel)$/ }).click();
}
/** The cable forms of an item that is no cable yet, of the edit page, or of the Cable tab. */
const cablePanel = (page: Page) =>
  page.locator("[data-cable]").or(page.getByRole("tabpanel", { name: "Cable", exact: true }));
/** Opens the filters of the cable library, which are folded away. */
async function openFilters(page: Page) {
  await page.getByRole("button", { name: /^Filters/, expanded: false }).click();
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

test("group reads and writes omit the retired presentation switch", async ({ page }) => {
  await registerOwner(page);
  const response = await page.request.get("/api/v1/groups");
  expect(response.ok()).toBeTruthy();
  const group = await response.json();
  expect(group).not.toHaveProperty("adaptiveItemDetail");
  const saved = await page.request.put("/api/v1/groups", {
    data: { name: group.name, currency: group.currency },
  });
  expect(saved.ok()).toBeTruthy();
  expect(await saved.json()).not.toHaveProperty("adaptiveItemDetail");
});

async function chooseZone(zone: Locator, name: string) {
  const page = zone.page();
  await zone.click();
  await page.getByPlaceholder("Search for a city or region").fill(name);
  await page.getByRole("option", { name }).click();
}

test("Cable Library clears a cancelled search when switching to a disabled collection", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  const save = page.getByRole("button", { name: "Save", exact: true });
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
    await expect(page.getByText("Cable library is turned off for this collection.")).toBeVisible();
    await expect(page.getByText("Searching…", { exact: true })).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    release();
  }
});

test("Cable Library is opt-in and independent of Garage", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  const enabled = page.getByRole("checkbox", { name: "Turn on the cable library for this collection" });
  await expect(enabled).not.toBeChecked();
  for (const value of [true, false]) {
    await enabled.setChecked(value);
    const saved = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    expect((await saved).ok()).toBeTruthy();
    await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
    await page.reload();
    await expect(enabled).toBeChecked({ checked: value });
    await expect(page.getByRole("checkbox", { name: "Turn on Garage for this collection" })).not.toBeChecked();
  }
});

test("collection owners can opt into Garage and preserve settings across reloads", async ({ page }) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  await page.goto("/collection/settings");

  const enabled = page.getByRole("checkbox", { name: "Turn on Garage for this collection" });
  const reminders = page.getByRole("checkbox", { name: "Send Garage reminders" });
  const zone = page.getByRole("combobox", { name: "Garage time zone" });
  await expect(enabled).not.toBeChecked();
  // Turning Garage on does not start notifications without being asked.
  await expect(reminders).not.toBeChecked();
  await expect(zone).toHaveText("Server time zone");
  await enabled.check();
  await chooseZone(zone, "America/Chicago");

  const saved = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await saved).ok()).toBeTruthy();
  await page.reload();
  await expect(enabled).toBeChecked();
  await expect(reminders).not.toBeChecked();
  await expect(zone).toHaveText("America/Chicago");

  // The notice leads to the choice.
  // No one is sent to a setting before it is known that they can change it.
  await page.route("**/api/v1/groups/members", route => route.abort());
  await page.goto("/maintenance");
  await expect(page.getByText("Garage reminders are off.")).toContainText("An owner of this collection");
  await expect(page.getByRole("link", { name: "Open the reminder setting" })).toHaveCount(0);
  await page.unroute("**/api/v1/groups/members");
  await page.reload();
  await page.getByRole("link", { name: "Open the reminder setting" }).click();
  await expect(reminders).toBeFocused();
  await reminders.check();
  const allowed = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await (await allowed).json()).garage).toMatchObject({ enabled: true, remindersPaused: false });
  await page.goto("/maintenance");
  await expect(page.getByRole("heading", { name: "Upcoming service" })).toBeVisible();
  await expect(page.getByText("Garage reminders are off.")).toHaveCount(0);
  await expect(page.getByText("No upcoming service in this collection.")).toBeVisible();

  // What the operator of the server stopped, no setting of the collection starts.
  await page.route("**/api/v1/garage/reminders", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), paused: true, serverPaused: true } });
  });
  await page.reload();
  await expect(page.getByText(/^Garage reminders are stopped for this whole server/)).toBeVisible();
  // The server reads no services then, so it does not know of any.
  await expect(page.getByText("No upcoming service in this collection.")).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Open the reminder setting" })).toHaveCount(0);
});

test("changing collections invalidates an open restore confirmation", async ({ page }) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  const destination = await addCollection(page, "Second restore collection");

  // The demo does not restore.
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), demo: false } });
  });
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
    await page.getByRole("button", { name: "Upload and restore" }).click();
    await (
      await picking
    ).setFiles({ name: "fixture.zip", mimeType: "application/zip", buffer: Buffer.from("fixture") });
    await expect(page.getByText(/Restore using USD/)).toBeVisible();
  };
  const confirmRestore = page.getByRole("alertdialog").getByRole("button", { name: "Restore from backup" });

  await chooseArchive();
  const switched = page.waitForRequest(
    async r => r.url().endsWith("/api/v1/group/exports") && (await r.headerValue("X-Tenant")) === destination.id
  );
  await switchPreferredCollection(page, destination.id);
  // The question was about the first collection, and nothing can be chosen until the page shows the second one.
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  await expect(currency).toBeDisabled();
  await expect(currency).toHaveValue("");
  await reloadCollections(page);
  await switched;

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

  const enabled = page.getByRole("checkbox", { name: "Turn on Garage for this collection" });
  await enabled.check();
  const isSave = (r: Request) => r.url().endsWith("/api/v1/groups") && r.method() === "PUT";
  const save = page.waitForRequest(isSave);
  const canceled = page.waitForEvent("requestfailed", { predicate: isSave });
  await page.getByRole("button", { name: "Save", exact: true }).click();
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
  const activeCollection = () => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"));
  await expect.poll(activeCollection).toBeTruthy();
  const active = await activeCollection();
  const header = page.getByTestId("collection-name");
  await expect(header).toHaveText("Garage Owner's Home");
  const name = await header.innerText();
  expect(active).not.toBe(other.id);
  const second = await context.newPage();
  await second.goto("/collection/members");
  await second.evaluate(id => {
    const key = "homebox/preferences/location";
    localStorage.setItem(key, JSON.stringify({ ...JSON.parse(localStorage.getItem(key) ?? "{}"), collectionId: id }));
  }, other.id);
  await page.getByRole("main").getByRole("link", { name: "Tools", exact: true }).click();
  const wipe = page.getByRole("button", { name: "Wipe inventory" });
  await wipe.click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText(name);
  // Only the name of this collection lets anything go.
  const typed = dialog.getByRole("textbox", { name: /^To confirm, type the name/ });
  const confirm = dialog.getByRole("button", { name: "Wipe inventory" });
  await expect(confirm).toBeDisabled();
  await typed.fill("Other collection");
  await typed.press("Enter");
  await expect(confirm).toBeDisabled();
  await typed.fill(name);
  await confirm.click();
  await expect.poll(() => requests).toEqual([active]);
  await wipe.click();
  await expect(dialog).toBeVisible();
  await expect(typed).toHaveValue("");
  await expect(confirm).toBeDisabled();
  await switchPreferredCollection(page, other.id);
  await expect(dialog).toBeHidden();
  expect(requests).toEqual([active]);
});

test("Cable Library saves a branching converter and an endpoint-free spool", async ({ page }) => {
  test.setTimeout(90_000);
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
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
    await page.goto(`/item/${id}#cable-profile`);
    const panel = cablePanel(page);
    if (name === "Wire reel") await choose(panel.getByLabel("Template"), "bulk_wire_spool");
    await panel.getByText("Add cable profile").click();
    if (name === "USB-C harness") {
      await panel.getByText("Add endpoint").click();
      await choose(panel.getByRole("combobox", { name: "Connector", exact: true }).last(), "wireless.qi");
      await panel.getByText("Add path").click();
      await choose(panel.getByLabel("How the ends are linked"), "conversion");
      await panel.getByLabel("Converter details").fill("Buck");
      await panel.getByText("Add channel").click();
      await panel.getByRole("textbox", { name: "Signal" }).fill("Power");
    }
    await saveCableProfile(page);
    await page.reload();
    if (name === "Wire reel") {
      await cableTab(page);
      await panel.getByText("Measure wire stock").click();
      await fillLength(panel, "Remaining length", "0");
      await panel.getByLabel("Measurement source", { exact: true }).fill("Reel empty");
      await panel.getByText("Record cable test").click();
      await choose(panel.getByRole("combobox", { name: "Test preset" }), "Documented claim");
      await choose(panel.getByRole("combobox", { name: "Property", exact: true }), "wire.gauge");
      await choose(panel.getByRole("combobox", { name: "Support", exact: true }), "supported");
      await panel.getByLabel("Value (AWG)").fill("16");
      await panel.getByText("Preview test").click();
      await panel.getByText("Confirm test").click();
      await expect(panel.getByText("Cable test saved.")).toBeVisible();
      await expect(panel.getByText("Record measurement")).toBeDisabled();
      await panel.getByText("Stock changed. Use the updated balance").click();
      await expect(panel.getByLabel("Measurement source", { exact: true })).toHaveValue("Reel empty");
      await panel.getByText("Record measurement").click();
      await expect(panel.getByText("Remaining: 0 mm")).toBeVisible();
      // The form folds itself up after a save.
      await expect(panel.getByText("Record measurement")).toBeHidden();
      await panel.getByText("Measure wire stock").click();
      await fillLength(panel, "Remaining length", "10");
      await panel.getByLabel("Measurement source", { exact: true }).fill("Restocked");
      await panel.getByLabel("Record increased balance as restock").check();
      await panel.getByText("Record measurement").click();
      await panel.getByText("Cut wire", { exact: true }).click();
      await panel.getByLabel("Lead name").fill("Bench lead");
      await fillLength(panel, "Cut length", "2");
      await fillLength(panel, "Trimming waste", "100", "mm");
      await panel.getByLabel("Cut measurement source").fill("Tape");
      await panel.getByText("Preview cut").click();
      await expect(panel.getByText("After cut · 7.9 m remaining")).toBeVisible();
      const purchase = page.locator("#purchase-details");
      await expect(purchase).toContainText("100");
      await panel.getByText("Confirm cut").click();
      await expect(purchase).toContainText(/79/);
      await expect(panel.getByText("Remaining: 7.9 m")).toBeVisible();
      await panel.getByText("Cut wire", { exact: true }).click();
      await panel.getByLabel("Reverse the latest cut").check();
      await panel.getByLabel("Reason for reversal").fill("Wrong spool selected");
      await panel.getByText("Preview reversal").click();
      await expect(panel.getByText("After reversal · 10 m remaining")).toBeVisible();
      await panel.getByText("Confirm reversal").click();
      await expect(purchase).toContainText("100");
      await expect(panel.getByText("Remaining: 10 m")).toBeVisible();
      async function stockSearch(available: boolean) {
        await page.goto("/cables");
        await openFilters(page);
        await page.getByLabel("Describe a cable").fill("16 AWG spool with enough wire for 10 ft");
        await page.getByRole("button", { name: "Fill in filters" }).click();
        await page.getByRole("button", { name: "Search cables" }).click();
        if (available) await expect(page.getByRole("link", { name: /Wire reel/ })).toBeVisible();
        else await expect(page.getByText(/No cable matched/)).toBeVisible();
        await page.goto(`/item/${id}?tab=stock`);
      }
      await stockSearch(true);
      await panel.getByText("Measure wire stock").click();
      await panel.getByRole("spinbutton", { name: "Remaining length", exact: true }).fill("");
      await panel.getByLabel("Measurement source", { exact: true }).fill("Unrecorded earlier cuts");
      await panel.getByText("Record measurement").click();
      await expect(panel.getByText("Remaining: not recorded")).toBeVisible();
      await panel.getByText("Cut wire", { exact: true }).click();
      await panel.getByLabel("Lead name").fill("Test lead");
      await fillLength(panel, "Cut length", "50", "cm");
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
    await cableTab(page);
    await panel.getByText("Edit cable profile").click();
    await expect(panel.getByRole("combobox", { name: "Connector", exact: true })).toHaveCount(
      name === "Wire reel" ? 0 : 3
    );
    if (name === "USB-C harness") {
      await expect(panel.getByRole("textbox", { name: "Signal" })).toHaveValue("Power");
      await expect(panel.getByLabel("Converter details")).toHaveValue("Buck");
      await expect(panel.getByLabel("Termination").last()).toHaveAttribute("data-value", "contactless");
    }
  }
});

async function useNorwegianCatalog(page: Page) {
  allowLocaleFallback("nb-NO");
  const url = "/api/v1/users/self/settings";
  const current = await page.request.get(url);
  expect(current.ok()).toBeTruthy();
  const { item } = await current.json();
  const saved = await page.request.put(url, { data: { ...item, language: "nb-NO" } });
  expect(saved.ok()).toBeTruthy();
}

test("Cable Library round trips a proprietary connector and a modular tip", async ({ page }) => {
  // These multi-page round trips can exceed the default test budget on hosted WebKit.
  test.setTimeout(60_000);
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
  const create = async (name: string) => {
    const response = await page.request.post("/api/v1/entities", { data: { name, quantity: 1 } });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const tip = await create("Camera tip");
  const id = await create("Modular lead");
  await page.goto(`/item/${id}#cable-profile`);
  const panel = cablePanel(page);
  await panel.getByText("Add cable profile").click();
  await panel.getByText("Connector not in the list?").click();
  await panel.getByLabel("Custom connector name").fill("Camera dock");
  await panel.getByText("Add connector").click();
  await expect(
    panel.getByText("Camera dock can now be chosen as a connector. It is added to the collection when you save.")
  ).toBeVisible();
  const connectorA = panel.getByRole("combobox", { name: "Connector", exact: true }).first();
  await choose(connectorA, { label: "Camera dock" });
  const custom = await connectorA.getAttribute("data-value");
  await choose(panel.getByRole("combobox", { name: "Connector", exact: true }).last(), "modular.tip");
  await choose(panel.getByLabel("Termination").last(), "tip_interface");
  await panel.getByText("Add configuration").click();
  await panel.getByRole("textbox", { name: "Configuration name" }).fill("Camera");
  await panel.getByText("Add tip").click();
  await choose(panel.getByRole("combobox", { name: "Tip interface", exact: true }), { label: "B" });
  await panel.getByRole("searchbox", { name: "Search Component" }).fill("Camera tip");
  const picker = panel.getByRole("combobox", { name: "Component", exact: true });
  await choose(picker, tip);
  await saveCableProfile(page);
  await page.reload();
  await panel.getByText("Edit cable profile").click();
  await expect(picker).toHaveAttribute("data-value", tip);
  await expect(connectorA).toHaveAttribute("data-value", custom!);
  await page.goto("/cables");
  await openFilters(page);
  await page.getByLabel("Require an available detachable tip").check();
  await page.getByRole("button", { name: "Search cables", exact: true }).click();
  await expect(page.getByText("Configuration · Camera")).toBeVisible();
  await expect(page.getByRole("link", { name: "Camera tip", exact: true })).toHaveAttribute(
    "href",
    `/item/${tip}#cable-profile`
  );

  await useNorwegianCatalog(page);
  await page.goto("/cables");
  await expect(page.getByRole("heading", { name: "Kabelbibliotek" })).toBeVisible();
  await expect(page.getByText(/1 profil\b/)).toBeVisible();
  await openFilters(page);
  const kind = page.getByRole("combobox", { name: "Type", exact: true });
  await choose(kind, { label: "Kabel" });
  const connector = page.getByRole("combobox", { name: "Kontakt A", exact: true });
  await choose(connector, { label: "Camera dock" });
  const search = page.waitForRequest(request => request.url().endsWith("/cables/search"));
  await page.getByRole("button", { name: "Søk etter kabler" }).click();
  expect((await search).postDataJSON()).toMatchObject({ kind: "cable", stock: false, from: { connector: custom } });

  await page.getByRole("tab", { name: "Kompatibilitetssøk" }).click();
  await choose(page.getByRole("combobox", { name: "Tilkoblingstype for kilde" }), { label: "Plugg" });
  const finder = page.waitForRequest(request => request.url().endsWith("/cables/find"));
  await page.getByRole("button", { name: "Finn kompatible kabler" }).click();
  expect((await finder).postDataJSON()).toMatchObject({
    source: { termination: "plug", deviceId: null, portId: null },
    includeUnknown: false,
  });
  await page.goto(`/item/${id}?tab=equipment`);
  await cableTab(page);
  await expect(page.getByRole("region", { name: "Kabelprofil", exact: true })).toContainText("Camera dock");
  await expect(page.getByRole("tab", { name: "Overview", exact: true })).toBeVisible();
});

test("Cable Library previews a mixed test and preserves correction history", async ({ page, browserName }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
  const created = await page.request.post("/api/v1/entities", { data: { name: "USB-C test lead", quantity: 1 } });
  const { id } = await created.json();
  await page.goto(`/item/${id}#cable-profile`);
  await page.getByText("Add cable profile").click();
  await saveCableProfile(page);
  await cableTab(page);
  const panel = page.getByRole("region", { name: "Cable evidence" });
  await page.setViewportSize({ width: 375, height: 812 });
  await panel.getByRole("button", { name: "Record cable test" }).press("Enter");
  await panel.getByRole("button", { name: "Cancel test" }).click();
  await expect(panel.getByRole("button", { name: "Record cable test" })).toBeFocused();
  await panel.getByRole("button", { name: "Record cable test" }).press("Enter");
  await expect(panel.getByLabel("Test preset")).toBeFocused();
  await panel.getByLabel("Setup, target and orientation").fill("Port A to B");
  await page.route("**/cable-profile?**", r => r.fulfill({ status: 503, json: {} }), { times: 1 });
  await panel
    .getByLabel("Upload evidence to item")
    .setInputFiles({ name: "meter.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4\n%%EOF") });
  await expect(panel.getByText("Attachment saved on item.")).toBeVisible();

  const failure = page.getByRole("alert").filter({ hasText: "Could not load cable details." });
  await failure.getByRole("button").click();
  await expect(failure).toHaveCount(0);
  await expect(panel.getByLabel("Setup, target and orientation")).toHaveValue("Port A to B");

  const marker = panel.getByRole("group", { name: "Measurement 1" });
  await choose(marker.getByRole("combobox", { name: "Property", exact: true }), "power.rating");
  await choose(marker.getByRole("combobox", { name: "Support", exact: true }), "supported");
  await marker.getByLabel("Value (mW)").fill("240000");
  await choose(marker.getByRole("combobox", { name: "Outcome" }), "pass");
  await panel.getByText("Add measurement").click();
  const wire = panel.getByRole("group", { name: "Measurement 2" });
  await choose(wire.getByRole("combobox", { name: "Evidence source" }), "continuity");
  await choose(wire.getByRole("combobox", { name: "Property", exact: true }), "electrical.continuity");
  await choose(wire.getByRole("combobox", { name: "Support", exact: true }), "supported");
  await choose(wire.getByRole("combobox", { name: "Value", exact: true }), { label: "Yes" });
  await choose(wire.getByRole("combobox", { name: "Outcome" }), "pass");
  await panel.getByText("Preview test").click();
  await expect(panel.getByRole("heading", { name: "Preview before saving" })).toBeFocused();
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
  const recorded = panel.getByRole("table", { name: "Capabilities and evidence" });
  await expect(recorded.getByRole("row", { name: /^Continuity/ })).toContainText(/Tested[\s\S]*Verified/);
  await expect(recorded.getByRole("row", { name: /^Rated power/ })).toContainText(
    /240 W\s*Marker\s*Pass\s*Not measured/
  );
  await panel.getByText(/Test history/).click();
  await panel.getByText("Correct run").first().click();
  await panel.getByLabel("Raw readout").fill("Corrected operator notes");
  await panel.getByText("Preview test").click();
  await panel.getByText("Confirm test").click();
  await expect(panel.getByText(/Test history \(4 observations\)/)).toBeVisible();
  const other = await page.request.post("/api/v1/entities", { data: { name: "Unprofiled item", quantity: 1 } });
  const next = await other.json();
  await page.getByRole("tab", { name: "Overview", exact: true }).click();
  const code = page.getByLabel("Asset ID or HomeBox QR link");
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
  await cableTab(page);
  await expect(panel.getByText(/Test history \(4 observations\)/)).toBeVisible();
});

test("Cable Library restores exact filters and keeps declarations separate from verification", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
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
  await openFilters(page);
  await page.getByLabel("Describe a cable").fill("USB-C to USB-C marker 240 W under 2m");
  await page.getByRole("button", { name: "Fill in filters" }).click();
  const maximum = page.getByRole("spinbutton", { name: "Maximum length", exact: true });
  await expect(maximum).toHaveValue("6.56");
  await page.getByRole("button", { name: "Search cables" }).click();
  await expect(item).toBeVisible();
  await expect(page).toHaveURL(/power.rating/);
  await expect(page).toHaveURL(/%22maximumMm%22:1999\b/);
  await page.reload();
  await openFilters(page);
  await expect(maximum).toHaveValue("6.56");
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
  await choose(page.getByRole("combobox", { name: "Evidence", exact: true }), "verified");
  await page.getByRole("button", { name: "Search cables" }).click();
  await expect(page.getByText(/No cable matched/)).toBeVisible();
  await expect(item).toHaveCount(0);

  await useNorwegianCatalog(page);
  await page.goto("/cables");
  await expect(page.getByRole("heading", { name: "1 treff" })).toBeVisible();
  const localizedDownload = page.waitForEvent("download");
  await page.getByRole("button", { name: "Last ned denne siden som CSV-sammendrag" }).click();
  expect(await readFile(await (await localizedDownload).path(), "utf8")).toBe(csv);
  await item.click();
  await cableTab(page);
  const localizedPanel = page.getByRole("region", {
    name: "Kabeldokumentasjon",
    exact: true,
  });
  await expect(localizedPanel.getByRole("row", { name: "Nominell effekt" }).first()).toContainText(
    /240 W\s*Markør\s*Bestått/
  );
});

test("Cable Library converts a pair and retains the chosen identity", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();

  const created = await page.request.post("/api/v1/entities", { data: { name: "USB-C pair", quantity: 1 } });
  const { id } = await created.json();
  // A successful empty wheel response must not create a phantom profile.
  const wheelPath = `/api/v1/entities/${id}/wheel-item`;
  await page.route(`**${wheelPath}`, route => route.fulfill({ status: 204 }));
  const wheelResponse = page.waitForResponse(response => new URL(response.url()).pathname === wheelPath);
  await page.goto(`/item/${id}#cable-profile`);
  await wheelResponse;
  const panel = cablePanel(page);
  await panel.getByText("Batch creation and lot conversion").click();
  await panel.getByLabel("Split this pair", { exact: false }).check();
  await panel.getByText("Prepare units").click();
  await panel.getByLabel("Unit name").first().fill("Red cable");
  await panel.getByLabel("Unit name").last().fill("Black cable");
  const originalAsset = panel.getByRole("radio", { name: "Keep the original item and asset ID on unit 2" });
  await originalAsset.check();
  expect((await originalAsset.boundingBox())!.width).toBeLessThanOrEqual(24);
  await panel.getByText("Preview batch").click();
  await expect(panel.getByText(/Unit 2 · Original item/)).toBeVisible();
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
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();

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
  // A device has ports, and is not called a cable.
  await expect(page.getByRole("region", { name: "Device ports and connections" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Cable profile" })).toHaveCount(0);
  const panel = cablePanel(page);
  await panel.getByText("Device ports and connections").click();
  await panel.getByText("Add port").click();
  await panel.getByLabel("Port label").fill("Desk output");
  await panel.getByLabel("Maximum voltage (mV)").fill("5000");
  await choose(panel.getByLabel("Port connector"), "usb.c");
  await choose(panel.getByLabel("Port role"), "source");
  await panel.getByText("Save port").click();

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

  await panel.getByText("Find a cable", { exact: true }).click();
  const find = page.getByRole("button", { name: "Find compatible cables" });
  await expect(page.getByRole("combobox", { name: "Source port", exact: true })).toHaveText(/Desk output/);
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
  await choose(panel.getByRole("combobox", { name: "Cable item", exact: true }), id);
  await choose(panel.getByLabel("Connected endpoint"), endpoints[0]!.id);
  await panel.getByText("Record connection", { exact: true }).click();
  await expect(panel.getByText("In use", { exact: true })).toBeVisible();
  await page.goto(`/item/${id}?tab=compatibility`);
  await panel.getByText("Device ports and connections").click();
  await panel.getByText("Disconnect", { exact: true }).click();
  await expect(panel.getByText(/^Disconnected /)).toBeVisible();
  await page.goto(`/item/${device}?tab=equipment`);
  await panel.getByText("Device ports and connections").click();
  await expect(panel.getByText(/^Disconnected /)).toBeVisible();
  await panel.getByText("Edit port", { exact: true }).click();
  await expect(panel.getByText(/This port is kept for connection history/)).toBeVisible();
  await expect(panel.getByText("Remove unused port")).toHaveCount(0);
  await choose(panel.getByLabel("Port role"), "sink");
  await panel.getByLabel("Port label").fill("Desk input");
  await panel.getByText("Save port").click();
  await expect(panel.getByText("Desk input", { exact: true })).toBeVisible();
  await panel.getByText("Find a cable", { exact: true }).click();
  await expect(page.getByRole("combobox", { name: "Destination port", exact: true })).toHaveText(/Desk input/);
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
  await page.getByRole("checkbox", { name: "Turn on the cable library for this collection" }).check();
  const updated = page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save", exact: true }).click();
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
      await page.getByRole("button", { name: "Scan or enter a code" }).click();
      await openFilters(page);
      const scanner = page.getByLabel("Asset ID or HomeBox QR link");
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
      await expect(page.getByRole("button", { name: "Fill in filters" })).toBeFocused();
      await page.keyboard.press(nextControl);
      await expect(page.getByLabel("Asset ID", { exact: true })).toBeFocused();
      const search = page.getByRole("button", { name: "Search cables" });
      await expect(search).toBeEnabled();
      await expect(search).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
      await page.getByRole("searchbox", { name: "Name, model or description" }).fill("no matching theme fixture");
      await search.click();
      await expect(page.getByRole("heading", { name: "0 results" })).toBeVisible();
      await expect(page.getByText(/No cable matched/)).toBeVisible();
      await page.getByRole("tab", { name: "Compatibility finder" }).click();
      await expectCableBoundary(page.getByRole("combobox", { name: "Source connector", exact: true }));
    }
  }

  await page.goto("/cables?filters=" + encodeURIComponent(JSON.stringify({ offset: 25 })));
  await expect(page.getByText("This results page is empty. Go to a previous page.")).toBeVisible();
  await page.getByRole("button", { name: "Previous" }).click();
  await expect(page.getByRole("link", { name: /Theme fixture cable/ })).toBeVisible();

  await page.setViewportSize({ width: 390, height: 850 });
  await page.goto(`/item/${id}?tab=equipment`);
  const panel = cablePanel(page);
  await cableTab(page);
  await panel.getByRole("button", { name: "Record cable test" }).click();
  await expectCableBoundary(panel.getByRole("combobox", { name: "Test preset" }));

  const unprofiled = await page.request.post("/api/v1/entities", {
    data: { name: "Unprofiled theme fixture", quantity: 1 },
  });
  expect(unprofiled.ok()).toBeTruthy();
  await page.goto(`/item/${(await unprofiled.json()).id}#cable-profile`);
  await expectCableBoundary(panel.getByRole("combobox", { name: "Template", exact: true }));
});

test("collection settings reset the zone, use saved contact values and keep pending drafts", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  const zone = page.getByRole("combobox", { name: "Garage time zone" });
  const message = page.getByPlaceholder(/Thanks for scanning!/);
  const details = page.getByPlaceholder("Email address, phone number…");
  const button = page.getByRole("button", { name: "Save", exact: true });
  const saved = () => page.waitForResponse(r => r.url().includes("/api/v1/groups") && r.request().method() === "PUT");
  const save = async () => {
    const response = saved();
    await button.click();
    return await response;
  };
  await expect(zone).toHaveText("Server time zone");
  const initial = await save();
  expect(initial.ok()).toBeTruthy();
  expect(initial.request().postDataJSON().garage).not.toHaveProperty("timeZone");
  await expect(zone).toHaveText("Server time zone");

  await chooseZone(zone, "Pacific/Chatham");
  expect((await save()).ok()).toBeTruthy();
  await expect(zone).toHaveText("Pacific/Chatham");
  await chooseZone(zone, "Server time zone");
  const reset = await save();
  expect(reset.ok()).toBeTruthy();
  expect(reset.request().postDataJSON().garage.timeZone).toBe("");
  const serverZone = (await reset.json()).garage.timeZone;
  const visibleZone = serverZone === "UTC" ? "Server time zone" : serverZone.replaceAll("_", " ");
  await expect(zone).toHaveText(visibleZone);

  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route(
    "**/api/v1/groups",
    async route => {
      if (route.request().method() !== "PUT") return route.fallback();
      started.resolve();
      await release.promise;
      await route.continue();
    },
    { times: 1 }
  );
  await message.fill("  First message  ");
  await details.fill("  Saved details  ");
  const pending = saved();
  await button.click();
  await started.promise;
  await message.fill("  Draft while waiting  ");
  release.resolve();
  expect((await pending).ok()).toBeTruthy();
  await expect(message).toHaveValue("  Draft while waiting  ");
  await expect(details).toHaveValue("Saved details");
  expect((await save()).ok()).toBeTruthy();
  await expect(message).toHaveValue("Draft while waiting");
  await page.reload();
  await expect(zone).toHaveText(visibleZone);
  await expect(message).toHaveValue("Draft while waiting");
  await expect(details).toHaveValue("Saved details");

  await page.route(
    "**/api/v1/groups",
    async route => {
      const request = route.request();
      if (request.method() !== "PUT") return route.fallback();
      await route.continue({
        postData: JSON.stringify({ ...request.postDataJSON(), contactMessage: "a".repeat(1001) }),
      });
    },
    { times: 1 }
  );
  await message.fill("Draft kept after validation");
  const invalid = await save();
  expect(invalid.status()).toBe(422);
  const reason = (await invalid.json()).fields.ContactMessage;
  expect(reason).toBeTruthy();
  await expect(page.getByRole("alert").filter({ hasText: reason })).toBeVisible();
  await expect(message).toHaveValue("Draft kept after validation");
});

test("entity type location conversions discard hidden templates and keep literal names", async ({ page }) => {
  await registerOwner(page);
  const templateResponse = await page.request.post("/api/v1/templates", {
    data: { name: "Default fixture", defaultQuantity: 1 },
  });
  expect(templateResponse.ok()).toBeTruthy();
  const template = await templateResponse.json();
  const original = await page.request.post("/api/v1/entity-types", {
    data: { name: "global.welcome", isLocation: false, defaultTemplateId: template.id },
  });
  expect(original.ok(), await original.text()).toBeTruthy();
  const { id } = await original.json();
  await page.goto("/collection/entity-types");
  const card = page.getByText("global.welcome", { exact: true }).locator("../../..");
  await expect(card).toBeVisible();
  const toggle = page.getByRole("checkbox", { name: "This is a type of location" });
  const readType = async (typeId: string) => {
    const list = await page.request.get("/api/v1/entity-types");
    expect(list.ok()).toBeTruthy();
    return (await list.json()).find((type: { id: string }) => type.id === typeId);
  };
  await expect.poll(async () => (await readType(id)).defaultTemplateId).toBe(template.id);
  await card.getByRole("button", { name: "Edit", exact: true }).click();
  await toggle.check();
  await page.getByRole("dialog").getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Convert to location type" }).click();
  await expect(page.getByRole("dialog")).toBeHidden();
  // The question hides the dialog under it, which says nothing about the save.
  await expect.poll(() => readType(id)).toMatchObject({ isLocation: true });
  expect((await readType(id)).defaultTemplateId).toBeUndefined();

  await card.getByRole("button", { name: "Edit", exact: true }).click();
  await toggle.uncheck();
  await page.getByRole("dialog").getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeHidden();
  expect(await readType(id)).toMatchObject({ isLocation: false });
  expect((await readType(id)).defaultTemplateId).toBeUndefined();

  await page.getByRole("main").getByRole("button", { name: "Add", exact: true }).click();
  const create = page.getByRole("dialog", { name: "Add item type" });
  await create.getByRole("textbox", { name: /^Name(?: |$)/ }).fill("menu.home");
  await create.getByRole("combobox", { name: "Template (optional)" }).click();
  await page.getByRole("option", { name: template.name }).click();
  await toggle.check();
  const response = page.waitForResponse(
    result => result.request().method() === "POST" && result.url().endsWith("/entity-types")
  );
  await create.getByRole("button", { name: "Add", exact: true }).click();
  const created = await response;
  expect(created.ok()).toBeTruthy();
  expect(created.request().postDataJSON()).not.toHaveProperty("defaultTemplateId");
  await expect(page.getByText("menu.home", { exact: true })).toBeVisible();
});

test("entity-type submission is single-flight and a refresh retry leaves a reopened form intact", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/entity-types");
  const open = page.getByRole("main").getByRole("button", { name: "Add", exact: true });
  const dialog = page.getByRole("dialog", { name: "Add item type" });
  const name = dialog.getByRole("textbox", { name: /^Name(?: |$)/ });
  const save = dialog.getByRole("button", { name: "Add", exact: true });
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  let writes = 0;
  let failRead = false;
  let retried = false;
  await page.route("**/api/v1/entity-types", async route => {
    if (route.request().method() === "POST") {
      writes++;
      started.resolve();
      await release.promise;
      const response = await route.fetch();
      failRead = true;
      return route.fulfill({ response });
    }
    if (failRead) {
      failRead = false;
      return route.fulfill({ status: 500, json: { error: "synthetic refresh failure" } });
    }
    if (writes) retried = true;
    await route.continue();
  });
  try {
    await open.click();
    await name.fill("One committed fixture");
    await save.click();
    await started.promise;
    await expect(save).toBeDisabled();
    await dialog.locator("form").dispatchEvent("submit");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await open.click();
    await name.fill("Independent newer draft");
    release.resolve();
    await expect(page.getByText("Could not refresh the item types.", { exact: true })).toBeVisible();
    await expect(dialog).toBeVisible();
    await expect(name).toHaveValue("Independent newer draft");
    expect(writes).toBe(1);
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Retry", exact: true }).click();
    await expect(page.getByText("One committed fixture", { exact: true })).toBeVisible();
    expect(retried).toBeTruthy();
    expect(writes).toBe(1);
  } finally {
    release.resolve();
  }
});

for (const failure of ["server error", "transport error"] as const) {
  test(`sign-out keeps the current page after a ${failure} and retries once`, async ({ page }) => {
    await registerOwner(page);
    await page.goto("/collection/settings");
    const button = page.getByTestId("logout-button");
    await expect(button).toBeEnabled();
    let calls = 0;
    let release!: () => void;
    const held = new Promise<void>(resolve => {
      release = resolve;
    });
    await page.route("**/api/v1/users/logout", async route => {
      calls++;
      if (calls === 1) {
        if (failure === "transport error") {
          await route.abort("failed");
        } else {
          await route.fulfill({ status: 500, json: { error: "temporarily unavailable" } });
        }
        return;
      }
      await held;
      await route.continue();
    });
    try {
      await button.click();
      await expect(page.getByText("Could not sign out. Try again.")).toBeVisible();
      await expect(page).toHaveURL(/\/collection\/settings$/);
      await expect(button).toBeEnabled();
      await button.click();
      await expect(button).toBeDisabled();
      await button.evaluate(el => el.dispatchEvent(new MouseEvent("click", { bubbles: true })));
      expect(calls).toBe(2);
      release();
      await expect(page).toHaveURL(/\/$/);
    } finally {
      release();
    }
  });
}

for (const status of [500, 502]) {
  test(`shell retries collection feature discovery after HTTP ${status}`, async ({ page }) => {
    await registerOwner(page);
    const response = await page.request.get("/api/v1/groups");
    expect(response.ok()).toBeTruthy();
    const group = await response.json();
    const configured = await page.request.put("/api/v1/groups", {
      data: { name: group.name, currency: group.currency, garage: { enabled: true } },
    });
    expect(configured.ok()).toBeTruthy();
    const groupPath = (url: URL) => url.pathname === "/api/v1/groups";
    async function isFeatureLookup(request: Request) {
      return request.method() === "GET" && (await request.headerValue("x-tenant")) === group.id;
    }
    let injected = false;
    await page.route(groupPath, async route => {
      if ((await isFeatureLookup(route.request())) && !injected) {
        injected = true;
        await route.fulfill({ status, json: { error: "temporarily unavailable" } });
        return;
      }
      await route.continue();
    });
    const failure = page.waitForResponse(
      async response =>
        groupPath(new URL(response.url())) &&
        response.status() === status &&
        (await isFeatureLookup(response.request()))
    );
    await page.goto("/home");
    await failure;
    await expect(page.getByRole("link", { name: "Garage", exact: true }).first()).toBeVisible();
    await page.keyboard.press("Control+Backquote");
    await expect(
      page.getByRole("dialog", { name: "Quick menu" }).getByRole("option", { name: "Garage" })
    ).toBeVisible();
  });
}

test("shell updates the greeting when the profile becomes available without a reload", async ({ page }) => {
  await registerOwner(page);
  await page.route("**/api/v1/users/self", route => route.abort("failed"));
  await page.goto("/home");
  const fallback = page.getByText("Welcome, User", { exact: true });
  await expect(fallback).toBeVisible();
  await page.unroute("**/api/v1/users/self");
  await page.getByRole("link", { name: "Locations", exact: true }).first().click();
  await expect(page.getByText("Welcome, Garage Owner", { exact: true })).toBeVisible();
});

test("an expired session still leaves the protected page on sign-out", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/settings");
  let calls = 0;
  await page.route("**/api/v1/users/logout", route => {
    calls++;
    return route.fulfill({ status: 401, json: { error: "expired session" } });
  });
  await page.getByTestId("logout-button").click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByText("Could not sign out. Try again.")).toHaveCount(0);
  expect(calls).toBe(1);
});

test("a collection feature response cannot enable Garage after switching collections", async ({ page }) => {
  await registerOwner(page);
  const response = await page.request.get("/api/v1/groups");
  expect(response.ok()).toBeTruthy();
  const group = await response.json();
  const second = await addCollection(page, "Collection with Garage");
  const configured = await page.request.put("/api/v1/groups", {
    headers: { "X-Tenant": second.id },
    data: { name: "Collection with Garage", currency: group.currency, garage: { enabled: true } },
  });
  expect(configured.ok()).toBeTruthy();
  await page.goto("/home");
  await expect.poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBe(group.id);

  const selectCollection = async (name: string) => {
    await page.getByRole("combobox", { name: "Select collection" }).click();
    await Promise.all([page.waitForNavigation(), page.getByRole("option", { name, exact: true }).click()]);
  };
  const held = Promise.withResolvers<void>();
  const requested = Promise.withResolvers<void>();
  const settled = Promise.withResolvers<void>();
  await page.route("**/api/v1/groups", async route => {
    const request = route.request();
    if (request.method() === "GET" && request.headers()["x-tenant"] === second.id) {
      requested.resolve();
      const result = await route.fetch();
      await held.promise;
      await route.fulfill({ response: result }).catch(() => {});
      settled.resolve();
      return;
    }
    await route.continue();
  });
  try {
    await selectCollection("Collection with Garage");
    await requested.promise;
    await expect.poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBe(second.id);
    await selectCollection(group.name);
    await expect.poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBe(group.id);
    held.resolve();
    await settled.promise;
    await expect(page.getByRole("link", { name: "Garage", exact: true })).toHaveCount(0);
    await selectCollection("Collection with Garage");
    await expect(page.getByRole("link", { name: "Garage", exact: true }).first()).toBeVisible();
  } finally {
    held.resolve();
  }
});
