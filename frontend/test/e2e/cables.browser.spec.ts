import { randomUUID as uuid } from "node:crypto";
import { expect, test, type APIRequestContext, type Page, type Route } from "../playwright";
import { signIn } from "./account";
import { choose, fillLength } from "./form-controls";

test.use({ serviceWorkers: "block" });
test.describe.configure({ timeout: 120_000 });

const main = (page: Page) => page.getByRole("main");
const evidence = (page: Page) => page.getByRole("region", { name: "Cable evidence" });
const table = (page: Page) => page.getByRole("table", { name: "Capabilities and evidence" });
const cableTab = (page: Page) => page.getByRole("tabpanel", { name: "Cable", exact: true });
const results = (page: Page) => page.locator("[data-library] article").getByRole("link");
const filters = (page: Page) => page.getByRole("button", { name: /^Filters/ });

/** An account with the cable library on, and a way to describe cables. */
async function library(page: Page, request: APIRequestContext) {
  const account = await signIn(page, request);
  const group = await account.call<{ id: string }>("get", "/groups");
  await account.call("put", "/groups", { ...group, cablesEnabled: true });
  const house = await account.location("House");
  const end = (label: string, connector = "usb.c") => ({
    id: uuid(),
    label,
    connector,
    role: "unknown",
    termination: "plug",
    subtype: "",
    details: "",
  });
  async function cable(name: string, values: Record<string, unknown> = {}) {
    const id = await account.item(name, house);
    const endpoints = [end("A"), end("B")];
    const profile = {
      kind: "cable",
      lengthMm: 1000,
      lengthEvidence: "marked",
      colors: "",
      construction: "unknown",
      shielding: "unknown",
      jacket: "",
      environmentRating: "",
      reserved: false,
      configurations: [],
      endpoints,
      paths: [
        {
          id: uuid(),
          from: endpoints[0]!.id,
          to: endpoints[1]!.id,
          kind: "direct",
          direction: "both",
          protocols: [],
          mapping: "",
          channels: [],
        },
      ],
      ...values,
    };
    await account.call("put", `/entities/${id}/cable-profile`, { expectedRevision: 0, requestKey: uuid(), profile });
    return { id, profile };
  }
  const stored = (id: string) =>
    account.call<{ revision: number; profile: Record<string, unknown> }>("get", `/entities/${id}/cable-profile`);
  async function record(id: string, method: string, measurements: object[]) {
    await account.call("post", `/entities/${id}/cable-tests`, {
      method,
      tester: "Bench meter",
      conditions: "On the bench",
      citation: "",
      rawText: "",
      observedAt: new Date().toISOString(),
      expectedRevision: (await stored(id)).revision,
      requestKey: uuid(),
      preview: false,
      measurements: measurements.map(m => ({
        unit: "",
        members: [],
        notes: "",
        status: "supported",
        outcome: "pass",
        ...m,
      })),
    });
  }
  const spool = (name = "Blue wire", values = {}) =>
    cable(name, { kind: "bulk_wire_spool", lengthMm: 30_000, endpoints: [], paths: [], ...values });
  const stock = (id: string) =>
    account.call<{ revision: number; movements: { remainingMm?: number; snapshot: string }[] }>(
      "get",
      `/entities/${id}/wire-stock`
    );
  return { account, house, cable, spool, stock, stored, record };
}

