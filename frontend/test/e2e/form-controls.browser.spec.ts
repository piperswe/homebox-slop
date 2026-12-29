import type { APIRequestContext, ElementHandle, Locator, Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { choose, offered, openList } from "./form-controls";
import { setupGarage } from "./garage-fixture";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test.setTimeout(90_000);

const field = (root: Page | Locator, name: string) => root.getByRole("combobox", { name, exact: true });
const text = (root: Page | Locator, name: string) => root.getByRole("textbox", { name, exact: true });
const button = (root: Page | Locator, name: string) => root.getByRole("button", { name, exact: true });

async function garage(page: Page, request: APIRequestContext) {
  const { session, headers } = await setupGarage(request);
  await setSessionCookies(page, session);
  const call = async (method: "get" | "post" | "put", url: string, data?: object) => {
    const response = await request[method](`/api/v1${url}`, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const item = async (name: string): Promise<string> => (await call("post", "/entities", { name, quantity: 1 })).id;
  const vehicle = async (name: string) => {
    const id = await item(name);
    await call("put", `/entities/${id}/vehicle`, { kind: "automobile", requestKey: "profile" });
    return id;
  };
  return { call, item, vehicle };
}

/** Saves and returns what the browser sent. */
async function submitted(page: Page, action: () => Promise<void>, url: RegExp) {
  const response = page.waitForResponse(r => url.test(new URL(r.url()).pathname) && r.request().method() !== "GET");
  await action();
  expect((await response).ok(), await (await response).text()).toBeTruthy();
  return (await response).request().postDataJSON();
}

test("a select works with the keyboard alone, before and after its first opening", async ({ page, request }) => {
  const { vehicle } = await garage(page, request);
  const id = await vehicle("Keyboard vehicle");
  await page.goto(`/item/${id}/edit?setup=vehicle`);
  const kind = field(page, "Vehicle type");
  await expect(kind).toHaveAttribute("data-value", "automobile");
  await kind.focus();

  // Typing on the closed control picks an option, as in a native select.
  await page.keyboard.type("bic");
  await expect(kind).toHaveAttribute("data-value", "bicycle");
  await expect(page.getByRole("listbox")).toHaveCount(0);

  await page.keyboard.press("Enter");
  const list = page.getByRole("listbox");
  await expect(list).toBeVisible();
  const current = list.getByRole("option", { selected: true });
  await expect(current).toHaveAttribute("data-value", "bicycle");
  await expect(current).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(current).not.toBeFocused();
  const previous = await page.evaluate(() => document.activeElement!.getAttribute("data-value"));
  expect(previous).not.toBe("bicycle");
  await page.keyboard.press("Enter");
  await expect(list).toHaveCount(0);
  await expect(kind).toBeFocused();
  await expect(kind).toHaveAttribute("data-value", previous!);

  // Escape closes the list and keeps the value.
  await page.keyboard.press("Space");
  await expect(current).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("Escape");
  await expect(list).toHaveCount(0);
  await expect(kind).toBeFocused();
  await expect(kind).toHaveAttribute("data-value", previous!);
  await expect(page).toHaveURL(/\/edit/);

  // What was typed before the list was opened does not count afterwards.
  await page.keyboard.type("b");
  await expect(kind).toHaveAttribute("data-value", "bicycle");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Escape");
  await expect(list).toHaveCount(0);
  await page.keyboard.type("m");
  await expect(kind).toHaveAttribute("data-value", "motorcycle");
});

test("a required select stops the form, says so and takes the focus", async ({ page, request }) => {
  const { item, vehicle, call } = await garage(page, request);
  const host = await vehicle("Compatible host");
  await call("post", `/entities/${host}/equipment-roles`, {
    name: "Front pads",
    component: "brake_pad",
    position: "front",
    requestKey: "role",
  });
  const part = await item("Brake pads");
  await call("put", `/entities/${part}/components`, {
    requestKey: "component",
    expectedRevision: 0,
    kind: "part",
    origin: "unknown",
    source: "",
    confidence: "unknown",
    priorUsage: [],
  });
  const writes: string[] = [];
  page.on("request", r => {
    if (r.method() !== "GET" && r.url().includes("/compatibility")) writes.push(r.url());
  });
  await page.goto(`/item/${part}?tab=equipment`);
  await page.getByText("Compatibility evidence", { exact: true }).click();
  await button(page, "Add compatibility evidence").click();
  const hostSelect = field(page, "Host item");
  await expect(hostSelect).toHaveAttribute("aria-required", "true");
  await button(page, "Save").click();
  await expect(hostSelect).toBeFocused();
  await expect(hostSelect).toHaveAttribute("aria-invalid", "true");
  const message = page.locator(`[id="${await hostSelect.getAttribute("aria-describedby")}"]`);
  await expect(message).toBeVisible();
  await expect(message).not.toBeEmpty();

  // Also when its section was closed before the form is submitted.
  const element = (await hostSelect.elementHandle())! as ElementHandle<HTMLButtonElement>;
  await element.evaluate(node => (node.closest("details")!.open = false));
  await expect(hostSelect).toBeHidden();
  await element.evaluate(node => node.form!.requestSubmit());
  await expect(message).toBeVisible();
  await expect(hostSelect).toBeFocused();
  expect(writes).toEqual([]);

  await choose(hostSelect, host);
  await expect(hostSelect).not.toHaveAttribute("aria-invalid");
  // The service forms ask with this selector whether they can be saved.
  expect(await element.evaluate(node => !!node.parentElement!.querySelector("select:invalid"))).toBe(false);
  await expect(message).toHaveCount(0);
  await choose(field(page, "Equipment position"), { label: "Front pads" });
  await choose(field(page, "Compatibility evidence"), "incompatible");
  await choose(field(page, "Source"), "published");
  await text(page, "Reference").fill("Catalogue 12");
  const sent = await submitted(page, () => button(page, "Save").click(), /\/compatibility/);
  expect(sent).toMatchObject({ hostId: host, state: "incompatible", source: "published" });
  await expect(page.getByText("Incompatible · Published evidence")).toBeVisible();
});

test("a list left open when its form is disabled changes nothing", async ({ page, request }) => {
  const { vehicle } = await garage(page, request);
  const id = await vehicle("Disabled vehicle");
  await page.goto(`/item/${id}/edit?setup=vehicle`);
  const kind = field(page, "Vehicle type");
  const element = (await kind.elementHandle())! as ElementHandle<HTMLElement>;
  const list = await openList(kind);
  await element.evaluate(node => node.closest("fieldset")!.setAttribute("disabled", ""));
  await list.getByRole("option", { name: "Bicycle", exact: true }).click();
  await expect(kind).toHaveAttribute("data-value", "automobile");
  await expect(kind).toBeDisabled();
  await kind.click({ force: true });
  await expect(page.getByRole("listbox")).toHaveCount(0);

  await element.evaluate(node => {
    node.closest("fieldset")!.removeAttribute("disabled");
    node.closest("form, section")!.setAttribute("inert", "");
    node.focus();
    node.dispatchEvent(new KeyboardEvent("keydown", { key: "b", bubbles: true }));
    node.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, pointerType: "mouse" }));
    node.click();
  });
  await expect(page.getByRole("listbox")).toHaveCount(0);
  expect(await element.getAttribute("data-value")).toBe("automobile");
});

