import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

// Playwright cannot intercept a request a service worker makes.
test.use({ serviceWorkers: "block" });
test.describe.configure({ timeout: 120_000 });

// A collection of its own. Sign-up is rate limited per address, so wait a turn.
async function registerAndLogin(page: Page) {
  const email = `totals-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Totals Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

type EntityType = { id: string; name: string; isLocation: boolean };

async function fixture(page: Page) {
  const types: EntityType[] = await (await page.request.get("/api/v1/entity-types")).json();
  const place = types.find(type => type.isLocation)!;
  const thing = types.find(type => !type.isLocation)!;

  async function create(name: string, entityTypeId: string, parentId?: string, more: Record<string, unknown> = {}) {
    const data = { name, description: "", quantity: 1, parentId, entityTypeId, tagIds: [] };
    const created = await page.request.post("/api/v1/entities", { data });
    expect(created.ok()).toBe(true);
    const { id } = (await created.json()) as { id: string };
    if (Object.keys(more).length > 0) {
      const updated = await page.request.put(`/api/v1/entities/${id}`, { data: { ...data, id, ...more } });
      expect(updated.ok()).toBe(true);
    }
    return id;
  }

  return {
    place,
    location: (name: string, parentId?: string) => create(name, place.id, parentId),
    item: (name: string, parentId?: string, more?: Record<string, unknown>) => create(name, thing.id, parentId, more),
  };
}

test("Home, Value, Insurance and the locations agree", async ({ page }) => {
  await registerAndLogin(page);
  const { location, item } = await fixture(page);
  const house = await location("Test house");
  const cellar = await location("Test house cellar with a name long enough to take a second line", house);
  await item("Estimated kayak", house, { estimatedMarketValue: 1000, purchasePrice: 5000 });
  await item("Bought drill", cellar, { purchasePrice: 234.5, insured: true });
  // Sold and never archived: Home used to count this one alone.
  await item("Sold bike", house, { purchasePrice: 1100, soldDate: "2026-06-01", soldPrice: 900 });

  const total = "$1,234.50";
  await page.goto("/home");
  const statistics = page.locator("section", { has: page.getByText("Quick statistics") });
  await expect(statistics).toContainText(total);
  await expect(statistics).toContainText("Market estimate, or purchase price");
  await expect(statistics).toContainText("Excludes archived, sold and disposed items");
  await expect(page.getByRole("link", { name: "Test house 2 items, including sub-locations" })).toBeVisible();

  await page.goto("/value");
  await expect(page.getByTestId("value-card-total")).toContainText(total);
  await expect(page.getByTestId("value-card-total")).toContainText("Market estimate, or purchase price");
  await expect(page.getByRole("row", { name: /Bought drill/ })).toContainText("Purchase price");
  await expect(page.getByRole("row", { name: /Estimated kayak/ })).not.toContainText("Purchase price");
  await expect(page.getByText("$234.50 of this is purchase prices, for 1 item")).toBeVisible();
  await expect(page.getByText("Test house · direct items")).toBeVisible();

  await page.goto("/insurance");
  await expect(page.getByTestId("insurance-card-total")).toContainText(total);
  await expect(page.getByTestId("insurance-card-insured")).toContainText("$234.50");

  await page.goto("/locations");
  const row = page.locator(`[data-rail-item="${house}"]`);
  await expect(row.getByTestId("location-count")).toHaveText("2");
  await expect(page.getByText("Counts are items you own, including sub-locations.")).toBeVisible();

  await page.goto(`/location/${house}`);
  await expect(page.getByText(`Value, including sub-locations: ${total}`)).toBeVisible();
  await expect(page.getByText("Directly in this location: $1,000.00")).toBeVisible();
  // Nothing below it, so a second figure would only repeat the first.
  await page.goto(`/location/${cellar}`);
  await expect(page.getByText("Value, including sub-locations: $234.50")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Bought drill" })).toBeVisible();
  await expect(page.getByText("Directly in this location")).toBeHidden();

  // The currency's decimals arrive after everything else on a cold visit.
  await page.route("**/api/v1/groups?live=1", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), currency: "KWD" } });
  });
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  await page.route("**/api/v1/currencies", async route => {
    await held;
    await route.fulfill({ json: [{ code: "KWD", decimals: 3, local: "Kuwait", name: "Dinar", symbol: "KD" }] });
  });
  await page.goto("/value");
  await expect(page.getByTestId("value-card-total")).toContainText(/1,234\.50(?!0)/);
  await page.goto("/insurance");
  await expect(page.getByTestId("insurance-card-total")).toContainText(/1,234\.50(?!0)/);
  release();
  await expect(page.getByTestId("insurance-card-total")).toContainText("1,234.500");
});

test("a new tag can count as a vehicle", async ({ page }) => {
  await registerAndLogin(page);
  await page.goto("/tags");
  await expect(page.getByRole("heading", { name: "Tags", level: 1 })).toBeVisible();
  await page.keyboard.press("Shift+Digit3");
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Tag name").fill("Boats");
  await dialog.getByRole("checkbox", { name: "Counts as a vehicle" }).click();
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(page).toHaveURL(/\/tag\//);

  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(page.getByRole("dialog").getByRole("checkbox", { name: "Counts as a vehicle" })).toBeChecked();
});

test("search leaves locations out unless they are asked for", async ({ page }) => {
  await registerAndLogin(page);
  const { place, location, item } = await fixture(page);
  const shelf = await location("Zinc shelf");
  await item("Zinc bucket", shelf);
  const results = page.locator("[data-list-row] h2");

  await page.goto("/search?q=zinc");
  await expect(results).toHaveText(["Zinc bucket"]);
  await page.getByRole("button", { name: "Search locations" }).click();
  await expect(results).toHaveText(["Zinc shelf"]);
  await expect(page.getByTestId("card-type")).toHaveText(place.name);
  await expect(page.getByText("Locations are not included.")).toBeHidden();

  // The table says so as well, with the quantity hidden or the name.
  for (const [shown, hidden] of [
    ["name", "assetId"],
    ["assetId", "name"],
    // Nothing left that links to the shelf, so its name comes back.
    ["location", "name"],
  ]) {
    await page.evaluate(
      ([shown, hidden]) => {
        const key = "homebox/preferences/location";
        const oldValue = localStorage.getItem(key);
        const next = JSON.parse(oldValue ?? "{}");
        next.itemDisplayView = "table";
        const others = ["quantity", "insured", "purchasePrice"].map(value => ({ value, enabled: false }));
        next.tableHeaders = [{ value: shown, enabled: true }, { value: hidden, enabled: false }, ...others];
        const newValue = JSON.stringify(next);
        localStorage.setItem(key, newValue);
        window.dispatchEvent(
          new StorageEvent("storage", {
            key,
            oldValue,
            newValue,
            storageArea: localStorage,
          })
        );
      },
      [shown, hidden]
    );
    await expect(page.locator("tr[data-list-row]").getByTestId("card-type")).toHaveText(place.name);
    await expect(page.getByRole("link", { name: "Zinc shelf" })).toHaveCount(1);
    await expect(page.getByRole("columnheader", { name: "Name" })).toHaveCount(shown === "assetId" ? 0 : 1);
  }
  await page.evaluate(() => {
    const key = "homebox/preferences/location";
    localStorage.setItem(
      key,
      JSON.stringify({
        ...JSON.parse(localStorage.getItem(key)!),
        itemDisplayView: "card",
      })
    );
  });

  // A label on a shelf still leads to the shelf.
  const { assetId } = (await (await page.request.get(`/api/v1/entities/${shelf}`)).json()) as { assetId: string };
  await page.goto(`/search?q=${encodeURIComponent("#" + assetId)}`);
  await expect(results).toHaveText(["Zinc shelf"]);
  await expect(page.getByText("Locations are not included.")).toBeHidden();

  // Without the list of types the lookup would miss the shelf, so it says so.
  await page.route("**/api/v1/entity-types*", route => route.fulfill({ status: 500, json: { error: "unavailable" } }));
  await page.reload();
  await expect(page.getByText("Failed to search items").first()).toBeVisible();
  await expect(results).toHaveCount(0);
  await page.unroute("**/api/v1/entity-types*");
  await page.getByRole("button", { name: "Search", exact: true }).last().click();
  await expect(results).toHaveText(["Zinc shelf"]);

  // Not an asset ID, so an ordinary search.
  await page.goto(`/search?q=${encodeURIComponent("#shelf")}`);
  await expect(page.getByText("Locations are not included.")).toBeVisible();
  await expect(page.getByText("Querying Asset ID")).toBeHidden();

  // A type that is gone matches nothing. It must not turn into a wider search.
  await page.goto("/search?q=zinc&entityTypeIds=11111111-1111-4111-8111-111111111111");
  await expect(page.getByText("An item type in this search no longer exists.")).toBeVisible();
  await expect(page.getByText("No items found")).toBeVisible();
  await page.getByRole("button", { name: /Deleted type/ }).click();
  await expect(results).toHaveText(["Zinc bucket"]);
  await expect(page.getByText("An item type in this search no longer exists.")).toBeHidden();
  await page.goto("/search?q=zinc&entityTypeIds=gone");
  await expect(page.getByText("No items found")).toBeVisible();
});