test("the library shows its cables first, and folds the rest away", async ({ page, request }) => {
  const { cable } = await library(page, request);
  await cable("Short cable");
  await cable("Long cable", { lengthMm: 1829 });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/cables");
  await expect(results(page)).toHaveText([/Long cable/, /Short cable/]);
  await expect(results(page).first()).toBeInViewport();
  for (const folded of ["Describe a cable", "Asset ID or HomeBox QR link", "Maximum length"])
    await expect(page.getByLabel(folded, { exact: true })).toBeHidden();
  await expect(filters(page)).toHaveAttribute("aria-expanded", "false");

  // A length takes a unit: a cable saved as 6 ft has at least 6 ft.
  await filters(page).click();
  await fillLength(main(page), "Minimum length", "6", "ft");
  await page.getByRole("button", { name: "Search cables" }).click();
  await expect(results(page)).toHaveText([/Long cable/]);
  await expect(filters(page)).toHaveText("Filters (1)");
  await expect(filters(page)).toHaveAttribute("aria-expanded", "false");
  await expect(page.getByRole("heading", { name: "1 result", exact: true })).toBeFocused();

  // What is beside the list searches at once, with the filters that count and no others.
  await filters(page).click();
  await fillLength(main(page), "Maximum length", "1", "cm");
  await page.getByRole("searchbox", { name: "Name, model or description" }).fill("cable");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/%22text%22:%22cable%22/);
  await expect(results(page)).toHaveText([/Long cable/]);
  await expect(filters(page)).toHaveText("Filters (1)");
  await expect(page.getByRole("spinbutton", { name: "Maximum length", exact: true })).toHaveValue("1");

  // The address keeps the search.
  await page.reload();
  await expect(results(page)).toHaveText([/Long cable/]);
  await expect(filters(page)).toHaveText("Filters (1)");
});

