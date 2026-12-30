import type { Locator, Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { choose, offered, openList } from "./form-controls";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.setTimeout(120_000);

const uuid = () => crypto.randomUUID();
const field = (root: Page | Locator, name: string) => root.getByRole("combobox", { name, exact: true });
const text = (root: Page | Locator, name: string) => root.getByRole("textbox", { name, exact: true });

async function owner(page: Page) {
  const email = `cables-${uuid()}@example.com`;
  const password = "Cable fixture password";
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Cable Owner", email, password },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
  const group = await (await page.request.get("/api/v1/groups")).json();
  const enabled = await page.request.put("/api/v1/groups", {
    data: { name: group.name, currency: group.currency, cablesEnabled: true },
  });
  expect(enabled.ok(), await enabled.text()).toBeTruthy();
}

async function item(page: Page, name: string, quantity = 1) {
  const created = await page.request.post("/api/v1/entities", { data: { name, quantity } });
  expect(created.ok(), await created.text()).toBeTruthy();
  return (await created.json()).id as string;
}

async function saveProfile(page: Page, id: string, profile: object) {
  const saved = await page.request.put(`/api/v1/entities/${id}/cable-profile`, {
    data: { expectedRevision: 0, requestKey: uuid(), profile },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
}

const stored = async (page: Page, id: string) =>
  (await (await page.request.get(`/api/v1/entities/${id}/cable-profile`)).json()).profile;

/** A profile in which every enum field holds a value whose stored form is not fit to show. */
async function detailedCable(page: Page, reserved = true) {
  const [cable, tip] = [await item(page, "Bench cable"), await item(page, "Magnetic tip")];
  // The server lists records by ID.
  const [a, b, c, magnetic, power, data] = Array.from({ length: 6 }, uuid).sort() as [
    string,
    string,
    string,
    string,
    string,
    string,
  ];
  const end = { subtype: "", details: "" };
  const path = { mapping: "", protocols: [] as string[], channels: [] as object[] };
  await saveProfile(page, cable, {
    kind: "contactless_charging_lead",
    lengthMm: 1800,
    lengthEvidence: "user_estimate",
    colors: "Black",
    construction: "unknown",
    shielding: "unknown",
    jacket: "Braided nylon",
    environmentRating: "",
    reserved,
    endpoints: [
      { ...end, id: a, label: "A", connector: "usb.c", role: "power_input", termination: "plug" },
      { ...end, id: b, label: "B", connector: "usb.c", role: "unknown", termination: "tip_interface" },
      { ...end, id: c, label: "C", connector: "ethernet.8p8c", role: "bidirectional", termination: "receptacle" },
    ],
    configurations: [
      { id: magnetic, label: "Magnetic", tips: [{ interfaceId: b, itemId: tip, snapshot: "Magnetic tip" }] },
    ],
    paths: [
      {
        ...path,
        id: power,
        from: a,
        to: b,
        kind: "conversion",
        direction: "forward",
        configurationId: magnetic,
        protocols: ["USB PD"],
        channels: [{ signal: "VBUS", inputRole: "", outputRole: "", mapping: "" }],
        converter: { details: "Buck", inputMinMv: 5000, inputMaxMv: 20000 },
      },
      { ...path, id: data, from: a, to: c, kind: "unknown", direction: "unknown" },
    ],
  });
  return { cable, tip, a, b, c, magnetic };
}

async function openEditor(page: Page, id: string) {
  await page.goto(`/item/${id}/edit?setup=cable`);
  const editor = page.locator("[data-cable]");
  await expect(field(editor, "Kind")).toBeVisible();
  return editor;
}

async function saveItem(page: Page) {
  const saved = page.waitForResponse(
    response => response.url().includes("/api/v1/entities/") && response.request().method() === "PUT"
  );
  await page.getByRole("button", { name: "Save", exact: true }).click();
  const response = await saved;
  expect(response.ok(), await response.text()).toBeTruthy();
  await page.waitForURL(url => !url.pathname.endsWith("/edit"));
}

/** Stored spellings: snake_case, dotted keys and record IDs. */
const raw = /\b[a-z]+_[a-z_]+\b|\b(?:usb|ethernet|power|marker)\.[a-z0-9.]+|[0-9a-f]{8}-[0-9a-f]{4}-/;

/** Opens the filters of the cable library, which are folded away. */
async function openFilters(page: Page) {
  await page.getByRole("button", { name: /^Filters/, expanded: false }).click();
}

test("editing one field of a cable profile leaves every stored value alone", async ({ page }) => {
  await owner(page);
  const { cable } = await detailedCable(page);
  const before = await stored(page, cable);

  const editor = await openEditor(page, cable);
  await expect(editor).not.toContainText(raw);
  for (const [name, shown] of [
    ["Kind", "Contactless charging lead"],
    ["Length evidence", "Estimated"],
  ] as const)
    await expect(field(editor, name)).toHaveText(shown);
  const a = editor.getByRole("group", { name: "Endpoint A", exact: true });
  await expect(field(a, "Connector")).toHaveText("USB Type-C");
  await expect(field(a, "Connector")).toHaveAttribute("aria-required", "true");
  await expect(field(a, "Termination")).toHaveText("Plug");
  await expect(field(a, "Role")).toHaveText("Power input");
  await expect(field(a, "Photo")).toHaveText("None");
  for (const name of ["Construction", "Shielding"]) {
    await expect(text(editor, name)).toHaveValue("");
    await expect(text(editor, name)).toHaveAttribute("placeholder", "Unknown");
  }

  await text(editor, "Colors").fill("Blue");
  await saveItem(page);
  expect(await stored(page, cable)).toEqual({ ...before, colors: "Blue" });

  // Each tab loads the cable by itself, so wait for something only its data can show.
  for (const [tab, loaded] of [
    ["overview", "A · USB Type-C"],
    ["specifications", "A · USB Type-C"],
    ["testing", "Record cable test"],
    ["compatibility", "Finds available cables in your inventory"],
  ] as const) {
    await page.goto(`/item/${cable}?tab=${tab}`);
    if (tab === "compatibility") await page.getByText("Compatibility finder", { exact: true }).click();
    await expect(page.getByRole("tabpanel").getByText(loaded).first()).toBeVisible();
    await expect(page.locator("main")).not.toContainText(raw);
  }
});

test("every choice in the cable profile saves its stored value and comes back", async ({ page }) => {
  await owner(page);
  const { cable, a, b, c, magnetic } = await detailedCable(page);
  const before = await stored(page, cable);
  const editor = await openEditor(page, cable);

  await choose(field(editor, "Kind"), "adapter");
  await choose(field(editor, "Length evidence"), "measured");
  await choose(field(editor, "Units"), "cm");
  await editor.getByRole("spinbutton", { name: "Length", exact: true }).fill("180");
  await editor.getByRole("checkbox", { name: "Reserved" }).click();
  const endpoint = editor.getByRole("group", { name: "Endpoint C", exact: true });
  await field(endpoint, "Connector").click();
  await page.getByPlaceholder("Search connectors").fill("micro-b");
  await page
    .getByRole("option", { name: /Micro-B/i })
    .first()
    .click();
  const connector = await field(endpoint, "Connector").getAttribute("data-value");
  expect(connector).toMatch(/^usb\./);
  await choose(field(endpoint, "Termination"), "plug");
  await choose(field(endpoint, "Role"), "power_output");
  const path = editor.getByRole("group", { name: "Path 2", exact: true });
  await choose(field(path, "From"), { label: "B" });
  await choose(field(path, "To"), { label: "A" });
  await choose(field(path, "Direction"), "both");
  await choose(field(path, "How the ends are linked"), "direct");
  await choose(field(path, "Configuration"), { label: "Magnetic" });
  await choose(field(editor.getByRole("group", { name: "Path 1", exact: true }), "Configuration"), { label: "All" });
  await text(editor, "Construction").fill("unknown braid");
  await text(editor, "Shielding").fill("Foil");
  await text(editor, "Shielding").fill("");
  await saveItem(page);

  const after = await stored(page, cable);
  expect(after).toMatchObject({
    kind: "adapter",
    lengthMm: 1800,
    lengthEvidence: "measured",
    reserved: false,
    construction: "unknown braid",
    shielding: "",
  });
  expect(after.endpoints[2]).toEqual({ ...before.endpoints[2], connector, termination: "plug", role: "power_output" });
  expect(after.paths[1]).toMatchObject({
    from: b,
    to: a,
    direction: "both",
    kind: "direct",
    configurationId: magnetic,
  });
  expect(after.paths[0].configurationId ?? null).toBeNull();
  expect(after.endpoints.map((e: { id: string }) => e.id)).toEqual([a, b, c]);

  const again = await openEditor(page, cable);
  await expect(field(again, "Kind")).toHaveText("Adapter");
  await expect(field(again, "Length evidence")).toHaveText("Measured");
  await expect(again.getByRole("checkbox", { name: "Reserved" })).not.toBeChecked();
  await expect(field(again.getByRole("group", { name: "Path 2", exact: true }), "Direction")).toHaveText(
    "Both directions"
  );
  await expect(field(again.getByRole("group", { name: "Path 1", exact: true }), "Configuration")).toHaveText("All");
  await expect(text(again, "Construction")).toHaveValue("unknown braid");
  await expect(text(again, "Shielding")).toHaveValue("");
});

test("a connector can be found by another common name and with the keyboard", async ({ page }) => {
  await owner(page);
  const { cable } = await detailedCable(page);
  const editor = await openEditor(page, cable);
  const connector = field(editor.getByRole("group", { name: "Endpoint A", exact: true }), "Connector");
  await connector.focus();
  await page.keyboard.press("ArrowDown");
  await page.getByPlaceholder("Search connectors").fill("rj45");
  await expect(page.getByRole("option")).toHaveCount(1);
  await page.keyboard.press("Enter");
  await expect(connector).toHaveAttribute("data-value", "ethernet.8p8c");
  await expect(connector).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await page.getByPlaceholder("Search connectors").fill("no such plug");
  await expect(page.getByRole("option")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(connector).toHaveAttribute("data-value", "ethernet.8p8c");
  await expect(connector).toBeFocused();
});

test("cable tests keep custom text, a stored false and unlisted marker states", async ({ page }) => {
  // Some thirty lists are opened here, and WebKit without a graphics card draws the page anew for each.
  test.slow();
  await owner(page);
  const { cable, c, magnetic } = await detailedCable(page);
  const detail = await (await page.request.get(`/api/v1/entities/${cable}/cable-profile`)).json();
  const claim = await page.request.post(`/api/v1/entities/${cable}/cable-tests`, {
    data: {
      method: "Documented claim",
      tester: "",
      conditions: "",
      citation: "Datasheet",
      rawText: "",
      observedAt: new Date().toISOString(),
      expectedRevision: detail.revision,
      requestKey: uuid(),
      preview: false,
      measurements: [
        {
          source: "manufacturer",
          property: "marker.state",
          status: "supported",
          outcome: "not_attempted",
          keyValue: "partial",
          unit: "",
          members: [],
          notes: "",
        },
      ],
    },
  });
  expect(claim.ok(), await claim.text()).toBeTruthy();

  await page.goto(`/item/${cable}?tab=testing`);
  const evidence = page.getByRole("table", { name: "Capabilities and evidence" });
  // The app starts here, which takes long with little CPU.
  await evidence.waitFor({ timeout: 30_000 });
  await expect(evidence.getByRole("row", { name: "Marker read" })).toContainText(/partial\s*Claimed\s*Manufacturer/);
  await page.getByRole("button", { name: "Record cable test" }).click();
  await choose(field(page, "Test preset"), "Custom");
  await text(page, "Setup, target and orientation").fill("Bench supply");
  const first = page.getByRole("group", { name: "Measurement 1", exact: true });
  await choose(field(first, "Evidence source"), "load");
  expect(await offered(field(first, "Property"), "label")).not.toContain("power.polarity");
  await choose(field(first, "Property"), "power.polarity");
  // A cable with three ends and a configuration needs to know what was tested.
  await choose(field(first, "Tested endpoint"), { label: "C" });
  await choose(field(first, "Installed configuration"), { label: "Magnetic" });
  await choose(field(first, "Support"), "supported");
  await choose(field(first, "Value"), { label: "Other" });
  await text(first, "Other value").fill("reverse");
  await choose(field(first, "Outcome"), "pass");
  await page.getByRole("button", { name: "Add measurement" }).click();
  const second = page.getByRole("group", { name: "Measurement 2", exact: true });
  await choose(field(second, "Evidence source"), "continuity");
  await choose(field(second, "Property"), "electrical.continuity");
  await choose(field(second, "Tested path"), { label: /^A → B/ });
  await expect(field(second, "Tested endpoint")).toHaveCount(0);
  await expect(field(second, "Installed configuration")).toHaveText("Magnetic");
  await choose(field(second, "Support"), "supported");
  await choose(field(second, "Value"), { label: "No" });
  await choose(field(second, "Outcome"), "fail");
  await page.getByRole("button", { name: "Preview test" }).click();
  await expect(page.getByRole("heading", { name: "Preview before saving" })).toBeVisible();
  const recorded = page.waitForResponse(r => r.url().endsWith("/cable-tests") && r.request().method() === "POST");
  await page.getByRole("button", { name: "Confirm test" }).click();
  expect((await recorded).ok()).toBeTruthy();

  const history = await (await page.request.get(`/api/v1/entities/${cable}/cable-tests`)).json();
  expect(history.results).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ property: "power.polarity", keyValue: "reverse", endpointId: c }),
      expect.objectContaining({ property: "electrical.continuity", boolValue: false, configurationId: magnetic }),
    ])
  );
  await page.reload();
  await evidence.waitFor({ timeout: 30_000 });
  // "reverse" is also the name of a path direction, but here it is somebody's own text.
  await expect(evidence.getByRole("row", { name: "Polarity" })).toContainText(/reverse\s*Tested\s*Load/);

  // The library finds both custom values, in a fresh search and after a reload.
  for (const [property, value] of [
    ["power.polarity", "reverse"],
    ["marker.state", "partial"],
  ] as const) {
    await page.goto("/cables");
    await openFilters(page);
    await page.getByRole("button", { name: "Add requirement" }).click();
    await choose(field(page, "Capability"), property);
    await choose(field(page, "Evidence"), "any");
    await choose(field(page, "Comparison"), "eq");
    await choose(field(page, "Value"), { label: "Other" });
    await text(page, "Other value").fill(value + " nothing");
    await page.getByRole("button", { name: "Search cables" }).click();
    await expect(page.getByRole("heading", { name: "0 results" })).toBeVisible();
    await openFilters(page);
    await text(page, "Other value").fill(value);
    await page.getByRole("button", { name: "Search cables" }).click();
    await expect(page.getByRole("heading", { name: "1 result", exact: true })).toBeVisible();
    await page.waitForURL(url => (url.searchParams.get("filters") ?? "").includes(`"${value}"`));
    await page.reload();
    await expect(page.getByRole("heading", { name: "1 result", exact: true })).toBeVisible();
    await openFilters(page);
    await expect(text(page, "Other value")).toHaveValue(value);
  }
});

