import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";
import { setUpItemAs, setupGarage } from "./garage-fixture";
import { choose, fillLength } from "./form-controls";

// These tests inject API failures with page.route. A controlling worker can
// bypass those routes. Worker behavior is covered in offline.browser.spec.ts.
test.use({ serviceWorkers: "block" });

test("A01 US01 US05 one vehicle page from Garage and inventory with private reveal", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", { headers, data: { name: "Touring car", quantity: 1 } });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const root = "/api/v1/entities/" + id;
  const vin = "1M8GDM9AXKP042788";
  const saved = await request.put(root + "/vehicle", {
    headers,
    data: { kind: "automobile", vin, requestKey: crypto.randomUUID(), reviewIdentifiers: true },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  await setSessionCookies(page, session);
  const reads: string[] = [];
  page.on("request", r => {
    const url = new URL(r.url());
    if (r.method() === "GET" && !(url.pathname === root && url.searchParams.get("inventoryOnly") === "1"))
      reads.push(url.pathname);
  });
  await page.goto("/garage/" + id + "?qr&x=a%20b&x=a+b");
  await expect(page).toHaveURL(url => url.pathname === "/item/" + id);
  await expect(page.getByRole("heading", { name: "Touring car", exact: true })).toBeVisible();
  const tabs = page.getByRole("tablist", { name: "Item sections" }).getByRole("tab");
  await expect(tabs).toHaveCount(9);
  expect(page.url()).toContain("qr&x=a%20b&x=a+b");
  await expect(page.getByText(vin)).toHaveCount(0);
  expect(reads).not.toContain(root);
  expect(reads).not.toContain(root + "/vehicle");
  expect(reads).not.toContain(root + "/service-history");
  await page.getByRole("button", { name: /show identifiers/i }).click();
  await expect(page.getByText(vin)).toBeVisible();
  await tabs.filter({ hasText: "More" }).click();
  await expect(page).toHaveURL(/tab=more/);
  expect(page.url()).toContain("qr&x=a%20b&x=a+b");
  await expect(page.getByText(vin)).toHaveCount(0);
  await page.goBack();
  await expect(tabs.first()).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText(vin)).toHaveCount(0);
  await page.goto("/item/" + id + "?tab=attachments");
  await expect(page).toHaveURL(/tab=files/);
  await expect(tabs.nth(1)).toHaveAttribute("aria-selected", "true");
});

test("A02 US02 cancel and resume setup on an eligible ordinary item", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", { headers, data: { name: "Commuter", quantity: 1 } });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  await setSessionCookies(page, session);
  await page.setViewportSize({ width: 360, height: 740 });
  await page.goto("/garage/" + id);
  await expect(page).toHaveURL(/tab=issues/);
  await setUpItemAs(page, "Vehicle");
  await choose(page.getByLabel("Vehicle type"), "bicycle");
  await page.getByRole("button", { name: "Cancel", exact: true }).first().click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Discard changes" }).click();
  await expect(page.getByRole("tab", { name: "Issues" })).toHaveAttribute("aria-selected", "true");
  const before = await request.get("/api/v1/entities/" + id + "/detail-context", { headers });
  expect((await before.json()).profile).toBe("ordinary");
  await page.reload();
  await setUpItemAs(page, "Vehicle");
  await choose(page.getByLabel("Vehicle type"), "bicycle");
  await page.getByRole("textbox", { name: "Frame number" }).fill("fixture-frame");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === "/item/" + id && !url.search);
  await expect(page.getByRole("tab", { name: "Overview" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("fixture-frame")).toHaveCount(0);
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Delete" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Set up this item as" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("button", { name: "Increase quantity" })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();
  const after = await request.get("/api/v1/entities/" + id + "/detail-context", { headers });
  expect((await after.json()).garage.profile).toMatchObject({ revision: 1, kind: "bicycle" });
});