test("the finder has a tab, and an old link of a port opens it", async ({ page, request }) => {
  const { cable, account, house } = await library(page, request);
  await cable("Desk cable");
  const device = await account.item("Dock", house);
  await page.goto("/cables");
  await page.getByRole("tab", { name: "Compatibility finder" }).click();
  await expect(page).toHaveURL(/tab=finder/);
  await expect(page.getByTestId("finder-filters")).toContainText("None is set");
  await page.getByRole("tab", { name: "Cables", exact: true }).click();
  await filters(page).click();
  await fillLength(main(page), "Minimum length", "50", "cm");
  await page.getByRole("button", { name: "Search cables" }).click();
  await expect(filters(page)).toHaveText("Filters (1)");
  await page.getByRole("tab", { name: "Compatibility finder" }).click();
  await expect(page.getByTestId("finder-filters")).toContainText("At least 500 mm");

  const port = {
    id: uuid(),
    label: "Rear port",
    connector: "usb.c",
    termination: "receptacle",
    role: "unknown",
    subtype: "",
    details: "",
    position: "",
    revision: 0,
    claims: [],
  };
  await account.call("post", `/entities/${device}/cable-connections`, {
    action: "save_port",
    expectedRevision: 0,
    notes: "",
    requestKey: uuid(),
    port,
  });
  const { ports } = await account.call<{ ports: { id: string }[] }>("get", `/entities/${device}/cable-connections`);
  await page.goto(`/cables?sourcePort=${ports[0]!.id}&sourceDevice=${device}`);
  await expect(page.getByRole("tab", { name: "Compatibility finder" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("checkbox", { name: "Use a saved source port" })).toBeChecked();
  // The port stays chosen when the list has written its filters into the address.
  await expect(page).toHaveURL(/filters=/);
  await expect(page.getByRole("combobox", { name: "Source port" })).toHaveText(/^Rear port/);
  // Once the list was opened, only Back brings the port of the link back.
  const source = page.getByRole("combobox", { name: "Source port" });
  await choose(source, { label: "Choose an available port" });
  await page.getByRole("tab", { name: "Cables", exact: true }).click();
  await expect(page).not.toHaveURL(/sourcePort|tab=/);
  await page.goBack();
  await expect(source).toHaveText(/^Rear port/);
  await page.getByRole("tab", { name: "Cables", exact: true }).click();
  await expect(page).not.toHaveURL(/sourcePort|tab=/);
  await page.reload();
  await expect(results(page)).toHaveCount(1);
  await expect(page.getByRole("tab", { name: "Cables", exact: true })).toHaveAttribute("aria-selected", "true");
});

/** An answer that broke off halfway. */
const cutOff = { status: 200, contentType: "application/json", body: '{"connectors":[' };

/** Holds the answers to a request until they are let go. */
async function hold(page: Page, url: string, matches: (body: string) => boolean = () => true) {
  const released = Promise.withResolvers<void>();
  const asked = Promise.withResolvers<void>();
  await page.route(url, async route => {
    if (!matches(route.request().postData() ?? "")) return route.fallback();
    asked.resolve();
    await released.promise;
    await route.continue().catch(() => undefined);
  });
  return { asked: asked.promise, release: released.resolve };
}

test("a filter that was not applied stays out of a search from beside the list", async ({ page, request }) => {
  const { cable } = await library(page, request);
  await cable("Desk cable");
  await page.goto("/cables");
  await expect(results(page)).toHaveCount(1);
  await filters(page).click();
  const connector = page.getByRole("combobox", { name: "Connector A", exact: true });
  await choose(connector, { label: "USB Type-C" });
  const slow = await hold(page, "**/cables/search", body => body.includes('"sort":"name"'));
  const bodies: { sort: string; from: { connector: string } }[] = [];
  page.on("request", sent => sent.url().endsWith("/cables/search") && bodies.push(sent.postDataJSON()));
  await page.getByRole("button", { name: "Search cables" }).click();
  await slow.asked;
  await choose(connector, { label: "HDMI Type A" });
  await choose(page.getByRole("combobox", { name: "Sort by" }), "length");
  await expect(results(page)).toHaveText([/Desk cable/]);
  await expect(filters(page)).toHaveText("Filters (1)");
  slow.release();
  // What was asked for with the button counts, although its answer never came.
  expect(bodies.map(({ sort, from }) => [sort, from.connector])).toEqual([
    ["name", "usb.c"],
    ["length", "usb.c"],
  ]);
  await expect(connector).toHaveText(/HDMI/);
});

test("a saved search keeps its filters when the order changes before it is answered", async ({ page, request }) => {
  const { spool } = await library(page, request);
  await spool("Blue wire");
  await spool("Red wire");
  await page.goto("/cables");
  await choose(page.getByRole("combobox", { name: "Inventory" }), { label: "Wire stock" });
  await expect(results(page)).toHaveCount(2);
  await page.getByRole("searchbox", { name: "Name, model or description" }).fill("Red");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/%22text%22:%22Red%22/);
  const slow = await hold(page, "**/cables/search", body => body.includes('"sort":"name"'));
  await page.reload();
  await slow.asked;
  const name = page.getByRole("searchbox", { name: "Name, model or description" });
  await expect(name).toHaveValue("Red");
  await choose(page.getByRole("combobox", { name: "Sort by" }), "length");
  await expect(page).toHaveURL(/%22sort%22:%22length%22/);
  await expect(results(page)).toHaveText([/Red wire/]);
  await expect(page.getByRole("combobox", { name: "Inventory" })).toHaveText("Wire stock");
  slow.release();

  // What is typed while a saved search is on its way stays too.
  const again = await hold(page, "**/cables/search", body => body.includes('"sort":"length"'));
  await page.reload();
  await again.asked;
  await expect(name).toHaveValue("Red");
  await name.fill("Red and long");
  again.release();
  await expect(results(page)).toHaveText([/Red wire/]);
  await expect(name).toHaveValue("Red and long");
});

test("another collection starts without the filters and ports of the last one", async ({ page, request }) => {
  const { cable, account } = await library(page, request);
  await cable("Desk cable");
  const { id } = await account.call<{ id: string }>("post", "/groups", { name: "Second collection" });
  const headers = { "X-Tenant": id };
  const second = await (await page.request.get("/api/v1/groups", { headers })).json();
  const on = await page.request.put("/api/v1/groups", { headers, data: { ...second, cablesEnabled: true } });
  expect(on.ok()).toBe(true);
  await page.goto(`/cables?sourcePort=${uuid()}&sourceDevice=${uuid()}&filters={"text":"Desk"}`);
  await expect(page.getByRole("checkbox", { name: "Use a saved source port" })).toBeChecked();
  await expect(page).toHaveURL(/filters=.*Desk/);
  await page.getByRole("combobox", { name: "Select collection" }).click();
  const reloaded = page.waitForEvent("load");
  await page.getByRole("option", { name: "Second collection" }).click();
  await reloaded;
  await expect(page.getByRole("combobox", { name: "Select collection" })).toContainText("Second collection");
  await expect(page).toHaveURL(/filters=/);
  await expect(page).not.toHaveURL(/Desk|sourcePort|sourceDevice/);
  await page.getByRole("tab", { name: "Compatibility finder" }).click();
  await expect(page.getByRole("checkbox", { name: "Use a saved source port" })).not.toBeChecked();
});

test("closing a bulk change asks again for the list that was chosen meanwhile", async ({ page, request }) => {
  const { cable, spool } = await library(page, request);
  await cable("Desk cable");
  await spool("Blue wire");
  await page.goto("/cables");
  await page.getByRole("checkbox", { name: "Select this page" }).check();
  await page.getByLabel("New colors").fill("Black");
  await page.getByRole("button", { name: "Preview edits" }).click();
  const close = page.getByRole("button", { name: "Close and refresh" });
  await expect(close).toBeVisible();
  const slow = await hold(page, "**/cables/search");
  const asked: boolean[] = [];
  page.on("request", sent => sent.url().endsWith("/cables/search") && asked.push(sent.postDataJSON().stock));
  await choose(page.getByRole("combobox", { name: "Inventory" }), { label: "Wire stock" });
  await slow.asked;
  await close.click();
  await expect.poll(() => asked).toEqual([true, true]);
  slow.release();
  await expect(results(page)).toHaveText([/Blue wire/]);
  await expect(page).toHaveURL(/%22stock%22:true/);
});

test("the list that arrives late leaves the answer of the finder", async ({ page, request }) => {
  const { cable } = await library(page, request);
  await cable("Desk cable");
  const slow = await hold(page, "**/cables/search");
  await page.goto("/cables?tab=finder");
  await slow.asked;
  const finder = page.getByRole("region", { name: "Compatibility finder" });
  await finder.getByRole("button", { name: "Find compatible cables" }).click();
  const answer = finder.getByRole("article").or(finder.getByText(/^No available route/));
  await expect(answer.first()).toBeVisible();
  slow.release();
  await expect(page).toHaveURL(/filters=/);
  await expect(answer.first()).toBeVisible();
});

test("Back brings the filters of its address", async ({ page, request }) => {
  const { cable } = await library(page, request);
  await cable("Short cable", { lengthMm: 1500 });
  await cable("Long cable", { lengthMm: 4000 });
  await page.goto("/cables");
  const search = async (metres: string, count: number) => {
    await filters(page).click();
    await fillLength(main(page), "Minimum length", metres, "m");
    await page.getByRole("button", { name: "Search cables" }).click();
    await expect(results(page)).toHaveCount(count);
    await expect(page).toHaveURL(new RegExp(`%22minimumMm%22:${metres}000`));
  };
  const finder = page.getByRole("tab", { name: "Compatibility finder" });
  await search("1", 2);
  await finder.click();
  await expect(page).toHaveURL(/tab=finder/);
  await page.getByRole("tab", { name: "Cables", exact: true }).click();
  await expect(page).not.toHaveURL(/tab=/);
  await search("3", 1);
  await page.goBack();
  await expect(finder).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("finder-filters")).toContainText("At least 1 m");
  await page.goBack();
  await expect(results(page)).toHaveCount(2);
  await page.goForward();
  await page.goForward();
  await expect(results(page)).toHaveText([/Long cable/]);
  await expect(filters(page)).toHaveText("Filters (1)");
});