test("a photo can go to the first unit of a converted lot", async ({ page }) => {
  await owner(page);
  const lot = await item(page, "Patch lead", 2);
  const png = Buffer.from(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
    "base64"
  );
  const uploaded = await page.request.post(`/api/v1/entities/${lot}/attachments`, {
    multipart: {
      file: { name: "lead.png", mimeType: "image/png", buffer: png },
      type: "photo",
      name: "lead.png",
      primary: "false",
    },
  });
  expect(uploaded.ok(), await uploaded.text()).toBeTruthy();

  await page.goto(`/item/${lot}?tab=equipment&section=cable`);
  await page.getByText("Batch creation and lot conversion").click();
  await page.getByRole("button", { name: "Prepare units" }).click();
  const photo = field(page, "lead.png");
  await expect(photo).toHaveText("Keep with original");
  const plans: { units: { photos: string[] }[] }[] = [];
  page.on("request", request => {
    if (request.url().endsWith("/cable-batches")) plans.push(request.postDataJSON());
  });
  await page.getByRole("button", { name: "Preview batch" }).click();
  await expect(page.getByText(/no changes saved yet/)).toBeVisible();
  await page.getByRole("button", { name: "Edit units" }).click();
  await choose(photo, { label: /^Unit 1 / });
  await page.getByRole("button", { name: "Preview batch" }).click();
  await expect(page.getByText(/no changes saved yet/)).toBeVisible();
  expect(plans.map(plan => plan.units.map(unit => unit.photos.length))).toEqual([
    [0, 0],
    [1, 0],
  ]);
});