test("US03 Vehicle sections load on demand and retain a single item header", async ({ page, request }, testInfo) => {
  const { headers, session } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", { headers, data: { name: "2018 Volvo V60", quantity: 1 } });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const saved = await request.put("/api/v1/entities/" + id + "/vehicle", {
    headers,
    data: { kind: "automobile", modelYear: 2018, requestKey: crypto.randomUUID() },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  const meters = `/api/v1/entities/${id}/meters`;
  const odometer = await request.post(meters, {
    headers,
    data: {
      name: "Odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      requestKey: "odometer",
    },
  });
  expect(odometer.ok(), await odometer.text()).toBeTruthy();
  const reading = await request.post(meters + "/" + (await odometer.json()).id + "/readings", {
    headers,
    data: { requestKey: "initial", at: { date: "2026-12-20", order: 1 }, rawValue: "41820", unit: "mi" },
  });
  expect(reading.ok(), await reading.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto("/item/" + id);
  const tabs = page.getByRole("tablist", { name: "Item sections" }).getByRole("tab");
  await expect(tabs).toHaveCount(9);
  await expect(page.getByRole("button", { name: /Latest confirmed reading/ })).toContainText("41,820");
  const names = [
    "Overview",
    "Attachments",
    "Maintenance",
    "Issues",
    "Ownership",
    "Equipment",
    "Usage",
    "More",
    "History",
  ];
  for (const [i, name] of names.entries()) {
    await expect(tabs.nth(i)).toHaveText(name);
    await tabs.nth(i).click();
    await expect(tabs.nth(i)).toHaveAttribute("aria-selected", "true");
    await expect(page.getByRole("heading", { name: "2018 Volvo V60", exact: true })).toHaveCount(1);
    await expect(page.getByRole("tabpanel", { name, exact: true })).toBeVisible();
    if (process.env.ADAPTIVE_SCREENSHOTS && testInfo.project.name === "chromium") {
      await page.waitForLoadState("networkidle");
      await page.screenshot({ path: process.env.ADAPTIVE_SCREENSHOTS + "/" + name + ".png", fullPage: true });
    }
  }
});

test("A14 US29 failed context never offers setup and retry preserves the section", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", { headers, data: { name: "Tool", quantity: 1 } });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  await setSessionCookies(page, session);
  const path = "/item/" + id + "?tab=issues&x=a%20b&x=a+b";
  await page.route(
    "**/entities/" + id + "/detail-context",
    route => route.fulfill({ status: 500, json: { error: "temporary failure" } }),
    { times: 1 }
  );
  await page.goto(path);
  await expect(page.getByRole("button", { name: "More actions", exact: true })).toHaveCount(0);
  await expect(page.getByRole("alert").filter({ hasText: "Failed to load item" })).toBeVisible();
  await page.getByRole("button", { name: "Try again", exact: true }).click();
  await expect(page.getByRole("tab", { name: "Issues" })).toHaveAttribute("aria-selected", "true");
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Set up this item as" })).toBeVisible();
  expect(page.url()).toContain("x=a%20b&x=a+b");
});

test("A12 US04 edit profile and inventory in one write without loading hidden identifiers", async ({
  page,
  request,
}) => {
  const { headers, session } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", { headers, data: { name: "Blue sedan", quantity: 1 } });
  const { id } = await created.json();
  const root = "/api/v1/entities/" + id;
  const vin = "1M8GDM9AXKP042788";
  const saved = await request.put(root + "/vehicle", {
    headers,
    data: { kind: "automobile", vin, requestKey: crypto.randomUUID(), reviewIdentifiers: true },
  });
  expect(saved.ok()).toBeTruthy();
  await setSessionCookies(page, session);
  const writes: string[] = [];
  const privateReads: string[] = [];
  page.on("request", r => {
    if (!r.url().includes(root)) return;
    if (r.method() === "PUT") writes.push(new URL(r.url()).pathname);
    if (
      r.method() === "GET" &&
      ((new URL(r.url()).pathname === root && new URL(r.url()).searchParams.get("inventoryOnly") !== "1") ||
        r.url().includes("identifiers=true"))
    )
      privateReads.push(r.url());
  });
  await page.goto("/item/" + id + "?tab=usage");
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await page.getByLabel("Trim", { exact: true }).fill("Special");
  await page.getByRole("textbox", { name: "Name", exact: true }).fill("Silver sedan");
  expect(privateReads).toEqual([]);
  await expect(page.getByLabel("VIN", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Silver sedan", exact: true })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Usage", exact: true })).toHaveAttribute("aria-selected", "true");
  expect(writes).toEqual([root + "/detail-edit"]);
  const vehicle = await request.get(root + "/vehicle?identifiers=true", { headers });
  expect((await vehicle.json()).profile).toMatchObject({ trim: "Special", revision: 2, identifiers: { vin } });
});