test("a cable has one tab, and the old addresses open it at their part", async ({ page, request }) => {
  const { cable, spool } = await library(page, request);
  const { id } = await cable("Desk cable");
  const wire = await spool();
  await page.setViewportSize({ width: 1440, height: 500 });
  for (const [item, old, section, heading] of [
    [id, "testing", "evidence", "Capabilities and evidence"],
    [id, "compatibility", "compatibility", "Connections and compatibility"],
    [wire.id, "stock", "stock", "Wire stock"],
    [wire.id, "testing", "evidence", "Capabilities and evidence"],
  ] as const) {
    await page.goto(`/item/${item}?tab=${old}`);
    await expect(page).toHaveURL(`/item/${item}?tab=specifications&section=${section}`);
    await expect(page.getByRole("tab", { name: "Cable", exact: true })).toHaveAttribute("aria-selected", "true");
    await expect(cableTab(page).getByRole("heading", { name: heading, exact: true })).toBeInViewport();
  }
  for (const gone of ["Specifications", "Testing", "Compatibility", "Stock"])
    await expect(page.getByRole("tab", { name: gone, exact: true })).toHaveCount(0);
  // The label button is in the header of the page.
  await expect(cableTab(page).getByRole("button", { name: "Print label" })).toHaveCount(0);
  await page.goto(`/item/${id}`);
  await page.getByRole("button", { name: "Capabilities and evidence" }).click();
  await expect(page).toHaveURL(`/item/${id}?tab=specifications&section=evidence`);
});