test("vehicle capabilities save and come back", async ({ page, request }) => {
  const { vehicle, call } = await garage(page, request);
  const id = await vehicle("Capability vehicle");
  const before = (await call("get", `/entities/${id}/vehicle`)).profile.capabilities;
  await page.goto(`/item/${id}/edit?setup=vehicle`);
  await page.getByText("Vehicle configuration", { exact: true }).click();
  const next: Record<string, string> = {};
  for (const [label, key] of [
    ["Propulsion", "propulsion"],
    ["Battery", "battery"],
    ["Distance unit", "distanceUnit"],
  ] as const) {
    const values = await offered(field(page, label));
    next[key] = values.find(value => value !== before[key])!;
    await choose(field(page, label), next[key]);
  }
  const registration = page.getByRole("checkbox", { name: "Has registration", exact: true });
  await expect(registration).toBeChecked({ checked: before.registration });
  await registration.click();
  await button(page, "Save changes").click();
  await page.waitForURL(url => !url.pathname.endsWith("/edit"));
  expect((await call("get", `/entities/${id}/vehicle`)).profile.capabilities).toEqual({
    ...before,
    ...next,
    registration: !before.registration,
  });
  await page.goto(`/item/${id}/edit?setup=vehicle`);
  await page.getByText("Vehicle configuration", { exact: true }).click();
  await expect(field(page, "Propulsion")).toHaveAttribute("data-value", next.propulsion!);
  await expect(registration).toBeChecked({ checked: !before.registration });
});