test("A12 US04 retry a committed save after losing the response", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", { headers, data: { name: "Family car", quantity: 1 } });
  const { id } = await created.json();
  await setSessionCookies(page, session);
  const writes: string[] = [];
  await page.route("**/entities/" + id + "/detail-edit*", async route => {
    if (route.request().method() !== "PUT") return route.continue();
    writes.push(route.request().postData()!);
    if (writes.length > 1) return route.continue();
    const saved = await route.fetch();
    expect(saved.ok()).toBeTruthy();
    await route.abort("failed");
  });
  await page.goto("/item/" + id + "/edit?setup=vehicle");
  await page.getByLabel("Trim", { exact: true }).fill("Touring");
  const save = page.getByRole("button", { name: "Save", exact: true });
  await save.click();
  await expect(page.getByRole("alert").filter({ hasText: "could not be confirmed" })).toBeFocused();
  const retry = page.getByRole("button", { name: "Retry original save" });
  // An answer already on its way counts as proof of being online, so drop the
  // connection again when one lands right after it went.
  await expect(async () => {
    await page.context().setOffline(false);
    await page.context().setOffline(true);
    await expect(page.getByTestId("offline-banner")).toBeVisible({ timeout: 1000 });
    await expect(retry).toBeDisabled({ timeout: 1000 });
  }).toPass({ timeout: 10000 });
  await page.context().setOffline(false);
  await page
    .getByTestId("offline-banner")
    .getByRole("button", { name: "Retry connection" })
    .click({ timeout: 1500 })
    .catch(() => undefined);
  await expect(retry).toBeEnabled({ timeout: 10000 });
  await expect(page.getByLabel("Trim", { exact: true })).toHaveValue("Touring");
  await retry.click();
  await expect(page.getByRole("tab", { name: "Overview" })).toBeVisible();
  expect(writes).toHaveLength(2);
  expect(writes[1]).toBe(writes[0]);
  const after = await request.get("/api/v1/entities/" + id + "/detail-context", { headers });
  expect((await after.json()).garage.profile).toMatchObject({ revision: 1, trim: "Touring" });
});