test("evidence is a table that tells a test from a claim", async ({ page, request }) => {
  const { cable, record } = await library(page, request);
  const { id, profile } = await cable("Desk cable");
  const power = { property: "power.rating", unit: "mW", numberValue: 240_000 };
  await record(id, "Documented claim", [{ source: "manufacturer", ...power, outcome: "not_attempted" }]);
  await record(id, "E-marker reader", [
    { source: "marker", ...power },
    { source: "marker", property: "display.alt_mode", boolValue: false, status: "explicitly_unsupported" },
  ]);
  await page.goto(`/item/${id}?tab=testing`);
  await expect(evidence(page)).toContainText("Nothing here was measured on this cable");
  await record(id, "Continuity tester", [
    { source: "continuity", property: "electrical.continuity", boolValue: true, pathId: profile.paths[0]!.id },
    {
      source: "resistance",
      property: "electrical.resistance",
      unit: "mΩ",
      numberValue: 85,
      outcome: "inconclusive",
      notes: "Not steady",
    },
  ]);
  await page.reload();
  const cells = async (row: number) =>
    (await table(page).getByRole("row").nth(row).locator("th, td").allInnerTexts()).map(text =>
      text.split(/\n+/).filter(Boolean).join(" / ")
    );
  await expect(table(page).getByRole("columnheader")).toHaveText(["Property", "Value", "Based on", "Result"]);
  const rows = [1, 2, 3, 4, 5].map(cells);
  expect((await Promise.all(rows)).sort()).toEqual(
    [
      ["Continuity / A ↔ B", "Yes", "Tested / Continuity", "Pass / Verified"],
      ["Resistance / Not steady", "85 mΩ", "Tested / Resistance", "Inconclusive"],
      ["Rated power", "240 W", "Marker", "Pass / Not measured"],
      ["DisplayPort Alt Mode", "No / Explicitly unsupported", "Marker", "Pass / Not measured"],
      ["Rated power", "240 W", "Claimed / Manufacturer", "Not tested"],
    ].sort()
  );
  // What was tested comes first.
  expect((await cells(1))[2]).toMatch(/^Tested/);
  expect((await cells(5))[2]).toMatch(/^Claimed/);

  // The history has a block for each run, with all that was recorded together.
  await evidence(page).getByText("Test history (5 observations)").click();
  const runs = evidence(page).getByRole("article");
  await expect(runs).toHaveCount(3);
  await expect(runs.first().getByRole("row")).toHaveCount(3);
  await expect(runs.first()).toContainText("Continuity tester");
  await expect(runs.first()).toContainText("Bench meter · On the bench");
  await runs.first().getByRole("button", { name: "Correct run" }).click();
  await expect(evidence(page).getByRole("group", { name: /^Measurement/ })).toHaveCount(2);

  // The overview has the last four, and leads to the rest.
  await page.goto(`/item/${id}`);
  await expect(table(page).getByRole("row")).toHaveCount(5);
  await page.getByRole("button", { name: "Show all results" }).click();
  await expect(page).toHaveURL(/section=evidence/);

  // Nothing is cut off on a phone.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await expect(table(page)).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
});