test("component details save their choices, and an absent host stays absent", async ({ page, request }) => {
  const { item, vehicle, call } = await garage(page, request);
  const host = await vehicle("Original host");
  const part = await item("Alternator");
  await page.goto(`/item/${part}?tab=equipment`);
  await button(page, "Register this item as a component").click();
  await choose(field(page, "Component type"), "accessory");
  await choose(field(page, "Origin"), "factory");
  await choose(field(page, "Confidence"), "reported");
  await text(page, "Source").fill("Build sheet");
  await choose(field(page, "Original host"), host);
  await expect(field(page, "Kept for this item")).toHaveText("Choose…");
  await button(page, "Record prior usage").click();
  await text(page, "Meter name").fill("Engine hours");
  await choose(field(page, "Usage measure"), "duration");
  // The unit follows the measure, and can then be changed.
  await expect(field(page, "Unit")).toHaveAttribute("data-value", "h");
  await choose(field(page, "Unit"), "min");
  await text(page, "Prior usage").fill("90");
  await page.getByRole("checkbox", { name: "Prior usage is complete" }).click();
  const sent = await submitted(page, () => button(page, "Save").click(), /\/components$/);
  expect(sent).toMatchObject({
    kind: "accessory",
    origin: "factory",
    confidence: "reported",
    originalHostId: host,
    priorUsage: [{ measure: "Engine hours", dimension: "duration", unit: "min", value: "90", complete: true }],
  });
  expect(sent.designatedHostId ?? null).toBeNull();

  await page.reload();
  await button(page, "Edit component details").click();
  await expect(field(page, "Component type")).toHaveText("Accessory");
  await expect(field(page, "Original host")).toHaveText("Original host");
  await expect(field(page, "Unit")).toHaveAttribute("data-value", "min");
  await choose(field(page, "Original host"), { label: "Choose…" });
  const cleared = await submitted(page, () => button(page, "Save").click(), /\/components$/);
  expect(cleared.originalHostId ?? null).toBeNull();
  const [stored] = (await call("get", `/entities/${part}/components`)).components;
  expect(stored.originalHostId ?? null).toBeNull();
  expect(stored.origin).toBe("factory");
});

test("provenance claims save their four choices", async ({ page, request }) => {
  const { vehicle } = await garage(page, request);
  const id = await vehicle("Provenance vehicle");
  await page.goto(`/garage/${id}?tab=ownership`);
  const panel = page.locator("#garage-ownership");
  await button(panel, "Provenance and originality").click();
  await button(panel, "Record provenance").click();
  await text(panel, "Subject").fill("Engine block");
  await text(panel, "Source or testimony").fill("Casting number");
  await choose(field(panel, "Claim type"), "matching_numbers");
  await choose(field(panel, "Originality"), "period_correct");
  await choose(field(panel, "Confidence"), "uncertain");
  await choose(field(panel, "Date precision"), "year");
  await text(panel, "Year").fill("1965");
  await text(panel, "Claim or observation").fill("Matches the chassis");
  const sent = await submitted(page, () => button(panel, "Save").click(), /\/provenance$/);
  expect(sent).toMatchObject({
    kind: "matching_numbers",
    originality: "period_correct",
    confidence: "uncertain",
    precision: "year",
  });
  await page.reload();
  await button(panel, "Provenance and originality").click();
  await panel.getByRole("article").getByRole("button", { name: "Edit", exact: true }).click();
  await expect(field(panel, "Claim type")).toHaveAttribute("data-value", "matching_numbers");
  await expect(field(panel, "Originality")).toHaveAttribute("data-value", "period_correct");
  await expect(field(panel, "Confidence")).toHaveAttribute("data-value", "uncertain");
  await expect(field(panel, "Date precision")).toHaveAttribute("data-value", "year");
});