test("A04 US17 US18 linked fuel and reading appear once in All and in each filter", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request, "America/Chicago");
  const created = await request.post("/api/v1/entities", { headers, data: { name: "Hybrid car", quantity: 1 } });
  const { id } = await created.json();
  const root = "/api/v1/entities/" + id;
  const profile = await request.put(root + "/vehicle", {
    headers,
    data: { kind: "automobile", requestKey: crypto.randomUUID() },
  });
  expect(profile.ok()).toBeTruthy();
  const meter = await request.post(root + "/meters", {
    headers,
    data: {
      name: "Odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      requestKey: "meter",
    },
  });
  const observation = await request.post(root + "/meters/" + (await meter.json()).id + "/readings", {
    headers,
    data: {
      at: { date: "2026-12-26", order: 1, time: "12:00" },
      rawValue: "41820",
      unit: "mi",
      requestKey: "stop-reading",
    },
  });
  expect(observation.ok()).toBeTruthy();
  const fuel = await request.post(root + "/energy", {
    headers,
    data: {
      at: "2026-12-26T18:00:00Z",
      stream: "fuel",
      energyType: "gasoline",
      basis: "dispensed",
      quantity: "12.1",
      unit: "gal_us",
      readingId: (await observation.json()).id,
      price: { amount: "42.35" },
      requestKey: "stop",
    },
  });
  expect(fuel.ok(), await fuel.text()).toBeTruthy();
  const charge = await request.post(root + "/energy", {
    headers,
    data: {
      at: "2026-12-26T20:00:00Z",
      stream: "charging",
      energyType: "electricity",
      basis: "battery",
      quantity: "20.125",
      unit: "kWh",
      price: { amount: "4.50" },
      requestKey: "charge",
    },
  });
  expect(charge.ok(), await charge.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.setViewportSize({ width: 360, height: 740 });
  await page.goto("/item/" + id + "?tab=usage");
  const log = page.getByRole("region", { name: "Usage log", exact: true });
  await expect(log).toContainText("41,820");
  await expect(log).toContainText("42.35");
  await expect(log.getByRole("listitem")).toHaveCount(2);
  await expect(log.getByRole("listitem").filter({ hasText: "41,820" })).toContainText("42.35");
  const filters = page.getByRole("group", { name: "Usage", exact: true });
  await filters.getByRole("button", { name: "Readings" }).click();
  await expect(page.getByRole("region", { name: "Usage", exact: true })).toContainText("41,820");
  await expect(log).toBeHidden();
  const fuelButton = filters.getByRole("button", { name: "Fuel", exact: true });
  const filtered = page.waitForResponse(
    r => r.url().includes(root + "/energy?") && new URL(r.url()).searchParams.get("stream") === "fuel" && r.ok()
  );
  await fuelButton.click();
  await filtered;
  await expect(fuelButton).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("region", { name: "Usage", exact: true })).toBeHidden();
  await expect(filters.getByRole("button", { name: "Charging", exact: true })).toBeVisible();
  await expect(page.getByText(/20.125 kWh/)).toBeHidden();
  await expect(page.getByRole("heading", { name: "Fuel and charging" })).toBeVisible();
  await filters.getByRole("button", { name: "All", exact: true }).click();
  await expect(log.getByRole("listitem")).toHaveCount(2);
  await expect(log.getByRole("listitem").filter({ hasText: "41,820" })).toContainText("42.35");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();

  // Nothing takes the place of a correction that is being written.
  const meterPanel = page.getByRole("region", { name: "Usage", exact: true });
  const correct = page.getByRole("button", { name: "Correct reading" }).locator("visible=true");
  await correct.click();
  await meterPanel.getByLabel("Reason for correction").fill("Checked the original note");
  await expect(correct).toHaveCount(0);
  await expect(meterPanel.getByRole("button", { name: "Add meter" })).toHaveCount(0);
  await expect(meterPanel.getByRole("combobox", { name: "Meter", exact: true })).toBeDisabled();
  await meterPanel.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(correct).toHaveCount(1);
  await expect(meterPanel.getByRole("button", { name: "Add meter" })).toBeVisible();
});

for (const control of ["tag", "checkbox", "switch"]) {
  test("A10 US04 discard guard for a single " + control + " change", async ({ page, request }) => {
    const { headers, session } = await setupGarage(request);
    const created = await request.post("/api/v1/entities", { headers, data: { name: "Inspection kit", quantity: 1 } });
    const { id } = await created.json();
    const tag = await request.post("/api/v1/tags", {
      headers,
      data: { name: "Equipment label", description: "", color: "", icon: "" },
    });
    expect(tag.ok()).toBeTruthy();
    await setSessionCookies(page, session);
    await page.goto("/item/" + id + "/edit");
    if (control === "tag") {
      await page.getByRole("combobox", { name: "Tags", exact: true }).click();
      await page.getByRole("option", { name: "Equipment label" }).click();
      await page.keyboard.press("Escape");
    } else if (control === "switch") {
      await page.locator("#sync-child-locations").click();
    } else {
      await page.getByRole("checkbox", { name: "Insured", exact: true }).click();
    }
    await page.getByRole("button", { name: "Cancel", exact: true }).first().click();
    const prompt = page.getByRole("alertdialog");
    await expect(prompt).toContainText("Discard unsaved changes?");
    await prompt.getByRole("button", { name: "Discard changes" }).click();
    await expect(page).toHaveURL(url => url.pathname === "/item/" + id);
  });
}