test("a spool starts with its full length only when somebody says so", async ({ page, request }) => {
  const { spool, stock } = await library(page, request);
  const { id } = await spool();
  await page.goto(`/item/${id}`);
  await page.getByRole("button", { name: "Remaining: not recorded" }).click();
  const panel = cableTab(page);
  await expect(panel.getByText("Original length: 30 m · Marked").first()).toBeVisible();
  const start = panel.getByRole("button", { name: "Start with the full 30 m" });
  await start.click();
  const question = page.getByRole("alertdialog", { name: "Start with the full 30 m" });
  await expect(question).toContainText("only if nothing was cut");
  await question.getByRole("button", { name: "Cancel" }).click();
  await expect(question).toBeHidden();
  expect((await stock(id)).movements).toEqual([]);

  await start.click();
  await question.getByRole("button", { name: "Start with the full 30 m" }).click();
  await expect(panel.getByText("Remaining: 30 m", { exact: true })).toBeVisible();
  await expect(start).toHaveCount(0);
  const { movements } = await stock(id);
  expect(movements).toHaveLength(1);
  expect(movements[0]).toMatchObject({ remainingMm: 30_000 });
  expect(movements[0]!.snapshot).toContain("Original length, nothing cut");

  await panel.getByText("Cut wire", { exact: true }).click();
  await panel.getByLabel("Lead name").fill("Lamp lead");
  await fillLength(panel, "Cut length", "250", "cm");
  await panel.getByLabel("Cut measurement source").fill("Tape");
  await panel.getByRole("button", { name: "Preview cut" }).click();
  await expect(panel.getByText("After cut · 27.5 m remaining")).toBeVisible();
});

test("a test that was not made is not called a test, and a path keeps its direction", async ({ page, request }) => {
  const { cable, record } = await library(page, request);
  const { profile } = await cable("Pattern");
  const [a, b] = profile.endpoints.map(end => ({ ...end, id: uuid() }));
  const path = { ...profile.paths[0]!, id: uuid(), from: a!.id, to: b!.id, direction: "reverse" };
  const { id } = await cable("Charge cable", { endpoints: [a, b], paths: [path] });
  await record(id, "Continuity tester", [
    {
      source: "continuity",
      property: "electrical.continuity",
      pathId: path.id,
      status: "unknown",
      outcome: "not_attempted",
    },
  ]);
  await page.goto(`/item/${id}?tab=testing`);
  await expect(evidence(page)).toContainText("Nothing here was measured on this cable");
  await expect(table(page).getByRole("row").nth(1).locator("th, td")).toHaveText([
    /^Continuity\s*A ← B$/,
    "Unknown",
    "Continuity",
    "Not tested",
  ]);
});

test("a spool is not started from the page of another one", async ({ page, request }) => {
  const { spool, stock } = await library(page, request);
  const blue = await spool("Blue wire");
  const red = await spool("Red wire");
  await page.goto(`/item/${blue.id}?tab=stock`);
  const start = cableTab(page).getByRole("button", { name: "Start with the full 30 m" });
  await expect(start).toBeEnabled();
  const slow = await hold(page, `**/entities/${blue.id}/cable-profile?**`);
  await start.click();
  await slow.asked;
  await page.evaluate(path => {
    const app = (document.querySelector("#__nuxt") as unknown as { __vue_app__: { $nuxt: { $router: unknown } } })
      .__vue_app__;
    return (app.$nuxt.$router as { push: (to: string) => Promise<unknown> }).push(path);
  }, `/item/${red.id}?tab=stock`);
  await expect(page.getByRole("heading", { level: 1, name: /Red wire/ })).toBeVisible();
  const answered = page.waitForResponse(response => response.url().includes(`${blue.id}/cable-profile`));
  slow.release();
  await answered;
  // Long enough for the question or a write to follow the answer.
  await page.waitForTimeout(700);
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  for (const { id } of [blue, red]) expect((await stock(id)).movements).toEqual([]);
});

