import type { Page } from "@playwright/test";
import { expect, test } from "../playwright";
import type {
  CoverageItem,
  CoverageReport,
  GarageWarrantyOverview,
  GarageWarrantyOverviewRow,
  MaintenanceEntryWithDetails,
  ValueItem,
  ValueReport,
} from "../../lib/api/types/data-contracts";
import { change, signIn } from "./account";
import { setSessionCookies } from "./session";

// Playwright cannot intercept a request a service worker makes.
test.use({ serviceWorkers: "block" });

const PIXEL = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64"
);

/** The demo account, for pages whose reports are made up here and which store nothing. */
async function demo(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  await setSessionCookies(page, await response.json());
}

const at = (page: Page, day: string, time = "12:00:00") => page.clock.setFixedTime(new Date(`${day}T${time}`));
const pressed = (page: Page, name: string | RegExp) => page.getByRole("button", { name, pressed: true });

test.describe("maintenance", () => {
  const entry = (name: string, more: Partial<MaintenanceEntryWithDetails> = {}): MaintenanceEntryWithDetails => ({
    id: name,
    name,
    description: "",
    itemID: "11111111-1111-4111-8111-111111111111",
    itemName: "Boiler",
    cost: "0",
    completedDate: "",
    scheduledDate: "",
    countsAsSpend: false,
    legacyCostEligible: false,
    legacyCostOmitted: false,
    effectiveStatus: "scheduled" as MaintenanceEntryWithDetails["effectiveStatus"],
    timeZone: "UTC",
    today: "2026-06-15",
    ...more,
  });
  const done = {
    completedDate: "2026-06-01",
    effectiveStatus: "completed" as MaintenanceEntryWithDetails["effectiveStatus"],
  };
  const overdue = entry("Descale", { scheduledDate: "2026-06-01" });
  const upcoming = entry("Inspect", { scheduledDate: "2026-07-01", estimatedCost: 90 });
  const undated = entry("Paint");
  const paid = entry("New pump", { ...done, actualCost: 40, spendAmount: 40, countsAsSpend: true });
  const unsure = entry("New valve", { ...done, cost: "75" });
  const later = entry("New filter", { scheduledDate: "2026-06-20", cost: "12", legacyCostEligible: true });

  /** Answers the lists by status. `before` can hold a request back, or refuse it by returning false. */
  async function serve(page: Page, entries: MaintenanceEntryWithDetails[], before?: (status: string) => unknown) {
    await page.route("**/api/v1/maintenance?*", async route => {
      const status = new URL(route.request().url()).searchParams.get("status")!;
      if ((await before?.(status)) === false) return route.fulfill({ status: 500, json: { error: "made up" } });
      await route.fulfill({ json: entries.filter(e => status === "both" || e.effectiveStatus === status) });
    });
  }
  const list = (page: Page) => page.getByTestId("maintenance-list-stats");

  test("says which entries each count covers, and which costs are not counted", async ({ page }) => {
    await demo(page);
    await at(page, "2026-06-15");
    await serve(page, [overdue, upcoming, undated, paid, unsure, later]);
    await page.goto("/maintenance");

    const all = page.getByRole("group", { name: "All entries" });
    for (const [id, text] of [
      ["overdue", "Overdue1"],
      ["upcoming", "Upcoming2"],
      ["completed", "Completed2"],
      ["unscheduled", "No scheduled date1"],
    ])
      await expect(all.getByTestId(`maintenance-urgency-${id}`)).toHaveText(new RegExp(`^\\s*${text}\\s*$`));
    await expect(list(page)).toContainText(/In this list\s*Entries\s*4\s*Total cost\s*\$0\.00/);
    await expect(page.getByTestId("maintenance-entry-New filter")).toContainText("Cost, not counted yet · $12.00");
    await expect(list(page)).not.toContainText("older cost");

    await page.getByRole("button", { name: "Completed", exact: true }).click();
    await expect(list(page)).toContainText(/Entries\s*2\s*Total cost\s*\$40\.00\s*Monthly average\s*\$40\.00/);
    await expect(list(page)).toContainText("divided by the months that have such a cost");
    await expect(list(page)).toContainText("1 entry has an older cost that may be an estimate. It is not counted here");
    await expect(page.getByTestId("maintenance-entry-New valve")).toContainText("Cost, not counted · $75.00");
    await expect(page.getByTestId("maintenance-entry-New pump")).toContainText("Actual cost · $40.00");
    // The counts above are of all entries, whatever the list shows.
    await expect(all.getByTestId("maintenance-urgency-overdue")).toContainText("1");
  });

  test("has a count without a date only when there are such entries", async ({ page }) => {
    await demo(page);
    await at(page, "2026-06-15");
    await serve(page, [overdue]);
    await page.goto("/maintenance");
    await expect(page.getByTestId("maintenance-urgency-overdue")).toContainText("1");
    await expect(page.getByTestId("maintenance-urgency-unscheduled")).toHaveCount(0);
    await expect(page.getByText("The monthly average is")).toHaveCount(0);
  });

  test("never shows the figures of one filter under another", async ({ page }) => {
    await demo(page);
    await at(page, "2026-06-15");
    let hold: PromiseWithResolvers<boolean> | undefined;
    await serve(page, [overdue, paid], status => (status === "completed" ? hold?.promise : undefined));
    await page.goto("/maintenance");
    await expect(list(page)).toContainText(/Entries\s*1/);

    hold = Promise.withResolvers<boolean>();
    await page.getByRole("button", { name: "Completed", exact: true }).click();
    await expect(list(page)).toContainText(/Entries\s*—\s*Total cost\s*—\s*Monthly average\s*—/);
    hold.resolve(false);
    const alert = page.getByRole("alert").filter({ hasText: "The entries below are the ones of the filter before." });
    await expect(alert).toBeVisible();
    await expect(page.getByTestId("maintenance-entry-Descale")).toBeVisible();
    await expect(list(page)).toContainText(/Entries\s*—/);

    hold = undefined;
    await page.getByRole("button", { name: "Scheduled", exact: true }).click();
    await expect(alert).toHaveCount(0);
    await page.getByRole("button", { name: "Completed", exact: true }).click();
    await expect(list(page)).toContainText(/Entries\s*1\s*Total cost\s*\$40\.00/);
  });

  test("keeps an older cost as it is when its form is saved unchanged", async ({ page, request }) => {
    const account = await signIn(page, request);
    const cellar = await account.location("Cellar");
    const item = await account.item("Boiler", cellar);
    const log = `/entities/${item}/maintenance`;
    await account.call("post", log, { name: "New valve", completedDate: "2026-02-09", cost: "75.50" });
    await account.call("post", log, { name: "New pump", completedDate: "2026-02-10", cost: "20", actualCost: 0 });
    const stored = () => account.call<MaintenanceEntryWithDetails[]>("get", `${log}?status=both`);
    const before = await stored();

    await page.goto(`/item/${item}/maintenance`);
    await page.getByRole("button", { name: "Completed", exact: true }).click();
    for (const [name, badge, hint] of [
      ["New valve", "Cost · $75.50", "An older amount. It counts as spent once the entry is completed"],
      ["New pump", "Cost, not counted · $20.00", "An older amount. Totals use the actual cost instead."],
    ]) {
      const { id } = before.find(row => row.name === name)!;
      const card = page.getByTestId(`maintenance-entry-${id}`);
      await expect(card).toContainText(badge!);
      await card.getByRole("button", { name: "Edit", exact: true }).click();
      const dialog = page.getByRole("dialog", { name: "Edit entry" });
      await expect(dialog.getByRole("textbox", { name: "Cost", exact: true })).toHaveAccessibleDescription(
        new RegExp(hint!.replaceAll(".", "\\."))
      );
      await dialog.getByRole("button", { name: "Save", exact: true }).click();
      await expect(dialog).toHaveCount(0);
    }
    expect(await stored()).toEqual(before);

    // An amount that is typed and taken away again is no answer either.
    const card = page.getByTestId(`maintenance-entry-${before.find(row => row.name === "New valve")!.id}`);
    await card.getByRole("button", { name: "Edit", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Edit entry" });
    const old = dialog.getByRole("textbox", { name: "Cost", exact: true });
    const save = async () => {
      await dialog.getByRole("button", { name: "Save", exact: true }).click();
      await expect(dialog).toHaveCount(0);
    };
    for (const label of ["Actual cost", "Estimated cost"]) {
      await dialog.getByLabel(label).fill("80");
      await dialog.getByLabel(label).fill("");
    }
    await expect(old).toHaveAccessibleDescription(/It counts as spent once/);
    await save();
    expect(await stored()).toEqual(before);

    // The server judges a changed amount anew, by the completed date.
    await card.getByRole("button", { name: "Edit", exact: true }).click();
    await old.fill("76.50");
    await expect(old).toHaveAccessibleDescription(/Enter it as the actual cost to be sure/);
    await save();
    await expect(card).toContainText("Cost · $76.50");

    // An actual cost takes its place, and stays the answer when it is taken away.
    await card.getByRole("button", { name: "Edit", exact: true }).click();
    await dialog.getByLabel("Actual cost").fill("80");
    await save();
    await expect(card).toContainText("Actual cost · $80.00");
    await card.getByRole("button", { name: "Edit", exact: true }).click();
    await dialog.getByLabel("Actual cost").fill("");
    await expect(old).toHaveAccessibleDescription(/totals leave it out/);
    await save();
    await expect(card).toContainText("Cost, not counted · $76.50");
  });

  test("lines up the buttons of an entry on a phone", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await demo(page);
    await at(page, "2026-06-15");
    await serve(page, [overdue]);
    await page.goto("/maintenance");
    const buttons = page.getByTestId("maintenance-entry-Descale").getByRole("button");
    await expect(buttons).toHaveText([/Edit/, /Complete/, /Duplicate/, /Delete/]);
    const boxes = await Promise.all((await buttons.all()).map(async button => (await button.boundingBox())!));
    expect(new Set(boxes.map(box => Math.round(box.width))).size).toBe(1);
    expect(new Set(boxes.map(box => Math.round(box.x))).size).toBe(2);
    expect(new Set(boxes.map(box => Math.round(box.y))).size).toBe(2);
  });
});

const covered = (name: string, more: Partial<CoverageItem> = {}): CoverageItem => ({
  id: `item-${name}`,
  name,
  insured: false,
  lifetimeWarranty: false,
  quantity: 1,
  value: 10,
  valueKnown: true,
  warrantyExpires: "",
  ...more,
});
const report = (items: CoverageItem[], locations: CoverageReport["locations"] = []) =>
  ({ items, locations }) satisfies CoverageReport;

test.describe("warranties", () => {
  const term = (name: string, more: Partial<GarageWarrantyOverviewRow>): GarageWarrantyOverviewRow => ({
    id: `term-${name}`,
    itemId: "vehicle",
    itemName: "Estate car",
    name,
    kind: "factory",
    legacyLinked: false,
    state: "active",
    expiresOn: "",
    ...more,
  });

  async function serve(
    page: Page,
    items: CoverageItem[],
    garage: () => GarageWarrantyOverview | undefined = () => ({ today: "2026-06-15", timeZone: "UTC", warranties: [] })
  ) {
    await page.route("**/api/v1/coverage", route => route.fulfill({ json: report(items) }));
    await page.route("**/api/v1/garage/warranties", route => {
      const json = garage();
      return route.fulfill(json ? { json } : { status: 500, json: { error: "made up" } });
    });
  }
  const row = (page: Page, name: string) => page.getByRole("listitem").filter({ hasText: name });

  test("name each end in the same words as the item, and warn of the near ones", async ({ page }) => {
    await demo(page);
    // Late in the evening: whole days count, not hours.
    await at(page, "2026-06-15", "23:30:00");
    await serve(
      page,
      [
        covered("Toaster", { warrantyExpires: "2026-06-15" }),
        covered("Kettle", { warrantyExpires: "2026-06-16" }),
        covered("Drill", { warrantyExpires: "2026-06-27" }),
        covered("Fridge", { warrantyExpires: "2026-08-10" }),
        covered("Lamp", { warrantyExpires: "2026-06-12" }),
      ],
      () => ({
        today: "2026-06-15",
        timeZone: "UTC",
        warranties: [
          term("Powertrain", { expiresOn: "2026-07-01" }),
          term("Extension", { expiresOn: "2028-01-01", state: "future" }),
        ],
      })
    );
    await page.goto("/warranties");
    for (const [name, status, date, near] of [
      ["Toaster", "Expires today", "Expires Jun 15, 2026", true],
      ["Kettle", "1 day left", "Expires Jun 16, 2026", true],
      ["Drill", "12 days left", "Expires Jun 27, 2026", true],
      ["Powertrain", "16 days left", "Date limit: Jul 1, 2026", true],
      ["Fridge", "56 days left", "Expires Aug 10, 2026", false],
    ] as const) {
      await expect(row(page, name)).toContainText(status);
      await expect(row(page, name)).toContainText(date);
      await expect(row(page, name).locator("svg")).toHaveCount(near ? 1 : 0);
    }
    await page.getByTestId("warranty-tab-expired").click();
    await expect(row(page, "Lamp")).toContainText("Expired 3 days ago");
    await expect(row(page, "Lamp")).toContainText("Expired Jun 12, 2026");
    await page.getByTestId("warranty-tab-future").click();
    await expect(row(page, "Extension")).toContainText("Date limit: Jan 1, 2028");
  });

  test("say that the Garage ones are missing, and load them again", async ({ page }) => {
    await demo(page);
    await at(page, "2026-06-15");
    let answers = false;
    await serve(page, [covered("Drill", { warrantyExpires: "2026-06-27" })], () =>
      answers
        ? { today: "2026-06-15", timeZone: "UTC", warranties: [term("Powertrain", { expiresOn: "2026-07-01" })] }
        : undefined
    );
    await page.goto("/warranties");
    const alert = page.getByRole("alert").filter({ hasText: "Could not load the Garage warranties" });
    await expect(alert).toContainText("so these counts may be incomplete");
    await expect(page.getByTestId("warranty-tab-expiring")).toContainText("1");
    await expect(row(page, "Drill")).toBeVisible();
    answers = true;
    await alert.getByRole("button", { name: "Retry" }).click();
    await expect(row(page, "Powertrain")).toBeVisible();
    await expect(page.getByTestId("warranty-tab-expiring")).toContainText("2");
    await expect(alert).toHaveCount(0);
  });

  test.describe("on a page that stays open", () => {
    test.use({ timezoneId: "America/New_York" });

    test("count down at midnight here, and the Garage ones at that of the collection", async ({ page }) => {
      await demo(page);
      // In the time zone of the collection it is 23:58, and here 14:28.
      await page.clock.install({ time: new Date("2026-06-15T18:28:00Z") });
      let today = "2026-06-15";
      let asked = 0;
      await serve(page, [covered("Drill", { warrantyExpires: "2026-06-17" })], () => {
        asked++;
        return { today, timeZone: "Asia/Kolkata", warranties: [term("Powertrain", { expiresOn: "2026-06-20" })] };
      });
      await page.goto("/warranties");
      await expect(row(page, "Drill")).toContainText("2 days left");
      await expect(row(page, "Powertrain")).toContainText("5 days left");
      today = "2026-06-16";
      await page.clock.fastForward("03:00");
      await expect(row(page, "Powertrain")).toContainText("4 days left");
      await expect(row(page, "Drill")).toContainText("2 days left");
      expect(asked).toBe(2);
      await page.clock.fastForward("09:30:00");
      await expect(row(page, "Drill")).toContainText("1 day left");
      await expect(row(page, "Powertrain")).toContainText("4 days left");
      // The own dates are counted here, without asking the server.
      expect(asked).toBe(2);
    });

    test("ask again when the day of the collection ended on the way, and when that failed", async ({ page }) => {
      await demo(page);
      await page.clock.install({ time: new Date("2026-06-15T18:28:00Z") });
      let garage: GarageWarrantyOverview | undefined = {
        today: "2026-06-15",
        timeZone: "Asia/Kolkata",
        warranties: [term("Powertrain", { expiresOn: "2026-06-20" })],
      };
      await serve(page, [covered("Drill", { warrantyExpires: "2026-06-17" })], () => garage);
      // The answer of the Garage is from before midnight there, the other one is held until after it.
      const hold = Promise.withResolvers<void>();
      await page.route("**/api/v1/coverage", async route => {
        await hold.promise;
        await route.fallback();
      });
      const first = page.waitForResponse("**/api/v1/garage/warranties");
      await page.goto("/warranties");
      await first;
      await page.clock.fastForward("03:00");
      garage = { ...garage, today: "2026-06-16" };
      hold.resolve();
      await expect(row(page, "Powertrain")).toContainText("4 days left");

      const next = garage;
      garage = undefined;
      await page.clock.fastForward("24:00:00");
      const alert = page.getByRole("alert").filter({ hasText: "Could not load the Garage warranties" });
      await expect(alert).toBeVisible();
      garage = { ...next, today: "2026-06-17" };
      await page.clock.fastForward("01:01");
      await expect(row(page, "Powertrain")).toContainText("3 days left");
      await expect(alert).toHaveCount(0);
    });
  });

  test("come back with their filter, window and page", async ({ page }) => {
    await demo(page);
    await at(page, "2026-06-15");
    const many = Array.from({ length: 30 }, (_, i) =>
      covered(`Lamp ${String(i).padStart(2, "0")}`, { warrantyExpires: "2026-08-10" })
    );
    await serve(page, many);
    await page.goto("/warranties");
    await page.getByRole("button", { name: "30 days", exact: true }).click();
    await page.getByTestId("warranty-tab-active").click();
    await page.getByRole("button", { name: "Page 2", exact: true }).click();
    await expect(page).toHaveURL(/\/warranties\?(?=.*tab=active)(?=.*window=30)(?=.*page=2)/);
    await row(page, "Lamp 27").getByRole("link").click();
    await expect(page).toHaveURL(/\/item\/.*tab=ownership&section=warranty/);
    await page.goBack();
    await expect(row(page, "Lamp 27")).toBeVisible();
    await expect(row(page, "Lamp 03")).toHaveCount(0);
    await expect(pressed(page, "30 days")).toBeVisible();
    await expect(page.getByTestId("warranty-tab-active")).toHaveAttribute("aria-pressed", "true");
    // Another choice starts at its first page, and what is not set apart leaves the address alone.
    await page.getByRole("button", { name: "90 days", exact: true }).click();
    await page.getByTestId("warranty-tab-expiring").click();
    await expect(page).toHaveURL(/\/warranties$/);
    await expect(row(page, "Lamp 03")).toBeVisible();
  });
});

test("a warranty leads to its details, and the item counts the same days", async ({ page, request }) => {
  const account = await signIn(page, request);
  const house = await account.location("House");
  const cellar = await account.location("Cellar", house);
  const boiler = await account.item("Boiler", cellar);
  await change(account, boiler, { insured: true, warrantyExpires: "2026-06-27", purchasePrice: 900 });
  await account.item("Bucket", house);
  const attached = await page.request.post(`/api/v1/entities/${boiler}/attachments`, {
    multipart: { file: { name: "boiler.png", mimeType: "image/png", buffer: PIXEL }, type: "photo", primary: "true" },
  });
  expect(attached.ok(), await attached.text()).toBe(true);
  await at(page, "2026-06-15", "23:30:00");

  await page.goto("/warranties");
  const warranty = page.getByRole("listitem").filter({ hasText: "Boiler" });
  await expect(warranty).toContainText("12 days left");
  await warranty.getByRole("link").click();
  await expect(page).toHaveURL(new RegExp(`/item/${boiler}\\?tab=ownership&section=warranty`));
  const details = page.locator("#warranty-details");
  await expect(details).toBeInViewport();
  await expect(details).toContainText("in 12 days");

  await page.goto("/insurance");
  const insured = page.getByRole("listitem").filter({ hasText: "Boiler" });
  await expect(insured).toContainText("House > Cellar");
  await expect(insured.locator("img")).toHaveJSProperty("complete", true);
  await expect
    .poll(() => insured.locator("img").evaluate((img: HTMLImageElement) => img.naturalWidth))
    .toBeGreaterThan(0);
  // Without a photo there is the same mark as in the other lists.
  await expect(page.getByRole("listitem").filter({ hasText: "Bucket" }).locator("img")).toHaveCount(0);
  await page.getByRole("searchbox", { name: "Search items and locations" }).fill("cellar");
  await expect(page.getByRole("listitem").filter({ hasText: "Bucket" })).toHaveCount(0);
  await expect(insured).toBeVisible();
});

test("Insurance comes back with what was typed just before an item was opened", async ({ page }) => {
  await demo(page);
  const items = Array.from({ length: 60 }, (_, i) =>
    covered(`Chair ${String(i).padStart(2, "0")}`, { insured: i % 2 === 0, value: 60 - i })
  );
  await page.route("**/api/v1/coverage", route => route.fulfill({ json: report([...items, covered("Table")]) }));
  await page.goto("/insurance");
  const rows = page.locator("main li a[href^='/item/']");
  await expect(rows).toHaveCount(25);
  await page.getByRole("button", { name: "Page 3", exact: true }).click();
  await expect(rows).toHaveCount(11);
  await expect(page).toHaveURL(/page=3/);

  const search = page.getByRole("searchbox", { name: "Search items and locations" });
  await search.fill("chair 0");
  await expect(rows).toHaveCount(10);
  // At once, before the pause after which typed text goes to the address.
  await rows.first().click();
  await expect(page).toHaveURL(/\/item\//);
  await page.goBack();
  await expect(search).toHaveValue("chair 0");
  await expect(rows).toHaveCount(10);
  await expect(page).toHaveURL(/\/insurance\?q=chair\+0$/);
});

test("Insurance keeps its address right when an item does not open after all", async ({ page }) => {
  await demo(page);
  const list = Promise.withResolvers<void>();
  await page.route("**/api/v1/coverage", async route => {
    await list.promise;
    await route.fulfill({ json: report([covered("Boiler", { insured: true }), covered("Table")]) });
  });
  await page.goto("/insurance");
  await expect(page.getByText("Loading…")).toBeVisible();
  // The code of the item page is asked for as soon as a link to one is on screen. It is on its way until the end.
  const hold = Promise.withResolvers<void>();
  const asked = Promise.withResolvers<void>();
  await page.route("**/_nuxt/**", async route => {
    asked.resolve();
    await hold.promise;
    await route.continue().catch(() => undefined);
  });
  list.resolve();
  const rows = page.locator("main li a[href^='/item/']");
  await expect(rows).toHaveCount(2);
  const search = page.getByRole("searchbox", { name: "Search items and locations" });
  await search.fill("Boiler");
  await rows.first().click();
  await asked.promise;
  await expect(page).toHaveURL(/\/insurance\?q=Boiler$/);
  await page.getByRole("link", { name: "Insurance", exact: true }).click();
  await search.fill("");
  await expect(rows).toHaveCount(2);
  await expect(page).toHaveURL(/\/insurance$/);
  hold.resolve();
});

test.describe("value", () => {
  const valued = (name: string, value: number, more: Partial<ValueItem> = {}): ValueItem => ({
    id: name,
    name,
    value,
    valueSource: "estimate",
    isVehicle: false,
    asOf: "",
    tagIds: [],
    quantity: 1,
    ...more,
  });
  const place = (i: number) => ({ id: `place-${i}`, name: `Place ${i}` });
  const data: ValueReport = {
    history: [
      { date: "2026-03-01", total: 100, basis: "imported", itemCount: 1 },
      { date: "2026-04-01", total: 300, basis: "value", itemCount: 2 },
      { date: "2026-06-01", total: 450, basis: "value", itemCount: 3 },
    ],
    locations: [1, 2, 3, 4].map(place),
    tags: Array.from({ length: 8 }, (_, i) => ({ id: `tag-${i}`, name: `Tag ${i}`, color: "", isVehicle: false })),
    items: [
      valued("Sofa", 400, { locationId: "place-1", tagIds: Array.from({ length: 8 }, (_, i) => `tag-${i}`) }),
      ...Array.from({ length: 28 }, (_, i) =>
        valued(`Cup ${String(i).padStart(2, "0")}`, 1, { locationId: "place-2" })
      ),
      valued("Gift", 0, { locationId: "place-3" }),
      valued("Unknown", 0, { locationId: "place-4", value: null, valueSource: "" }),
    ],
  } as ValueReport;

  async function open(page: Page, path = "/value", before?: () => Promise<void> | undefined) {
    await demo(page);
    await page.route("**/api/v1/value", async route => {
      await before?.();
      await route.fulfill({ json: data }).catch(() => undefined);
    });
    await page.goto(path);
    await expect(page.getByText(/Filtered value:/)).toBeVisible();
  }

  test("keeps the valuation tooltip inside the plot at every point", async ({ page }) => {
    await demo(page);
    const history = data.history.map((point, i) => ({ ...point, total: 123456.78 - (2 - i) * 20000 }));
    await page.route("**/api/v1/value", route => route.fulfill({ json: { ...data, history } }));
    await page.goto("/value");
    const plot = page.getByTestId("value-chart").getByRole("group");
    const status = plot.getByRole("status");
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      await plot.focus();
      for (const [key, amount] of [
        ["Home", "$83,456.78"],
        ["ArrowRight", "$103,456.78"],
        ["End", "$123,456.78"],
      ] as const) {
        await plot.press(key);
        await expect(status).toContainText(amount);
        await expect
          .poll(() =>
            status.evaluate(node => {
              const box = node.getBoundingClientRect();
              const frame = node.parentElement!.getBoundingClientRect();
              return (
                box.left >= frame.left &&
                box.right <= frame.right + 1 &&
                box.bottom <= frame.bottom &&
                [...node.children].every(line => line.clientHeight <= parseFloat(getComputedStyle(line).lineHeight) + 1)
              );
            })
          )
          .toBe(true);
      }
    }
  });

  test("draws its history, and names each point for a pointer and the keyboard", async ({ page }) => {
    await open(page);
    const chart = page.getByTestId("value-chart");
    const plot = chart.getByRole("group", {
      name: "Total value over time, from $100.00 on Mar 1, 2026 to $450.00 on Jun 1, 2026. The table below has every point.",
    });
    await expect(chart.locator("[data-comparable]")).toHaveCount(2);
    await expect(chart.locator("[data-comparable=true]")).toHaveCount(1);
    await expect(chart).toContainText("Dashed: counted in another or an unknown way");
    // Every amount beside the plot is in view, and the line does not cross one.
    // Measured in one step: the chart is drawn again once it knows its width.
    await expect(async () => {
      const { start, amounts } = await chart.evaluate(element => ({
        start: element.querySelector("svg circle")!.getBoundingClientRect().x,
        amounts: [...element.querySelectorAll("svg text")].map(amount => {
          const { left, right } = amount.getBoundingClientRect();
          return { left, right };
        }),
      }));
      expect(amounts.length).toBeGreaterThan(0);
      for (const { left, right } of amounts) {
        expect(right).toBeLessThan(start);
        expect(left).toBeGreaterThanOrEqual(0);
      }
    }).toPass({ timeout: 5_000 });

    const status = chart.getByRole("status");
    await plot.focus();
    await expect(status).toHaveText(/\$450\.00\s*Jun 1, 2026/);
    await page.keyboard.press("ArrowLeft");
    await expect(status).toHaveText(/\$300\.00\s*Apr 1, 2026/);
    await page.keyboard.press("Home");
    await expect(status).toHaveText(/\$100\.00\s*Mar 1, 2026\s*Imported/);
    await page.keyboard.press("Escape");
    await expect(status).toHaveCount(0);
    const box = (await plot.boundingBox())!;
    await page.mouse.move(box.x + box.width - 4, box.y + 60);
    await expect(status).toContainText("$450.00");
  });

  test("is asked for once, when the collection is known", async ({ page }) => {
    // A browser that has not been here before does not know yet which collection is open.
    const collections = Promise.withResolvers<void>();
    const asked = Promise.withResolvers<void>();
    await page.route("**/api/v1/groups/all", async route => {
      asked.resolve();
      await collections.promise;
      await route.continue().catch(() => undefined);
    });
    let requests = 0;
    page.on("request", request => {
      if (new URL(request.url()).pathname === "/api/v1/value") requests++;
    });
    const opened = open(page);
    await asked.promise;
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Value");
    await page.waitForTimeout(500);
    expect(requests).toBe(0);
    collections.resolve();
    await opened;
    await page.waitForTimeout(500);
    expect(requests).toBe(1);
  });

  test("folds what is worth nothing, and the tags that would fill a row", async ({ page }) => {
    await open(page);
    const places = page
      .locator("section > div")
      .filter({ has: page.getByRole("heading", { name: "Value by location" }) });
    await expect(places.getByRole("listitem")).toHaveText([/Place 1/, /Place 2/]);
    const more = places.getByRole("button", { name: "Show 2 at zero or without a value" });
    await more.click();
    await expect(places.getByRole("listitem")).toHaveCount(4);
    await expect(places.getByRole("listitem").filter({ hasText: "Place 3" })).toContainText("$0.00");
    await expect(places.getByRole("listitem").filter({ hasText: "Place 4" })).toContainText("—");
    await places.getByRole("button", { name: "Hide those at zero or without a value" }).click();
    await expect(places.getByRole("listitem")).toHaveCount(2);

    const sofa = page.getByRole("row", { name: /Sofa/ });
    await expect(sofa).not.toContainText("Tag 5");
    await sofa.getByRole("button", { name: "Show 3 more tags" }).click();
    await expect(sofa).toContainText("Tag 7");
    await expect(sofa.getByRole("button", { name: /Tag 5/ })).toBeFocused();
  });

  test("lines up its amounts, and comes back with its filters", async ({ page }) => {
    let hold = undefined as Promise<void> | undefined;
    await open(page, "/value", () => hold);
    const right = async (name: string) => {
      const box = await page
        .getByRole("row", { name })
        .getByText(/^\$[\d.,]+$/)
        .first()
        .boundingBox();
      return Math.round(box!.x + box!.width);
    };
    expect(await right("Sofa")).toBe(await right("Cup 03"));
    // Also in the history, under the end of its heading.
    const history = page.getByRole("table").filter({ has: page.getByRole("cell", { name: /Mar 1, 2026/ }) });
    const heading = history.getByRole("columnheader", { name: "Total value" });
    const end = await heading.evaluate(cell => {
      const range = document.createRange();
      range.selectNodeContents(cell);
      return Math.round(range.getBoundingClientRect().right);
    });
    for (const amount of ["$100.00", "$300.00", "$450.00"]) {
      const box = (await history.getByText(amount, { exact: true }).first().boundingBox())!;
      expect(Math.abs(box.x + box.width - end)).toBeLessThanOrEqual(1);
    }

    await page.getByRole("combobox", { name: "Sort" }).click();
    await page.getByRole("option", { name: "Name: A to Z" }).click();
    await page.getByRole("button", { name: "Page 2", exact: true }).click();
    await expect(page).toHaveURL(/\/value\?(?=.*sort=name)(?=.*page=2)/);
    const cup = page.getByRole("link", { name: "Cup 27" });
    await cup.scrollIntoViewIfNeeded();
    const place = Math.round((await cup.boundingBox())!.y);
    expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(100);
    await cup.click();
    await expect(page).toHaveURL(/\/item\//);
    // The report comes long after the page has opened, and its rows are still where they were.
    const late = Promise.withResolvers<void>();
    hold = late.promise;
    await page.goBack();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Value");
    await expect(page.getByText("Loading…")).toBeVisible();
    // By now the page has been at its top for a while.
    await page.waitForTimeout(500);
    late.resolve();
    const moved = async () => Math.abs((await cup.boundingBox())!.y - place);
    await expect.poll(moved).toBeLessThanOrEqual(2);
    await page.waitForTimeout(1200);
    expect(await moved()).toBeLessThanOrEqual(2);
    // Forward and Back again while the report is still on its way: the place is not that of the empty page.
    const slow = Promise.withResolvers<void>();
    hold = slow.promise;
    await cup.click();
    await expect(page).toHaveURL(/\/item\//);
    await page.goBack();
    await expect(page.getByText("Loading…")).toBeVisible();
    await page.goForward();
    await expect(page.getByText("Loading…")).toHaveCount(0);
    await page.goBack();
    await expect(page.getByText("Loading…")).toBeVisible();
    slow.resolve();
    await expect.poll(moved).toBeLessThanOrEqual(2);
    // So they are when the report is there at once.
    hold = undefined;
    await cup.click();
    await expect(page).toHaveURL(/\/item\//);
    await page.goBack();
    await expect(cup).toBeVisible();
    await expect.poll(moved).toBeLessThanOrEqual(2);
    // A link opens the page anew, at its top.
    await cup.click();
    await expect(page).toHaveURL(/\/item\//);
    await page.getByRole("link", { name: "Value", exact: true }).click();
    await expect(page.getByRole("row", { name: /Sofa/ })).toBeVisible();
    await page.waitForTimeout(300);
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
    await page.goBack();
    // Without a wait for the item, whose page may not have opened yet.
    await page.goBack();
    await expect(page).toHaveURL(/\/value\?/);
    await expect.poll(moved).toBeLessThanOrEqual(2);
    await expect(page.getByRole("combobox", { name: "Sort" })).toContainText("Name: A to Z");
    await page.getByRole("button", { name: "Clear filters" }).click();
    await expect(page).toHaveURL(/\/value$/);
    await expect(page.getByRole("row", { name: /Sofa/ })).toBeVisible();
  });

  // The router opens the same page for both.
  for (const path of ["/value", "/value/"])
    test(`reads its address again when Back comes to one that it wrote, from ${path}`, async ({ page }) => {
      await open(page, path);
      const sort = page.getByRole("combobox", { name: "Sort" });
      await sort.click();
      await page.getByRole("option", { name: "Name: A to Z" }).click();
      await expect(page).toHaveURL(/\/value\/?\?sort=name$/);
      await page.getByRole("link", { name: "Value", exact: true }).click();
      await expect(page).toHaveURL(/\/value$/);
      await expect(sort).toContainText("Value: high to low");
      await page.evaluate(() => window.scrollTo({ top: 300 }));
      await page.goBack();
      await expect(page).toHaveURL(/\/value\/?\?sort=name$/);
      await expect(sort).toContainText("Name: A to Z");
      // It was left at its top.
      await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(0);
      await page.goForward();
      await expect(sort).toContainText("Value: high to low");
      await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(300);
      await sort.click();
      await page.getByRole("option", { name: "Name: A to Z" }).click();
      await expect(page).toHaveURL(/\/value\?sort=name$/);
    });

  test("ignores an address that names nothing", async ({ page }) => {
    await open(page, "/value?page=99999&sort=sideways&scope=moon");
    await expect(page.locator("main [aria-current=page]").filter({ hasText: /^\d+$/ })).toHaveText("2");
    await expect(page.getByRole("combobox", { name: "Sort" })).toContainText("Value: high to low");
  });
});
