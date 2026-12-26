import { expect, test, type APIRequestContext } from "@playwright/test";
import { setSessionCookies } from "./session";
import { GarageLifecycle, type VehicleListEntry } from "../../lib/api/types/data-contracts";

const fixtureVIN = "PRE-STANDARD-7";

function vehicleRow(name: string): VehicleListEntry {
  const entityId = crypto.randomUUID();
  return {
    entityId,
    name,
    kind: "motorcycle",
    lifecycle: GarageLifecycle.Active,
    openIssues: 0,
    manufacturer: "Fixture Motors",
    model: "Touring",
    modelYear: 2020,
    item: {
      id: entityId,
      name,
      description: "Vehicle inventory notes",
      manufacturer: "Fixture Motors",
      modelNumber: "Touring",
      archived: false,
      assetId: "000042",
      createdAt: "2026-12-25T00:00:00Z",
      updatedAt: "2026-12-25T00:00:00Z",
      soldDate: "",
      insured: false,
      itemCount: 0,
      purchasePrice: 0,
      quantity: 1,
      tags: [],
    },
  };
}

async function setupGarage(request: APIRequestContext) {
  const email = `garage-vehicle-${crypto.randomUUID()}@example.com`;
  const password = "Garage fixture password";
  await expect(async () => {
    const response = await request.post("/api/v1/users/register", { data: { name: "Garage Driver", email, password } });
    expect(response.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  const session = await login.json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: group.name, currency: group.currency, garage: { enabled: true } },
      })
    ).ok()
  ).toBeTruthy();
  return { session, headers, group };
}