test("choosing the current option again changes nothing", async ({ page }) => {
  await owner(page);
  const { cable } = await detailedCable(page);
  const editor = await openEditor(page, cable);
  const path = editor.getByRole("group", { name: "Path 1", exact: true });
  // Changing the path type resets its converter; picking the same type must not.
  await expect(text(path, "Converter details")).toHaveValue("Buck");
  await choose(field(path, "How the ends are linked"), "conversion");
  await expect(text(path, "Converter details")).toHaveValue("Buck");
  await choose(field(path, "How the ends are linked"), "direct");
  await expect(text(path, "Converter details")).toHaveCount(0);
});

test("choosing the none option again keeps what a new measurement already has", async ({ page }) => {
  await owner(page);
  const { cable } = await detailedCable(page);
  await page.goto(`/item/${cable}?tab=testing`);
  await page.getByRole("button", { name: "Record cable test" }).click();
  const first = page.getByRole("group", { name: "Measurement 1", exact: true });
  await choose(field(first, "Tested endpoint"), { label: "C" });
  await choose(field(first, "Installed configuration"), { label: "Magnetic" });
  // A new measurement has no path yet, which is shown as this option.
  await choose(field(first, "Tested path"), { label: "Whole item or endpoint" });
  await expect(field(first, "Tested endpoint")).toHaveText("C");
  await expect(field(first, "Installed configuration")).toHaveText("Magnetic");
});