test("A12 US04 correct negative quantity and check the saved version after a server failure", async ({
  page,
  request,
}) => {
  const { headers, session } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", { headers, data: { name: "Spare kit", quantity: 1 } });
  const { id } = await created.json();
  await setSessionCookies(page, session);
  await page.goto("/item/" + id + "/edit");
  const quantity = page.getByRole("spinbutton", { name: /Quantity/ });
  await quantity.fill("-1");
  const save = page.getByRole("button", { name: "Save", exact: true });
  const invalid = page.waitForResponse(r => r.request().method() === "PUT" && r.url().includes("/detail-edit"));
  await save.click();
  expect((await invalid).status()).toBeGreaterThanOrEqual(400);
  expect((await invalid).status()).toBeLessThan(500);
  await expect(page.getByRole("alert").filter({ hasText: "Quantity must" })).toBeVisible();
  await quantity.fill("2");
  await page.route(
    url => url.pathname === "/api/v1/entities/" + id + "/detail-edit",
    route => route.fulfill({ status: 503, json: { error: "unavailable" } }),
    { times: 1 }
  );
  await save.click();
  await page.getByRole("button", { name: "Check saved version" }).click();
  await expect(quantity).toHaveValue("2");
  await quantity.fill("3");
  await save.click();
  await expect(page).toHaveURL(url => url.pathname === "/item/" + id);
  const after = await request.get("/api/v1/entities/" + id, { headers });
  expect((await after.json()).quantity).toBe(3);
});

test("A14 retries the Garage redirect after a transient error", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const { id } = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Retry garage", quantity: 1 } })
  ).json();
  await setSessionCookies(page, session);
  await page.route("**/entities/" + id + "/detail-context", route => route.fulfill({ status: 503, json: {} }), {
    times: 1,
  });
  await page.goto("/garage/" + id);
  await page.getByRole("alert").getByRole("button", { name: "Try again" }).click();
  await expect(page).toHaveURL(url => url.pathname === "/item/" + id);
  await expect(page.getByRole("heading", { name: "Retry garage", exact: true })).toBeVisible();
});

test("US04 reconciles queued quantity on return before applying another change", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const { id } = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Washers", quantity: 5 } })
  ).json();
  const root = "/api/v1/entities/" + id;
  await setSessionCookies(page, session);
  await page.goto("/item/" + id);
  const gate = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === root,
    async route => {
      if (route.request().method() === "PATCH") await gate.promise;
      await route.continue();
    }
  );
  const plus = page.getByRole("button", { name: "Increase quantity" });
  try {
    await plus.click();
    await plus.click();
    await plus.click();
    await page.getByRole("link", { name: "Home", exact: true }).first().click();
    await expect(page).toHaveURL("/home");
    await page.goBack();
    await plus.click();
  } finally {
    gate.resolve();
  }
  await expect.poll(async () => (await (await request.get(root, { headers })).json()).quantity).toBe(9);
  await expect(plus.locator("..").locator("..")).toContainText("9");
});

test("US17 ordinary meter changes refresh the mounted Maintenance schedule", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const { id } = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Workshop press", quantity: 1 } })
  ).json();
  const root = "/api/v1/entities/" + id;
  await setSessionCookies(page, session);
  const first = page.waitForResponse(r => new URL(r.url()).pathname === root + "/schedules");
  await page.goto("/item/" + id + "?tab=maintenance&section=plans");
  await first;
  await setUpItemAs(page, "Meters, parts and ports");
  await page.getByRole("button", { name: "Add meter" }).click();
  await page.getByLabel("Meter name").fill("Press counter");
  const reloaded = page.waitForResponse(r => new URL(r.url()).pathname === root + "/schedules" && r.ok());
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await reloaded;
  await page.getByRole("tab", { name: "Maintenance" }).click();
  await expect(page.getByTestId("service-schedules")).toBeVisible();
});

