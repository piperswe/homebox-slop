import { randomUUID } from "node:crypto";
import type { Locator, Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

let token = "";

test.beforeEach(async ({ page }) => {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBeTruthy();
  const session = await response.json();
  token = session.token;
  await setSessionCookies(page, session);
});

async function locationType(page: Page): Promise<string> {
  const types = await (await page.request.get("/api/v1/entity-types", { headers: { Authorization: token } })).json();
  return (types.items ?? types).find((type: { isLocation: boolean }) => type.isLocation).id;
}

async function createLocations(page: Page, names: string[]) {
  const headers = { Authorization: token };
  const entityTypeId = await locationType(page);
  const ids: string[] = [];
  for (const name of names) {
    const created = await page.request.post("/api/v1/entities", {
      headers,
      data: { name, quantity: 1, entityTypeId, parentId: ids.at(-1) },
    });
    if (!created.ok()) await deleteEntities(page, ids);
    expect(created.ok()).toBeTruthy();
    ids.push((await created.json()).id);
  }
  return ids;
}

/** Deletes children first: deleting a location keeps what is inside it. */
async function deleteEntities(page: Page, ids: string[]) {
  for (const id of ids.toReversed()) {
    await page.request.delete(`/api/v1/entities/${id}`, { headers: { Authorization: token } });
  }
}

/** Every theme in the app's stylesheet. CI runs these specs without the frontend sources. */
async function themesIn(page: Page) {
  const themes = await page.evaluate(() => {
    const rules = [...document.styleSheets].flatMap(sheet => [...sheet.cssRules]);
    const selectors = rules.map(rule => (rule instanceof CSSStyleRule ? rule.selectorText : ""));
    return ["homebox", ...new Set(selectors.flatMap(text => /^\.theme-(\w+)$/.exec(text)?.[1] ?? []))];
  });
  expect(themes.length).toBeGreaterThan(20);
  return themes;
}

async function setTheme(page: Page, theme: string) {
  await page.evaluate(name => {
    if (!document.getElementById("no-transitions")) {
      const style = Object.assign(document.createElement("style"), { id: "no-transitions" });
      style.textContent = "*, *::before, *::after { transition: none !important; }";
      document.head.append(style);
    }
    const root = document.documentElement;
    root.classList.remove(...[...root.classList].filter(value => value.startsWith("theme-")));
    root.classList.add(`theme-${name}`);
  }, theme);
}

/** Contrast of an element's text, placeholder or fill against what is painted behind it. */
function contrastOf(target: Locator, part: "text" | "placeholder" | "border" | "fill" = "text") {
  return target.evaluate((element, part) => {
    type Color = [number, number, number, number];
    const parse = (value: string) => {
      const [r, g, b, a = 1] = value.match(/[\d.]+/g)!.map(Number) as number[];
      return [r, g, b, a] as Color;
    };
    const over = (top: Color, base: Color) =>
      [0, 1, 2].map(i => top[i]! * top[3] + base[i]! * (1 - top[3])).concat(1) as Color;
    const behind = (start: Element | null) => {
      const layers: Color[] = [];
      for (let node = start; node; node = node.parentElement) {
        layers.push(parse(getComputedStyle(node).backgroundColor));
        if (layers.at(-1)![3] === 1) break;
      }
      return layers.reduceRight((base, layer) => over(layer, base), [255, 255, 255, 1] as Color);
    };
    const luminance = (color: Color) => {
      const [r, g, b] = color.slice(0, 3).map(channel => {
        const value = channel / 255;
        return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
      }) as [number, number, number];
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const style = getComputedStyle(element, part === "placeholder" ? "::placeholder" : undefined);
    const outside = behind(element.parentElement);
    const inside = behind(element);
    const [color, base] =
      part === "fill"
        ? [inside, outside]
        : part === "border"
          ? [over(parse(style.borderTopColor), inside), outside]
          : [over(parse(style.color), inside), inside];
    const [light, dark] = [luminance(color), luminance(base)].sort((a, b) => b - a) as [number, number];
    return (light + 0.05) / (dark + 0.05);
  }, part);
}

test("placeholders are readable and do not look like entered text in any theme", async ({ page }) => {
  await page.goto("/quick-add");
  const field = page.getByPlaceholder("Holiday box");
  const tags = page.getByPlaceholder("Select tags");
  const picker = page.getByRole("combobox").filter({ hasText: "Select a location" });
  await expect(picker).toBeVisible();
  for (const theme of await themesIn(page)) {
    await setTheme(page, theme);
    const typed = await contrastOf(field);
    for (const [name, contrast] of [
      ["input", await contrastOf(field, "placeholder")],
      ["tag field", await contrastOf(tags, "placeholder")],
      ["location picker", await contrastOf(picker)],
    ] as const) {
      expect.soft(contrast, `${theme} ${name}`).toBeGreaterThanOrEqual(4.5);
      expect.soft(typed / contrast, `${theme} ${name} against typed text`).toBeGreaterThanOrEqual(1.3);
    }
  }
});

test("a switch looks off when it is off and on when it is on in every theme", async ({ page }) => {
  // The preference is saved to the shared demo account, so keep the change in this page.
  await page.route("**/api/v1/users/self/settings", route =>
    route.request().method() === "GET"
      ? route.fallback()
      : route.fulfill({ json: { item: route.request().postDataJSON() } })
  );
  await page.goto("/profile");
  const control = page.getByRole("switch", { name: "Hide the line when it is blank" });
  await expect(control).toBeVisible();
  const thumb = control.locator("span");
  if ((await control.getAttribute("aria-checked")) === "true") await control.click();

  await setTheme(page, "homebox");
  const offset = async () => (await thumb.boundingBox())!.x - (await control.boundingBox())!.x;
  const off = { offset: await offset(), width: (await thumb.boundingBox())!.width };
  for (const theme of await themesIn(page)) {
    await setTheme(page, theme);
    expect.soft(await contrastOf(control, "border"), `${theme} off outline`).toBeGreaterThanOrEqual(3);
    expect.soft(await contrastOf(control, "fill"), `${theme} off track is hollow`).toBeLessThan(1.5);
    expect.soft(await contrastOf(thumb, "fill"), `${theme} off thumb`).toBeGreaterThanOrEqual(3);
  }

  await control.click();
  await expect(control).toHaveAttribute("aria-checked", "true");
  expect(await offset()).toBeGreaterThan(off.offset + 10);
  expect((await thumb.boundingBox())!.width).toBeGreaterThan(off.width);
  for (const theme of await themesIn(page)) {
    await setTheme(page, theme);
    expect.soft(await contrastOf(control, "border"), `${theme} on outline`).toBeGreaterThanOrEqual(3);
    expect.soft(await contrastOf(thumb, "fill"), `${theme} on thumb`).toBeGreaterThanOrEqual(3);
  }
});

test("helper text on a highlighted row, and a surface nested in it, stay readable", async ({ page }) => {
  const parent = `Highlight parent ${randomUUID()}`;
  const ids = await createLocations(page, [parent, "Highlight child"]);
  try {
    await page.goto("/quick-add");
    await page.getByRole("combobox").filter({ hasText: "Select a location" }).click();
    await page.getByPlaceholder("Search locations").fill("Highlight child");
    const option = page.getByRole("option").filter({ hasText: parent }).filter({ hasText: "Highlight child" });
    await option.hover();
    await expect(option).toHaveAttribute("data-highlighted", "");
    const path = option.locator(".text-muted-foreground");
    for (const theme of await themesIn(page)) {
      await setTheme(page, theme);
      expect.soft(await contrastOf(path), `${theme} location path`).toBeGreaterThanOrEqual(4.5);
    }

    await page.goto("/home");
    const command = page
      .getByRole("option")
      .filter({ has: page.locator("kbd") })
      .first();
    await expect(async () => {
      await page.keyboard.press("Control+Backquote");
      await expect(command).toBeVisible({ timeout: 1000 });
    }).toPass();
    await command.hover();
    await expect(command).toHaveAttribute("data-highlighted", "");
    for (const theme of await themesIn(page)) {
      await setTheme(page, theme);
      expect
        .soft(await contrastOf(command.locator("kbd span").first()), `${theme} shortcut`)
        .toBeGreaterThanOrEqual(4.5);
    }
  } finally {
    await deleteEntities(page, ids);
  }
});

test("deleting a location names the action, says what is kept, and keeps it", async ({ page }) => {
  const [id, childId] = await createLocations(page, [`Confirm fixture ${randomUUID()}`, "Kept child"]);
  try {
    await page.goto(`/location/${id}`);
    const trigger = page.getByRole("button", { name: "Delete", exact: true });
    // Safari does not focus a clicked button, so open by keyboard to check where focus returns.
    await trigger.press("Enter");
    const dialog = page.getByRole("alertdialog", { name: "Delete location" });
    await expect(dialog).toContainText("Items and locations inside it are kept");
    await expect(dialog.getByRole("button", { name: "Cancel", exact: true })).toBeFocused();
    await expect(dialog.getByRole("button", { name: "Confirm" })).toHaveCount(0);
    const action = dialog.getByRole("button", { name: "Delete location", exact: true });
    await expect(action).toHaveClass(/\bbg-destructive\b/);
    await expect(action).not.toHaveClass(/\bbg-primary\b/);

    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    await trigger.click();
    await action.click();
    await expect(page).toHaveURL(/\/locations$/);
    const headers = { Authorization: token };
    expect((await page.request.get(`/api/v1/entities/${id}`, { headers })).status()).toBe(404);
    const child = await page.request.get(`/api/v1/entities/${childId}`, { headers });
    expect(child.status()).toBe(200);
    expect((await child.json()).parent ?? null).toBeNull();
  } finally {
    await deleteEntities(page, [id!, childId!]);
  }
});

test("deleting from an outdated link names what the entry is now", async ({ page }) => {
  const ids = await createLocations(page, [`Converted ${randomUUID()}`]);
  try {
    const data = { name: `Converted ${randomUUID()}`, quantity: 1 };
    const headers = { Authorization: token };
    const created = await page.request.post("/api/v1/entities", { headers, data });
    expect(created.ok()).toBeTruthy();
    const { id } = await created.json();
    ids.push(id);
    const priced = await page.request.put(`/api/v1/entities/${id}`, {
      headers,
      data: { ...data, id, purchasePrice: 5 },
    });
    expect(priced.ok()).toBeTruthy();
    const [locationId, itemId] = ids;
    for (const [path, title, message, value] of [
      [`/item/${locationId}`, "Delete location", "Items and locations inside it are kept", null],
      [`/location/${itemId}`, "Delete item", "delete this item", "Value, including sub-items:"],
    ] as const) {
      await page.goto(path);
      if (value) await expect(page.getByText(value)).toBeVisible();
      const remove = page.getByRole("main").getByRole("button", { name: "Delete", exact: true });
      const more = page.getByRole("main").getByRole("button", { name: "More actions", exact: true });
      await expect(remove.or(more).first()).toBeVisible();
      if (await remove.isVisible()) await remove.click();
      else {
        await more.click();
        await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
      }
      const dialog = page.getByRole("alertdialog", { name: title, exact: true });
      await expect(dialog).toContainText(message);
      await expect(dialog.getByRole("button", { name: title, exact: true })).toHaveClass(/\bbg-destructive\b/);
      await page.keyboard.press("Escape");
      await expect(dialog).toBeHidden();
    }
  } finally {
    await deleteEntities(page, ids);
  }
});

test("a confirmation that follows another straight away starts on Cancel", async ({ page }) => {
  const name = `Queued confirm ${randomUUID()}`;
  const ids = await createLocations(page, [name]);
  let previews = 0;
  let deletes = 0;
  // The connections change after the first answer, so the app asks again while the first dialog is closing.
  await page.route("**/api/v1/entities/*/deletion-preview*", route =>
    route.fulfill({
      json: { garageDocumentOwners: [], cables: { connections: ["Dock"], confirmation: `state ${++previews}` } },
    })
  );
  page.on("request", request => {
    if (request.method() === "DELETE") deletes++;
  });
  try {
    // A search leaves locations out unless their type is chosen.
    await page.goto(`/search?q=${encodeURIComponent(name)}&entityTypeIds=${await locationType(page)}`);
    await page.getByRole("button", { name: "Card", exact: true }).click();
    await page.getByRole("checkbox", { name: "Select card" }).click();
    await page.getByRole("region", { name: "Selected items" }).getByRole("button", { name: "Delete" }).click();
    const dialog = page.getByRole("alertdialog", { name: "Delete location" });
    await expect(dialog.getByRole("button", { name: "Cancel", exact: true })).toBeFocused();
    await dialog.getByRole("button", { name: "Delete location", exact: true }).press("Enter");

    await expect(dialog).toHaveText(/^Delete location(?!.*entry).*Dock/);
    await expect(dialog.getByRole("button", { name: "Cancel", exact: true })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(dialog).toBeHidden();
    expect(previews).toBe(2);
    expect(deletes).toBe(0);
  } finally {
    await deleteEntities(page, ids);
  }
});

test("a long action label wraps inside the dialog on a narrow screen", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto("/collection/tools");
  await page.getByRole("button", { name: "Prepare items", exact: true }).click();
  const dialog = page.getByRole("alertdialog", { name: "Prepare items" });
  const action = dialog.getByRole("button").last();
  await action.evaluate(button => (button.textContent = "Sicherstellung der Import-Referenzen für alle Artikel"));
  const [inner, outer] = [(await action.boundingBox())!, (await dialog.boundingBox())!];
  expect(inner.x).toBeGreaterThanOrEqual(outer.x);
  expect(inner.x + inner.width).toBeLessThanOrEqual(outer.x + outer.width);
  expect(await action.evaluate(button => button.scrollWidth <= button.clientWidth)).toBe(true);
  expect(await dialog.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true);
});

test("the demo wipe error has one button, and later confirmations keep their own style", async ({ page }) => {
  const status = await (await page.request.get("/api/v1/status")).json();
  const answered = Promise.withResolvers<void>();
  await page.route("**/api/v1/status", async route => {
    await answered.promise;
    await route.fulfill({ json: { ...status, demo: true } });
  });
  let wipes = 0;
  page.on("request", request => {
    if (request.url().endsWith("/actions/wipe-inventory")) wipes++;
  });
  await page.goto("/collection/tools");
  const wipe = page.getByRole("button", { name: "Wipe inventory", exact: true });
  const alert = page.getByRole("alertdialog", { name: "Cannot wipe in demo mode" });
  const ok = alert.getByRole("button", { name: "OK", exact: true });

  // Nothing can be wiped before the server has said whether this is a demo.
  await expect(wipe).toBeDisabled();
  answered.resolve();
  await expect(wipe).toBeEnabled();
  for (const close of ["button", "Escape"]) {
    await wipe.press("Enter");
    await expect(alert).toContainText("cannot be wiped in the demo");
    await expect(alert.getByRole("button")).toHaveCount(1);
    await expect(ok).toBeFocused();
    if (close === "button") await ok.click();
    else await page.keyboard.press("Escape");
    await expect(alert).toBeHidden();
    await expect(wipe).toBeFocused();
  }
  expect(wipes).toBe(0);

  // Ask for a confirmation while the alert is still closing.
  await wipe.press("Enter");
  await expect(ok).toBeFocused();
  const ensure = await page.getByRole("button", { name: "Fill in asset IDs", includeHidden: true }).elementHandle();
  await ok.evaluate((button, next) => {
    (button as HTMLElement).click();
    (next as HTMLElement).click();
  }, ensure);
  const harmless = page.getByRole("alertdialog", { name: "Fill in missing asset IDs" });
  await expect(harmless.getByRole("button", { name: "Cancel", exact: true })).toBeFocused();
  await expect(harmless.getByRole("button", { name: "Fill in missing asset IDs", exact: true })).toHaveClass(
    /\bbg-primary\b/
  );
  await harmless.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(harmless).toBeHidden();
});