test("sets up, edits, and finds vehicles on a narrow phone", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 360, height: 740 });
  const { session, headers } = await setupGarage(request);
  const makeTag = async (name: string, parentId?: string) => {
    const response = await request.post("/api/v1/tags", { headers, data: { name, parentId } });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const parent = await makeTag("Vehicle candidates");
  expect(
    (
      await request.put(`/api/v1/tags/${parent}`, { headers, data: { name: "Vehicle candidates", isVehicle: true } })
    ).ok()
  ).toBeTruthy();
  const child = await makeTag("Old cars", parent);
  const carResponse = await request.post("/api/v1/entities", {
    headers,
    data: { name: "1965 Fixture", quantity: 1, tagIds: [child], manufacturer: "Example", modelNumber: "Touring" },
  });
  expect(carResponse.ok()).toBeTruthy();
  const car = await carResponse.json();
  const bikeResponse = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Untagged bike", quantity: 1, tagIds: [] },
  });
  expect(bikeResponse.ok()).toBeTruthy();
  const bike = await bikeResponse.json();

  await setSessionCookies(page, session);
  await page.goto("/garage");
  await expect(page.getByRole("button", { name: "Add vehicle" })).toBeVisible();
  await page.getByRole("button", { name: "Add vehicle" }).click();
  await expect(page.getByRole("link", { name: /1965 Fixture/ })).toBeVisible();
  await expect(page.getByRole("link", { name: /Untagged bike/ })).toHaveCount(0);
  await page.getByRole("link", { name: /1965 Fixture/ }).click();
  await page.getByRole("button", { name: "Set up vehicle" }).click();
  await page.getByLabel("Model year").fill("1965");
  await page.getByLabel("VIN", { exact: true }).fill(fixtureVIN);
  await page.getByRole("button", { name: "Save profile" }).click();
  await expect(page.getByRole("alert")).toContainText("nonstandard format");
  await page.getByRole("button", { name: "Save with these warnings" }).click();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByText(fixtureVIN, { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Show identifiers" }).press("Enter");
  await expect(page.getByText(fixtureVIN, { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Edit profile" }).click();
  await page.getByLabel("Trim", { exact: true }).fill("Original trim");
  await page.getByRole("button", { name: "Save profile" }).click();
  await expect(page.getByText("Original trim", { exact: true })).toBeVisible();
  const screenFits = await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
  expect(screenFits).toBeTruthy();

  await page.goto("/garage");
  await page.getByRole("button", { name: "Add vehicle" }).click();
  await page.getByRole("button", { name: "All eligible items" }).first().click();
  await page.getByRole("heading", { name: "Untagged bike", exact: true }).click();
  await page.getByRole("button", { name: "Set up vehicle" }).click();
  await page.getByLabel("Vehicle type").selectOption("bicycle");
  await expect(page.getByRole("textbox", { name: "Frame number" })).toBeVisible();
  await expect(page.getByLabel("VIN", { exact: true })).toHaveCount(0);
  await page.getByRole("textbox", { name: "Frame number" }).fill("fixture bicycle frame");
  await page.getByRole("button", { name: "Save profile" }).click();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/garage/${bike.id}$`));

  // Rename, remove the vehicle tag and sell the same inventory item.
  const sold = await request.put(`/api/v1/entities/${car.id}`, {
    headers,
    data: { ...car, name: "Former fixture car", tagIds: [], soldDate: "2026-05-01", entityTypeId: car.entityType.id },
  });
  expect(sold.ok()).toBeTruthy();
  await page.goto("/garage");
  await page.getByRole("button", { name: "Former vehicles" }).click();
  const card = page.getByRole("button", { name: "Card", exact: true });
  const table = page.getByRole("button", { name: "Table", exact: true });
  await expect(card).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("heading", { name: "Former fixture car" })).toBeVisible();
  await table.click();
  await expect(table).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("table").getByText("1965 · Example · Touring · Automobile")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();
  await page.reload();
  await expect(page.getByRole("button", { name: "Table", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Former vehicles" }).click();
  await expect(table).toHaveAttribute("aria-pressed", "true");
  await page
    .getByRole("table")
    .getByRole("link", { name: /Former fixture car/ })
    .click();
  await expect(page.getByRole("heading", { name: "Former fixture car" })).toBeVisible();
  await expect(page.getByText("Vehicle sold")).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/garage/${car.id}$`));
});

test("switches collections without exposing a vehicle from the previous collection", async ({ page, request }) => {
  test.setTimeout(90_000);
  const { session, headers, group } = await setupGarage(request);
  const newGroup = await request.post("/api/v1/groups", { headers, data: { name: "Other Garage collection" } });
  expect(newGroup.ok()).toBeTruthy();
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Vehicle in first collection", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const enabled = await request.put(`/api/v1/entities/${id}/vehicle`, {
    headers,
    data: { kind: "motorcycle", requestKey: "collection-check" },
  });
  expect(enabled.ok()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}`);
  await expect(page.getByRole("heading", { name: "Vehicle in first collection" })).toBeVisible();
  const collectionPicker = page.getByRole("combobox", { name: "Select Collection" });
  await collectionPicker.click();
  await page.getByRole("option", { name: "Other Garage collection" }).click();
  await expect(page.getByRole("alert")).toContainText("Could not load Garage");
  await expect(page.getByRole("heading", { name: "Vehicle in first collection" })).toHaveCount(0);
  await collectionPicker.click();
  await page.getByRole("option", { name: group.name }).click();
  await expect(page.getByRole("heading", { name: "Vehicle in first collection" })).toBeVisible();
});

test.describe("collection recovery on a mounted Garage page", () => {
  test.use({ serviceWorkers: "block" });

  test("loads the validated collection and discards the previous list response", async ({ page, request }) => {
    const { session, headers, group } = await setupGarage(request);
    const created = await request.post("/api/v1/groups", { headers, data: { name: "Validated Garage collection" } });
    expect(created.ok()).toBeTruthy();
    const other = await created.json();

    const firstRequested = Promise.withResolvers<void>();
    const releasePrevious = Promise.withResolvers<void>();
    const previousFinished = Promise.withResolvers<void>();
    const vehiclesFor = (groupId: string, suffix: string) => ({
      groupId,
      enabled: true,
      canWrite: true,
      vehicles: [vehicleRow(`${suffix} vehicle`)],
    });

    await page.addInitScript(tenant => {
      localStorage.setItem("homebox/preferences/location", JSON.stringify({ collectionId: tenant }));
    }, group.id);
    await page.route(/\/api\/v1\/groups\/all$/, async route => {
      await firstRequested.promise;
      await route.fulfill({ json: [other] });
    });
    await page.route(/\/api\/v1\/garage\?/, async route => {
      const tenant = await route.request().headerValue("x-tenant");
      if (tenant === group.id) {
        firstRequested.resolve();
        await releasePrevious.promise;
        try {
          await route.fulfill({ json: vehiclesFor(group.id, "Previous collection") });
        } catch {
          // Switching collections can abort the in-flight request.
        } finally {
          previousFinished.resolve();
        }
        return;
      }
      expect(tenant).toBe(other.id);
      await route.fulfill({ json: vehiclesFor(other.id, "Validated collection") });
    });

    await setSessionCookies(page, session);
    await page.goto("/garage");
    try {
      await expect(page.getByRole("link", { name: /Validated collection vehicle/ })).toBeVisible();
    } finally {
      releasePrevious.resolve();
    }
    await previousFinished.promise;
    await expect(page.getByRole("link", { name: /Previous collection vehicle/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /Validated collection vehicle/ })).toBeVisible();
  });
  test("shows all loaded vehicles in cards and tables and retries a failed cursor", async ({ page, request }) => {
    const { session, group } = await setupGarage(request);
    const first = Array.from({ length: 12 }, (_, index) => vehicleRow(`Fixture motorcycle ${index + 1}`));
    const extra = vehicleRow("Next vehicle");
    const thumbnailId = crypto.randomUUID();
    const thumbnailRow = first[0]!;
    thumbnailRow.openIssues = 2;
    const photoRow = first[1]!;
    const photoId = crypto.randomUUID();
    Object.assign(thumbnailRow.item!, { imageId: crypto.randomUUID(), thumbnailId });
    Object.assign(photoRow.item!, { imageId: photoId });
    let failAppend = true;

    await page.route(/\/api\/v1\/entities\/[^/]+\/attachments\//, route =>
      route.fulfill({ path: "public/no-image.jpg" })
    );
    await page.route(
      url => url.pathname === "/api/v1/garage",
      async route => {
        const params = new URL(route.request().url()).searchParams;
        expect(params.get("includeItem")).toBe("true");
        expect(await route.request().headerValue("x-tenant")).toBe(group.id);
        const cursor = params.get("cursor");
        if (cursor) {
          expect(cursor).toBe(first[11]!.entityId);
          if (failAppend) {
            failAppend = false;
            await route.fulfill({ status: 500, json: { error: "Fixture request failed" } });
            return;
          }
        }
        await route.fulfill({
          json: {
            groupId: group.id,
            enabled: true,
            canWrite: true,
            vehicles: cursor ? [extra] : first,
            nextCursor: cursor ? null : first[11]!.entityId,
          },
        });
      }
    );

    await setSessionCookies(page, session);
    await page.goto("/garage");
    const rows = page.locator("main [data-list-row]");
    const more = page.getByRole("button", { name: "Load more" });
    await expect(rows).toHaveCount(12);
    await expect(rows.first().getByText("Vehicle inventory notes")).toBeVisible();
    await expect(rows.first().getByText(/2 open issues/)).toBeVisible();
    for (const [index, vehicle, attachmentId] of [
      [0, thumbnailRow, thumbnailId],
      [1, photoRow, photoId],
    ] as const) {
      const image = rows.nth(index).getByRole("img", { name: vehicle.name });
      const src = new URL((await image.getAttribute("src"))!, page.url());
      expect(src.pathname).toContain(`/entities/${vehicle.entityId}/attachments/${attachmentId}`);
      expect(src.searchParams.get("garagePhoto")).toBe("true");
    }
    await expect(rows.first().getByRole("link")).toHaveAttribute("href", `/garage/${first[0]!.entityId}`);
    await more.click();
    await expect(page.getByRole("alert")).toContainText("Could not load Garage");
    await expect(rows).toHaveCount(12);
    await page.getByRole("button", { name: "Try again", exact: true }).click();
    await expect(rows).toHaveCount(13);
    await expect(rows.last().getByRole("heading", { name: "Next vehicle" })).toBeVisible();
    await expect(more).toBeHidden();
    await expect(page.getByRole("main").getByRole("checkbox")).toHaveCount(0);

    await page.getByRole("button", { name: "Table", exact: true }).click();
    await expect(page.getByRole("table").locator("[data-list-row]")).toHaveCount(13);
    await expect(rows.first().getByText(/2 open issues/)).toBeVisible();
    await expect(rows.last().getByRole("link", { name: /Next vehicle/ })).toHaveAttribute(
      "href",
      `/garage/${extra.entityId}`
    );
    await expect(page.getByRole("main").getByRole("checkbox")).toHaveCount(0);
    await expect(page.getByRole("main").getByRole("button", { name: "Table settings" })).toHaveCount(1);
  });
});

test("records a classic rollover and corrects it from the item on a narrow phone", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 360, height: 740 });
  const { session, headers } = await setupGarage(request);
  const car = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Five-digit odometer fixture", quantity: 1 },
  });
  expect(car.ok()).toBeTruthy();
  const { id } = await car.json();
  const enabled = await request.put(`/api/v1/entities/${id}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: "usage-profile" },
  });
  expect(enabled.ok()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}`);
  const usage = page.getByRole("region", { name: "Usage" });
  await usage.getByRole("button", { name: "Add meter" }).press("Enter");
  await usage.getByLabel("Meter name").fill("Odometer");
  await usage.getByRole("button", { name: "Save", exact: true }).click();
  await usage.getByRole("button", { name: "Record reading" }).click();
  await usage.getByLabel("Value shown on the counter").fill("99980");
  await usage.getByRole("button", { name: "Save", exact: true }).click();
  await expect(usage.getByText("99,980 mi").first()).toBeVisible();

  await usage.getByRole("button", { name: "Record reading" }).click();
  await usage.getByLabel("Value shown on the counter").fill("00025");
  await usage.getByLabel("What happened to the counter?").selectOption("rollover");
  await usage.getByLabel("Rollover capacity", { exact: true }).fill("100000");
  await usage.getByRole("button", { name: "Review change" }).click();
  await expect(usage.getByText("Known accumulated usage at this reading would be 45 mi.")).toBeVisible();
  await usage.getByRole("button", { name: "Save", exact: true }).click();
  await expect(usage.getByText("00025 mi", { exact: true })).toBeVisible();
  await expect(usage.getByText("45 mi", { exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();

  await page.goto(`/item/${id}`);
  const latest = usage.getByRole("listitem").filter({ hasText: "Counter rolled over" });
  await latest.getByRole("button", { name: "Correct reading" }).click();
  await usage.getByLabel("Value shown on the counter").fill("00027");
  await usage.getByLabel("Reason for correction").fill("Checked the original note");
  await usage.getByRole("button", { name: "Review change" }).click();
  await expect(usage.getByText("Known accumulated usage at this reading would be 47 mi.")).toBeVisible();
  await usage.getByRole("button", { name: "Save", exact: true }).click();
  await latest.getByRole("button", { name: "Correction history" }).click();
  await expect(latest.getByText("Checked the original note")).toBeVisible();
  await usage.getByRole("button", { name: "Edit meter" }).click();
  await usage.getByLabel("Display unit").selectOption("km");
  await usage.getByRole("button", { name: "Save", exact: true }).click();
  await expect(usage.getByText("75.639168 km", { exact: true })).toBeVisible();
  await expect(usage.getByText("Estimated accumulated usage", { exact: true })).toBeVisible();

  const archived = await request.patch(`/api/v1/entities/${id}`, { headers, data: { archived: true } });
  expect(archived.ok()).toBeTruthy();
  await page.reload();
  await expect(usage.getByText("75.639168 km", { exact: true })).toBeVisible();
  await expect(usage.getByText("Estimated accumulated usage", { exact: true })).toHaveCount(0);
  await expect(usage.getByRole("button", { name: "Record reading", exact: true })).toHaveCount(0);
  await expect(usage.getByRole("button", { name: "Record historical reading" })).toBeVisible();

  const active = await request.patch(`/api/v1/entities/${id}`, {
    headers,
    data: { archived: false, confirmGarageResume: true },
  });
  expect(active.ok()).toBeTruthy();
  await page.reload();
  await expect(usage.getByText("Estimated accumulated usage", { exact: true })).toBeVisible();
});

test("bulk deletion warns and confirms for an ordinary item with meter history", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { session, headers } = await setupGarage(request);
  const metered = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Fixture generator with meter", quantity: 1 },
  });
  const ordinary = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Fixture generator without meter", quantity: 1 },
  });
  expect(metered.ok()).toBeTruthy();
  expect(ordinary.ok()).toBeTruthy();
  const { id: meteredId } = await metered.json();
  const { id: ordinaryId } = await ordinary.json();
  const meter = await request.post(`/api/v1/entities/${meteredId}/meters`, {
    headers,
    data: {
      name: "Engine hours",
      mode: "counter",
      dimension: "duration",
      displayUnit: "h",
      requestKey: "meter for delete test",
    },
  });
  expect(meter.ok()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto("/search?q=Fixture+generator");
  const cards = page.getByRole("checkbox", { name: "Select Card" });
  await expect(cards).toHaveCount(2);
  await cards.nth(0).click();
  await cards.nth(1).click();
  const bar = page.getByRole("region", { name: "Selected items" });
  await expect(bar).toContainText("2 selected");
  await bar.getByRole("button", { name: "Delete" }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("Items with Garage history in this selection: 1.");
  await dialog.getByRole("button", { name: "Confirm" }).click();
  for (const id of [meteredId, ordinaryId]) {
    await expect.poll(async () => (await request.get(`/api/v1/entities/${id}`, { headers })).status()).toBe(404);
  }
});