test("US25 A07 More pages activity and separates retryable Contents from installed equipment", async ({
  page,
  request,
}) => {
  const { headers, session } = await setupGarage(request);
  const { id } = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Service wagon", quantity: 1 } })
  ).json();
  const root = "/api/v1/entities/" + id;
  const vehicle = await request.put(root + "/vehicle", {
    headers,
    data: { kind: "automobile", requestKey: "vehicle" },
  });
  expect(vehicle.ok()).toBeTruthy();
  const child = await request.post("/api/v1/entities", {
    headers,
    data: { name: "First aid kit", quantity: 1, parentId: id },
  });
  expect(child.ok()).toBeTruthy();
  for (let i = 0; i < 31; i++) {
    const entry = await request.post(root + "/maintenance", {
      headers,
      data: { name: "Check " + i, completedDate: "2025-02-28", cost: "1" },
    });
    expect(entry.ok()).toBeTruthy();
  }
  await setSessionCookies(page, session);
  await page.route(
    url => url.pathname === "/api/v1/entities" && url.search.includes(id),
    route => route.fulfill({ status: 503, json: {} }),
    { times: 1 }
  );
  await page.goto("/item/" + id + "?tab=activity");
  const activity = page.getByRole("region", { name: "Recent activity", exact: true });
  await expect(activity.getByRole("listitem")).toHaveCount(30);
  await activity.getByRole("button", { name: "Load more" }).click();
  await expect(activity.getByText(/^Check \d+$/)).toHaveCount(31);
  const more = page.getByRole("navigation", { name: "More", exact: true });
  await more.getByRole("button", { name: "Contents" }).click();
  await expect(page).toHaveURL(/tab=more&section=contents/);
  await page.getByRole("alert").getByRole("button", { name: "Retry" }).click();
  await expect(page.getByRole("link", { name: /First aid kit/ }).first()).toBeVisible();
  const added = await request.post(root + "/maintenance", {
    headers,
    data: { name: "Changed while away", completedDate: "2025-04-02", cost: "2" },
  });
  expect(added.ok()).toBeTruthy();
  await page.goBack();
  await expect(activity.getByText("Changed while away")).toBeVisible();
});

test("A13 nested Maintenance stays single after tab history", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const { id } = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Drill", quantity: 1 } })
  ).json();
  await setSessionCookies(page, session);
  await page.goto("/item/" + id + "/maintenance");
  const history = page.getByRole("heading", { name: "Service history" });
  await expect(history).toHaveCount(1);
  // An item without service plans is not asked to make one here.
  await expect(page.getByTestId("service-schedules")).toHaveCount(0);
  await page.getByRole("link", { name: "Overview", exact: true }).click();
  await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
  await expect(history).toHaveCount(1);
  await page.goBack();
  await page.goBack();
  await expect(page).toHaveURL(/\/maintenance$/);
  await expect(history).toHaveCount(1);
});

test("A12 US23 independent uploads survive cancellation and atomic vehicle save", async ({ page, request }) => {
  const { headers, session } = await setupGarage(request);
  const { id } = await (await request.post("/api/v1/entities", { headers, data: { name: "Van", quantity: 1 } })).json();
  const root = "/api/v1/entities/" + id;
  expect(
    (await request.put(root + "/vehicle", { headers, data: { kind: "automobile", requestKey: "upload-setup" } })).ok()
  ).toBeTruthy();
  await setSessionCookies(page, session);
  for (const save of [false, true]) {
    await page.goto("/item/" + id + "/edit");
    const trim = page.getByLabel("Trim", { exact: true });
    await trim.fill("Touring");
    await page.getByRole("textbox", { name: "Name", exact: true }).fill("Touring van");
    const file = save ? "photo.png" : "notes.txt";
    await page.getByTestId("attach-file-input").setInputFiles(
      save
        ? {
            name: file,
            mimeType: "image/png",
            buffer: Buffer.from(
              "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhWpEfQAAAABJRU5ErkJggg==",
              "base64"
            ),
          }
        : { name: file, mimeType: "text/plain", buffer: Buffer.from("workshop notes") }
    );
    await expect(page.getByRole("listitem").filter({ hasText: file })).toHaveCount(1);
    const persisted = async () => (await request.get(root + "/detail-edit", { headers })).json();
    const stored = await persisted();
    expect(stored.item.name).toBe("Van");
    expect(stored.vehicle.trim).not.toBe("Touring");
    expect(stored.item.attachments).toHaveLength(save ? 2 : 1);
    await expect(trim).toHaveValue("Touring");
    if (!save) {
      await page.getByRole("button", { name: "Cancel", exact: true }).first().click();
      await page.getByRole("alertdialog").getByRole("button", { name: "Discard changes" }).click();
    } else {
      await page.getByRole("button", { name: "Save", exact: true }).click();
    }
    await expect(page).toHaveURL(url => url.pathname === "/item/" + id);
    const result = await persisted();
    expect(result.item.name).toBe(save ? "Touring van" : "Van");
    expect(result.item.attachments).toHaveLength(save ? 2 : 1);
    if (save) expect(result.vehicle.trim).toBe("Touring");
  }
});