for (const change of ["the profile", "the stock"] as const) {
  test(`a spool does not start when ${change} changed while the question was open`, async ({ page, request }) => {
    const { spool, stock, stored, account } = await library(page, request);
    const { id, profile } = await spool();
    await page.goto(`/item/${id}?tab=stock`);
    const panel = cableTab(page);
    await panel.getByRole("button", { name: "Start with the full 30 m" }).click();
    const question = page.getByRole("alertdialog", { name: "Start with the full 30 m" });
    await expect(question).toBeVisible();
    const { revision } = await stored(id);
    if (change === "the profile")
      await account.call("put", `/entities/${id}/cable-profile`, {
        expectedRevision: revision,
        requestKey: uuid(),
        profile: { ...profile, lengthMm: 50_000 },
      });
    else
      await account.call("post", `/entities/${id}/wire-stock`, {
        remainingMm: null,
        source: "Somebody else",
        expectedRevision: revision,
        requestKey: uuid(),
      });
    const before = await stock(id);
    await question.getByRole("button", { name: "Start with the full 30 m" }).click();
    await expect(panel.getByText("The spool changed or could not be checked. Nothing was recorded.")).toBeVisible();
    expect((await stock(id)).movements).toEqual(before.movements);
    // An unknown rest that was recorded is an answer too, and stays.
    if (change === "the stock") await expect(panel.getByRole("button", { name: /^Start with/ })).toHaveCount(0);
  });
}

test("removing part of a cable asks in a dialog that says what goes with it", async ({ page, request }) => {
  const { cable, stored, account, house } = await library(page, request);
  const { id, profile } = await cable("Harness");
  const spare = await account.item("Camera tip", house);
  const native: string[] = [];
  page.on("dialog", dialog => {
    native.push(dialog.message());
    void dialog.accept();
  });
  const [a, b] = profile.endpoints;
  const tip = { ...b!, id: uuid(), label: "C", termination: "tip_interface" };
  const configuration = {
    id: uuid(),
    label: "Magnetic",
    tips: [{ interfaceId: tip.id, itemId: spare, snapshot: "Tip" }],
  };
  const { revision } = await stored(id);
  const saved = await page.request.put(`/api/v1/entities/${id}/cable-profile`, {
    data: {
      expectedRevision: revision,
      requestKey: uuid(),
      profile: { ...profile, endpoints: [a, b, tip], configurations: [configuration] },
    },
  });
  expect(saved.ok(), await saved.text()).toBe(true);
  await page.goto(`/item/${id}/edit`);
  const editor = page.getByRole("region", { name: "Cable profile" });
  const remove = (label: string) =>
    editor.getByRole("group", { name: `Endpoint ${label}`, exact: true }).getByRole("button", {
      name: "Remove endpoint and related paths",
    });
  // No path uses this end, but a tip does.
  await remove("C").click();
  const question = page.getByRole("alertdialog", { name: "Remove endpoint C" });
  await expect(question).toContainText("This also removes what belongs to it: 1 tip.");
  await question.getByRole("button", { name: "Cancel" }).click();
  await expect(remove("C")).toBeVisible();
  await remove("B").click();
  const other = page.getByRole("alertdialog", { name: "Remove endpoint B" });
  await expect(other).toContainText("1 path");
  await other.getByRole("button", { name: "Remove endpoint B" }).click();
  await expect(editor.getByRole("group", { name: /^Endpoint/ })).toHaveCount(2);
  await expect(editor.getByRole("group", { name: /^Path/ })).toHaveCount(0);
  await editor.getByRole("button", { name: "Remove configuration and related paths" }).click();
  await page
    .getByRole("alertdialog", { name: "Remove configuration Magnetic" })
    .getByRole("button", { name: "Remove configuration Magnetic" })
    .click();
  await expect(editor.getByRole("group", { name: /^Configuration/ })).toHaveCount(0);
  expect(native).toEqual([]);
});