test("a component keeps its own name when its picker is shown again", async ({ page }) => {
  await owner(page);
  const { cable } = await detailedCable(page);
  const spare = await item(page, "Spare tip");
  const editor = await openEditor(page, cable);
  await choose(field(editor.getByRole("group", { name: "Endpoint C", exact: true }), "Termination"), "tip_interface");
  const magnetic = editor.getByRole("group", { name: "Configuration Magnetic", exact: true });
  await expect(field(magnetic, "Component")).toHaveText("Magnetic tip");
  await magnetic.getByRole("searchbox", { name: "Search Component" }).fill("Spare");
  await choose(field(magnetic, "Component"), spare);
  await choose(field(magnetic, "Tip interface"), { label: "C" });
  await expect(field(magnetic, "Component")).toHaveText("Spare tip");

  await page.goto(`/item/${cable}?tab=testing`);
  await page.getByRole("button", { name: "Record cable test" }).click();
  await text(page, "Tester model and firmware").fill("FNIRSI 1.2");
  await page.getByRole("searchbox", { name: "Search Tester item" }).fill("Spare");
  await choose(field(page, "Tester item"), spare);
  await text(page, "Setup, target and orientation").fill("Bench");
  const first = page.getByRole("group", { name: "Measurement 1", exact: true });
  await choose(field(first, "Property"), "usb.rate");
  await choose(field(first, "Tested endpoint"), { label: "C" });
  await choose(field(first, "Installed configuration"), { label: "Magnetic" });
  await page.getByRole("button", { name: "Preview test" }).click();
  await expect(page.getByRole("heading", { name: "Preview before saving" })).toBeVisible();
  await page.getByRole("button", { name: "Revise" }).click();
  await expect(field(page, "Tester item")).toHaveText("Spare tip");
});