test("A17 A15 US36 US33 reconcile a second writer while retaining spool and test drafts", async ({ page, request }) => {
  const { session, headers, group } = await setupGarage(request);
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: group.name, currency: group.currency, cablesEnabled: true },
      })
    ).ok()
  ).toBe(true);
  const { id } = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Shared spool", quantity: 1 } })
  ).json();
  const root = "/api/v1/entities/" + id;
  expect(
    (
      await request.put(root + "/cable-profile", {
        headers,
        data: {
          requestKey: crypto.randomUUID(),
          profile: { kind: "bulk_wire_spool", lengthMm: 10000, lengthEvidence: "marked" },
        },
      })
    ).ok()
  ).toBe(true);
  const measure = async (remainingMm: number) => {
    const { revision } = await (await request.get(root + "/wire-stock", { headers })).json();
    const saved = await request.post(root + "/wire-stock", {
      headers,
      data: { remainingMm, expectedRevision: revision, source: "Other session", requestKey: crypto.randomUUID() },
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
  };
  await setSessionCookies(page, session);
  const inactive: string[] = [];
  page.on("request", req => {
    if (/\/(wire-stock|cable-tests|cable-connections)$/.test(new URL(req.url()).pathname)) inactive.push(req.url());
  });
  await page.goto("/item/" + id);
  await expect(page.getByText(/^Remaining: /).first()).toBeVisible();
  expect(inactive).toEqual([]);
  await measure(9000);
  await page.getByRole("tab", { name: "Cable", exact: true }).click();
  const panel = page.getByRole("tabpanel", { name: "Cable", exact: true });
  const accept = panel.getByRole("button", { name: /Stock changed/ });
  await expect(panel.getByText("Remaining: 9 m")).toBeVisible();
  await panel.getByText("Measure wire stock").click();
  await fillLength(panel, "Remaining length", "6");
  await panel.getByLabel("Measurement source", { exact: true }).fill("My measurement");
  await measure(7900);
  const save = panel.getByText("Record measurement");
  await save.click();
  await expect(accept).toBeVisible();
  await expect(save).toBeDisabled();
  await expect(panel.getByText("Remaining: 7.9 m")).toBeVisible();
  await expect(panel.getByRole("spinbutton", { name: "Remaining length", exact: true })).toHaveValue("6");
  await accept.click();
  await save.click();
  await expect(panel.getByText("Remaining: 6 m")).toBeVisible();
  await expect(accept).toHaveCount(0);
  // Hold the outage through any reload triggered by the new stock revision.
  const history = (url: URL) => url.pathname === root + "/cable-tests";
  await page.route(history, route => route.fulfill({ status: 503, json: {} }));
  await page.reload();
  const tests = page.getByRole("region", { name: "Cable evidence" });
  const retry = tests.getByRole("button", { name: "Retry" });
  await expect(retry).toBeVisible();
  await page.unroute(history);
  await retry.click();
  await tests.getByText("Record cable test").click();
  await choose(tests.getByRole("combobox", { name: "Test preset" }), "Documented claim");
  await choose(tests.getByRole("combobox", { name: "Property", exact: true }), "wire.gauge");
  await choose(tests.getByRole("combobox", { name: "Support", exact: true }), "supported");
  await tests.getByLabel("Value (AWG)").fill("16");
  await measure(5000);
  await tests.getByText("Preview test").click();
  await tests.getByRole("button", { name: /The cable changed. Check this test/ }).click();
  await expect(tests.getByLabel("Value (AWG)")).toHaveValue("16");
  await tests.getByText("Preview test").click();
  await tests.getByText("Confirm test").click();
  await expect(tests.getByText("Cable test saved.")).toBeVisible();
});