test("a new connector reaches the collection only with the save", async ({ page, request }) => {
  const { cable, account, stored } = await library(page, request);
  const { id } = await cable("Camera cable");
  const known = async () =>
    (await account.call<{ connectors: { label: string }[] }>("get", "/cable-definitions")).connectors
      .map(connector => connector.label)
      .filter(label => label.startsWith("Camera"));
  const editor = page.getByRole("region", { name: "Cable profile" });
  const add = async (name: string) => {
    await editor.getByText("Connector not in the list?").click();
    await editor.getByLabel("Custom connector name").fill(name);
    await editor.getByRole("button", { name: "Add connector" }).click();
    await expect(editor.getByText(`${name} is new, and is added to the collection when you save.`)).toBeVisible();
  };
  const connector = editor.getByRole("group", { name: "Endpoint A" }).getByRole("combobox", { name: "Connector" });

  await page.goto(`/item/${id}/edit`);
  await add("Camera dock");
  await choose(connector, { label: "Camera dock" });
  await page
    .getByRole("link", { name: "Cancel" })
    .or(page.getByRole("button", { name: "Cancel" }))
    .first()
    .click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Discard changes" }).click();
  await expect(page).toHaveURL(new RegExp(`/item/${id}(\\?|$)`));
  expect(await known()).toEqual([]);

  // Nobody can tell whether it was added, and then the item is refused: one connector, and a word about it.
  await page.goto(`/item/${id}/edit`);
  await add("Camera dock");
  await choose(connector, { label: "Camera dock" });
  const save = page.getByRole("button", { name: "Save", exact: true });
  await page.route(
    "**/api/v1/cable-definitions",
    async route => {
      await route.fetch();
      await route.abort();
    },
    { times: 1 }
  );
  await page.route("**/cable-definitions?**", route => route.fulfill(cutOff), { times: 1 });
  const sent: string[] = [];
  page.on("request", r => r.url().includes("/detail-edit") && r.method() === "PUT" && sent.push(r.url()));
  await save.click();
  await expect(
    page.getByText("The server did not confirm whether the connector “Camera dock” was added to the collection")
  ).toBeVisible();
  expect(sent).toEqual([]);
  await page.route("**/detail-edit", route => route.fulfill({ status: 422, json: { error: "refused" } }), { times: 1 });
  await save.click();
  await expect(
    page.getByText("These connectors were already added to the collection: Camera dock.", { exact: false })
  ).toBeVisible();
  await save.click();
  await expect(page).toHaveURL(new RegExp(`/item/${id}(\\?|$)`));
  expect(await known()).toEqual(["Camera dock"]);
  const { profile } = await stored(id);
  expect((profile.endpoints as { connector: string }[])[0]!.connector).toMatch(/^custom\./);
});

for (const [answer, lose] of [
  ["was lost", (route: Route) => route.abort()],
  ["broke off", (route: Route) => route.fulfill(cutOff)],
] as const)
  test(`a connector whose answer ${answer} is found again, and the item is saved`, async ({ page, request }) => {
    const { cable, account, stored } = await library(page, request);
    const { id } = await cable("Camera cable");
    await page.goto(`/item/${id}/edit`);
    const editor = page.getByRole("region", { name: "Cable profile" });
    await editor.getByText("Connector not in the list?").click();
    await editor.getByLabel("Custom connector name").fill("Camera dock");
    await editor.getByRole("button", { name: "Add connector" }).click();
    await choose(editor.getByRole("group", { name: "Endpoint A" }).getByRole("combobox", { name: "Connector" }), {
      label: "Camera dock",
    });
    await page.route(
      "**/api/v1/cable-definitions",
      async route => {
        await route.fetch();
        await lose(route);
      },
      { times: 1 }
    );
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/item/${id}(\\?|$)`));
    const { connectors } = await account.call<{ connectors: { key: string; label: string }[] }>(
      "get",
      "/cable-definitions"
    );
    const added = connectors.filter(connector => connector.label === "Camera dock");
    expect(added).toHaveLength(1);
    expect(((await stored(id)).profile.endpoints as { connector: string }[])[0]!.connector).toBe(added[0]!.key);
  });