test("a list opens at its field on a phone, also after a link to another section", async ({ page, request }) => {
  const { item, call } = await garage(page, request);
  const id = await item("Linked tire");
  await call("put", `/entities/${id}/wheel-item`, { kind: "tire", requestKey: "tire" });
  await page.setViewportSize({ width: 390, height: 664 });
  await page.goto(`/item/${id}#garage-ownership`);
  const panel = page.locator("#garage-ownership");
  await button(panel, "Warranties").click();
  await button(panel, "Add warranty").click();
  await choose(field(panel, "Warranty type"), "tire");
  const usage = field(panel, "Usage evidence");
  const position = () => page.evaluate(() => Math.round(window.scrollY));

  // In the middle of the screen, and partly behind the bar at its lower edge.
  // Moved as by the keyboard: WebKit treats a page scrolled by hand differently.
  for (const fromBottom of [332, 40]) {
    await usage.evaluate((element, fromBottom) => {
      window.scrollBy({ top: element.getBoundingClientRect().bottom - innerHeight + fromBottom, behavior: "instant" });
      (element as HTMLElement).focus({ preventScroll: true });
    }, fromBottom);
    const before = await position();
    // Far enough from the linked section to notice a jump back to it.
    expect(await panel.evaluate(element => element.getBoundingClientRect().top)).toBeLessThan(-100);
    // The rest of the page is hidden from roles while the list is open, so keep the element.
    const control = (await usage.elementHandle())!;
    const fieldBox = () => control.evaluate(element => element.getBoundingClientRect().toJSON() as DOMRect);
    expect(Math.abs((await fieldBox()).bottom - (664 - fromBottom))).toBeLessThan(2);
    await page.keyboard.press("Enter");
    const list = page.getByRole("listbox");
    await expect(list.getByRole("option")).toHaveCount(3);
    // A style element is what makes WebKit scroll back to the linked section.
    await expect(list.locator("style")).toHaveCount(0);
    // The list touches its field, below or above it.
    await expect
      .poll(async () => {
        const [trigger, box] = [await fieldBox(), (await list.boundingBox())!];
        return Math.min(Math.abs(box.y - trigger.bottom), Math.abs(trigger.top - box.y - box.height));
      })
      .toBeLessThan(10);
    for (const option of await list.getByRole("option").all()) await expect(option).toBeInViewport({ ratio: 0.99 });
    await list.locator("[data-value=mounted]").click({ trial: true });
    expect(await position()).toBe(before);
    await page.keyboard.press("Escape");
    await expect(list).toHaveCount(0);
  }
  await choose(usage, "mounted");
  await expect(page).toHaveURL(/#garage-ownership$/);
});

test("a tire set saves its layout, covered positions and optional choices", async ({ page, request }) => {
  const { item, call } = await garage(page, request);
  const id = await item("Winter tires");
  await page.goto(`/item/${id}?tab=equipment&section=wheels`);
  await button(page, "Register wheel item").click();
  await choose(field(page, "Inventory kind"), "tire_set");
  await choose(field(page, "Wheel layout"), "four");
  for (const position of ["Front left", "Front right", "Rear left"])
    await page.getByRole("checkbox", { name: position, exact: true }).click();
  await page.getByRole("checkbox", { name: "Front right", exact: true }).click();
  await choose(field(page, "Construction"), "radial");
  // Set and cleared again: an empty choice is stored as nothing.
  await choose(field(page, "Direction markings"), "directional");
  await choose(field(page, "Direction markings"), "");
  const sent = await submitted(page, () => button(page, "Save").click(), /\/wheel-item$/);
  expect(sent).toMatchObject({ kind: "tire_set", layout: "four", construction: "radial" });
  expect([...sent.positions].sort()).toEqual(["front_left", "rear_left"]);
  expect(sent.direction ?? "").toBe("");
  const stored = await call("get", `/entities/${id}/wheel-item`);
  expect(stored.construction).toBe("radial");
  expect([...stored.positions].sort()).toEqual(["front_left", "rear_left"]);
  await page.reload();
  await button(page, "Edit specifications").click();
  await expect(field(page, "Construction")).toHaveAttribute("data-value", "radial");
  await expect(field(page, "Direction markings")).toHaveAttribute("data-value", "");
  await expect(page.getByRole("checkbox", { name: "Rear left", exact: true })).toBeChecked();
  await expect(page.getByRole("checkbox", { name: "Front right", exact: true })).not.toBeChecked();
  await expect(field(page, "Inventory kind")).toBeDisabled();
});

test("a linked restoration task can be unlinked again", async ({ page, request }) => {
  const { vehicle, call } = await garage(page, request);
  const id = await vehicle("Project vehicle");
  const issue = await call("post", `/entities/${id}/issues`, {
    title: "Rust at the sill",
    severity: "moderate",
    firstDate: "2026-01-02",
    symptoms: "",
    requestKey: "issue",
  });
  await page.goto(`/garage/${id}?tab=issues`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await button(panel, "Restoration").click();
  await button(panel, "New restoration project").click();
  await text(panel, "Project name").fill("Body work");
  await choose(field(panel, "Status"), "active");
  await submitted(page, () => button(panel, "Save").click(), /\/restoration-projects$/);
  await button(panel, "Add task").click();
  await text(panel, "Task name").fill("Weld the sill");
  await choose(field(panel, "Linked issue"), issue.id);
  await expect(field(panel, "Recorded service visit")).toHaveText("No linked record");
  // Completing a task also completes its progress.
  await choose(field(panel, "Status"), "completed");
  await expect(panel.getByLabel("Progress (%)")).toHaveValue("100");
  const linked = await submitted(page, () => button(panel, "Save").click(), /\/tasks/);
  expect(linked).toMatchObject({ issueId: issue.id, status: "completed", progress: 100 });
  expect(linked.visitId ?? null).toBeNull();
  await button(panel, "Edit task").click();
  await expect(field(panel, "Linked issue")).toHaveText("Rust at the sill");
  await choose(field(panel, "Linked issue"), { label: "No linked record" });
  const unlinked = await submitted(page, () => button(panel, "Save").click(), /\/tasks/);
  expect(unlinked.issueId ?? null).toBeNull();
});

test("a collection setting toggles with the keyboard and comes back", async ({ page, request }) => {
  const { call } = await garage(page, request);
  await page.goto("/collection/settings");
  const cables = page.getByRole("checkbox", { name: "Enable Cable Library for this collection" });
  const enabled = (await call("get", "/groups")).cablesEnabled;
  await expect(cables).toBeChecked({ checked: enabled });
  await cables.focus();
  await page.keyboard.press("Space");
  await expect(cables).toBeChecked({ checked: !enabled });
  await submitted(page, () => button(page, "Update Group").click(), /\/groups$/);
  expect((await call("get", "/groups")).cablesEnabled).toBe(!enabled);
  await page.reload();
  await expect(cables).toBeChecked({ checked: !enabled });
});

test("attachment details save a compatibility target and drop its empty choices", async ({ page, request }) => {
  const { item, call } = await garage(page, request);
  const id = await item("Router");
  const uploaded = await page.request.post(`/api/v1/entities/${id}/attachments`, {
    multipart: {
      name: "firmware.txt",
      type: "firmware",
      file: { name: "firmware.txt", mimeType: "text/plain", buffer: Buffer.from("firmware") },
    },
  });
  expect(uploaded.ok(), await uploaded.text()).toBeTruthy();
  await page.goto(`/item/${id}/edit`);
  await page
    .getByRole("listitem")
    .filter({ hasText: "firmware.txt" })
    .getByRole("button", { name: "Edit", exact: true })
    .click();
  const dialog = page.getByRole("dialog");
  await button(dialog, "Add compatibility target").click();
  const os = (await offered(field(dialog, "Operating system"))).filter(Boolean);
  await choose(field(dialog, "Operating system"), os[0]!);
  await button(dialog, "Update").click();
  await expect(dialog).toHaveCount(0);
  const [attachment] = (await call("get", `/entities/${id}`)).attachments;
  const { targets } = await call("get", `/entities/${id}/attachments/${attachment.id}/metadata`);
  expect(targets).toHaveLength(1);
  expect(targets[0].os).toBe(os[0]);
  expect(targets[0].platform ?? "").toBe("");
});