test("new cables without an asset number are told apart by unit, not by ID", async ({ page }) => {
  await owner(page);
  const lot = await item(page, "Patch lead");
  // As from a server that does not number assets automatically.
  await page.route("**/cable-batches", async route => {
    const response = await route.fetch();
    const plan = await response.json();
    // The preview goes back to the server unchanged when it is confirmed.
    if (route.request().postDataJSON().confirm) for (const row of plan.rows) row.asset = 0;
    await route.fulfill({ response, json: plan });
  });
  await page.goto(`/item/${lot}?tab=equipment&section=cable`);
  await page.getByText("Batch creation and lot conversion").click();
  await page.getByRole("button", { name: "Prepare units" }).click();
  await page.getByRole("button", { name: "Preview batch" }).click();
  await page.getByRole("button", { name: "Confirm batch" }).click();
  await expect(page.getByRole("link", { name: "Patch lead · Unit 2" })).toBeVisible();
  await expect(page.locator("[data-cable]")).not.toContainText(raw);
});

test("a converted lot keeps its unit names when the template changes meanwhile", async ({ page }) => {
  await owner(page);
  const lot = await item(page, "Patch lead", 2);
  const confirming = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route("**/cable-batches", async route => {
    const response = await route.fetch();
    if (route.request().postDataJSON().confirm) {
      confirming.resolve();
      await release.promise;
    }
    await route.fulfill({ response });
  });
  await page.goto(`/item/${lot}?tab=equipment&section=cable`);
  await page.getByText("Batch creation and lot conversion").click();
  await page.getByRole("button", { name: "Prepare units" }).click();
  await text(page.getByRole("group", { name: "Unit 1", exact: true }), "Unit name").fill("Left lead");
  await text(page.getByRole("group", { name: "Unit 2", exact: true }), "Unit name").fill("Right lead");
  await page.getByRole("button", { name: "Preview batch" }).click();
  await page.getByRole("button", { name: "Confirm batch" }).click();
  await confirming.promise;
  await choose(field(page, "Template"), "HDMI");
  release.resolve();
  await expect(page.getByRole("link", { name: "Left lead", exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Right lead", exact: true })).toBeVisible();
  await expect(page.locator("main")).not.toContainText(raw);
});

test("a search in a location that no longer exists does not show its ID", async ({ page }) => {
  await owner(page);
  await page.goto("/cables");
  await openFilters(page);
  await page.getByRole("button", { name: "Search cables" }).click();
  await page.waitForURL(url => url.searchParams.has("filters"));
  const url = new URL(page.url());
  const missing = uuid();
  const filters = { ...JSON.parse(url.searchParams.get("filters")!), locationId: missing, subtree: false };
  url.searchParams.set("filters", JSON.stringify(filters));
  const search = page.waitForRequest(r => r.method() === "POST" && (r.postData() ?? "").includes(missing));
  await page.goto(url.toString());
  await search;
  await openFilters(page);
  await expect(page.getByText("Location · (unavailable)")).toBeVisible();
  await page.getByText("Endpoint details, location and ranking").click();
  await page.getByRole("button", { name: "Clear location (unavailable)" }).click();
  await expect(page.getByText("Location · (unavailable)")).toHaveCount(0);
});

for (const width of [1440, 390]) {
  test(`labels sit directly at their controls at ${width}px`, async ({ page }) => {
    await owner(page);
    const { cable } = await detailedCable(page);
    const [dock, lot] = [await item(page, "Dock"), await item(page, "Patch lead", 2)];
    await page.setViewportSize({ width, height: 900 });

    const measure = async (root: Locator, atLeast: number) => {
      const found = await root.locator(".cable-label").evaluateAll(labels =>
        labels
          .filter(label => label.checkVisibility() && label.getBoundingClientRect().height)
          .map(label => {
            const control = (label.querySelector("input, textarea, [role=combobox], [role=checkbox]") ??
              (label as HTMLLabelElement).control)!;
            // A field with a unit beside it has its name in a label of its own.
            const named = label.querySelector("label") ?? label;
            const node = [...named.childNodes].find(n => n.nodeType === Node.TEXT_NODE && n.textContent!.trim())!;
            const range = document.createRange();
            range.selectNodeContents(node);
            const name = range.getBoundingClientRect();
            const box = control.getBoundingClientRect();
            const beside = control.matches("[role=checkbox], [type=radio]");
            return {
              label: node.textContent!.trim(),
              gap: beside ? name.left - box.right : box.top - name.bottom,
              shift: beside
                ? Math.abs(name.top + name.height / 2 - box.top - box.height / 2)
                : Math.abs(name.left - box.left),
            };
          })
      );
      expect(found.length).toBeGreaterThanOrEqual(atLeast);
      for (const { label, gap, shift } of found) {
        expect(gap, `${label}: distance`).toBeGreaterThanOrEqual(-1);
        expect(gap, `${label}: distance`).toBeLessThanOrEqual(14);
        expect(shift, `${label}: alignment`).toBeLessThanOrEqual(8);
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    };

    await measure(await openEditor(page, cable), 40);
    await page.goto(`/item/${cable}?tab=testing`);
    await page.getByRole("button", { name: "Record cable test" }).click();
    await measure(page.locator("main"), 14);
    await page.goto(`/item/${dock}?tab=equipment&section=cable`);
    await page.getByText("Device ports and connections").click();
    await page.getByRole("button", { name: "Add port" }).click();
    await measure(page.locator("[data-cable]"), 14);
    await page.goto(`/item/${lot}?tab=equipment&section=cable`);
    await page.getByText("Batch creation and lot conversion").click();
    await page.getByRole("button", { name: "Prepare units" }).click();
    await measure(page.locator("[data-cable]"), 12);
    await page.goto("/cables");
    await openFilters(page);
    await page.getByText("Endpoint details, location and ranking").click();
    await page.getByRole("button", { name: "Add requirement" }).click();
    await measure(page.locator("[data-library]"), 20);
    await page.getByRole("tab", { name: "Compatibility finder" }).click();
    await measure(page.locator("[data-library]"), 10);
  });
}

test("a saved port shows names, and connections name their connectors", async ({ page }) => {
  await owner(page);
  const { cable, a } = await detailedCable(page, false);
  const dock = await item(page, "Dock");
  await page.goto(`/item/${dock}?tab=equipment`);
  const panel = page.locator("[data-cable]");
  await panel.getByText("Device ports and connections").click();
  await panel.getByRole("button", { name: "Add port" }).click();
  await text(panel, "Port label").fill("Rear");
  await field(panel, "Port connector").click();
  await page.getByPlaceholder("Search connectors").fill("usb-c");
  await page.keyboard.press("Enter");
  await choose(field(panel, "Port termination"), "receptacle");
  await choose(field(panel, "Port role"), "power_output");
  await choose(field(panel, "Documented polarity"), "positive");
  await panel.getByRole("button", { name: "Save port" }).click();
  await expect(panel.getByText("USB Type-C · Receptacle · Power output")).toBeVisible();
  await expect(panel).not.toContainText(raw);

  const connections = async () => (await page.request.get(`/api/v1/entities/${dock}/cable-connections`)).json();
  const [port] = (await connections()).ports;
  expect(port).toMatchObject({
    connector: "usb.c",
    termination: "receptacle",
    role: "power_output",
    claims: [expect.objectContaining({ property: "power.polarity", keyValue: "positive" })],
  });

  await page.reload();
  await panel.getByText("Device ports and connections").click();
  await panel.getByRole("button", { name: "Edit port" }).click();
  await expect(field(panel, "Port role")).toHaveText("Power output");
  await expect(field(panel, "Documented polarity")).toHaveText("Positive");
  const list = await openList(field(panel, "Documented polarity"));
  await list.getByRole("option", { name: "Unknown" }).click();
  await panel.getByRole("button", { name: "Save port" }).click();
  await expect(field(panel, "Port role")).toHaveCount(0);
  expect((await connections()).ports[0].claims ?? []).toEqual([]);

  await panel.getByRole("button", { name: "Connect cable", exact: true }).click();
  await panel.getByRole("searchbox", { name: "Search Cable item" }).fill("Bench");
  await choose(field(panel, "Cable item"), cable);
  expect(await offered(field(panel, "Connected endpoint"), "label")).toEqual([
    "Choose end",
    "A · USB Type-C",
    "B · USB Type-C",
    "C · 8P8C",
  ]);
  await choose(field(panel, "Connected endpoint"), a);
  await choose(field(panel, "Installed configuration"), { label: "Magnetic" });
  await panel.getByRole("button", { name: "Record connection" }).click();
  const connection = "Bench cable · A (USB Type-C) ↔ Dock · Rear (USB Type-C)";
  await expect(panel.getByText(connection)).toBeVisible();
  await expect(panel).not.toContainText(raw);
  await panel.getByRole("button", { name: "Disconnect", exact: true }).click();
  await expect(panel.getByText(/^Disconnected/)).toBeVisible();
  await expect(panel.getByText(connection)).toBeVisible();
});
