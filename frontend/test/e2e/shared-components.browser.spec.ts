import { randomUUID } from "node:crypto";
import type { Locator, Page } from "@playwright/test";
import { themes } from "../../lib/data/themes";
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

async function createLocations(page: Page, names: string[]) {
  const headers = { Authorization: token };
  const types = await (await page.request.get("/api/v1/entity-types", { headers })).json();
  const entityTypeId = (types.items ?? types).find((type: { isLocation: boolean }) => type.isLocation).id;
  const ids: string[] = [];
  for (const name of names) {
    const created = await page.request.post("/api/v1/entities", {
      headers,
      data: { name, quantity: 1, entityTypeId, parentId: ids.at(-1) },
    });
    expect(created.ok()).toBeTruthy();
    ids.push((await created.json()).id);
  }
  return ids;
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
  const field = page.getByPlaceholder("Holiday Box");
  const tags = page.getByPlaceholder("Select Tags");
  const picker = page.getByRole("combobox").filter({ hasText: "Select a Location" });
  await expect(picker).toBeVisible();
  for (const { value: theme } of themes) {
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
  await page.goto("/profile");
  const control = page.getByRole("switch", { name: "Hide the line when it is blank" });
  await expect(control).toBeVisible();
  const thumb = control.locator("span");
  if ((await control.getAttribute("aria-checked")) === "true") await control.click();

  await setTheme(page, "homebox");
  const offset = async () => (await thumb.boundingBox())!.x - (await control.boundingBox())!.x;
  const off = { offset: await offset(), width: (await thumb.boundingBox())!.width };
  for (const { value: theme } of themes) {
    await setTheme(page, theme);
    expect.soft(await contrastOf(control, "border"), `${theme} off outline`).toBeGreaterThanOrEqual(3);
    expect.soft(await contrastOf(control, "fill"), `${theme} off track is hollow`).toBeLessThan(1.5);
    expect.soft(await contrastOf(thumb, "fill"), `${theme} off thumb`).toBeGreaterThanOrEqual(3);
  }

  await control.click();
  await expect(control).toHaveAttribute("aria-checked", "true");
  expect(await offset()).toBeGreaterThan(off.offset + 10);
  expect((await thumb.boundingBox())!.width).toBeGreaterThan(off.width);
  for (const { value: theme } of themes) {
    await setTheme(page, theme);
    expect.soft(await contrastOf(control, "border"), `${theme} on outline`).toBeGreaterThanOrEqual(3);
    expect.soft(await contrastOf(thumb, "fill"), `${theme} on thumb`).toBeGreaterThanOrEqual(3);
  }
});

test("helper text on a highlighted row, and a surface nested in it, stay readable", async ({ page }) => {
  const parent = `Highlight parent ${randomUUID()}`;
  const [parentId] = await createLocations(page, [parent, "Highlight child"]);
  try {
    await page.goto("/quick-add");
    await page.getByRole("combobox").filter({ hasText: "Select a Location" }).click();
    await page.getByPlaceholder("Search Locations").fill("Highlight child");
    const option = page.getByRole("option").filter({ hasText: parent }).filter({ hasText: "Highlight child" });
    await option.hover();
    await expect(option).toHaveAttribute("data-highlighted", "");
    const path = option.locator(".text-muted-foreground");
    for (const { value: theme } of themes) {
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
    for (const { value: theme } of themes) {
      await setTheme(page, theme);
      expect
        .soft(await contrastOf(command.locator("kbd span").first()), `${theme} shortcut`)
        .toBeGreaterThanOrEqual(4.5);
    }
  } finally {
    await page.request.delete(`/api/v1/entities/${parentId}`, { headers: { Authorization: token } });
  }
});

test("deleting a location names the action and styles it as destructive", async ({ page }) => {
  const [id] = await createLocations(page, [`Confirm fixture ${randomUUID()}`]);
  await page.goto(`/location/${id}`);
  const trigger = page.getByRole("button", { name: "Delete", exact: true });
  // Safari does not focus a clicked button, so open by keyboard to check where focus returns.
  await trigger.press("Enter");
  const dialog = page.getByRole("alertdialog", { name: "Delete location" });
  await expect(dialog).toContainText("delete this location and all of its items");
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
});

test("the demo wipe error has one button, and later confirmations keep their own style", async ({ page }) => {
  const status = await (await page.request.get("/api/v1/status")).json();
  await page.route("**/api/v1/status", route => route.fulfill({ json: { ...status, demo: true } }));
  let wipes = 0;
  page.on("request", request => {
    if (request.url().endsWith("/actions/wipe-inventory")) wipes++;
  });
  await page.goto("/collection/tools");
  const wipe = page.getByRole("button", { name: "Wipe Inventory", exact: true });
  const alert = page.getByRole("alertdialog", { name: "Cannot wipe in demo mode" });
  const ok = alert.getByRole("button", { name: "OK", exact: true });

  for (const close of ["button", "Escape"]) {
    await wipe.press("Enter");
    await expect(alert).toContainText("cannot be wiped whilst Homebox is in demo mode");
    await expect(alert.getByRole("button")).toHaveCount(1);
    await expect(ok).toBeFocused();
    if (close === "button") await ok.click();
    else await page.keyboard.press("Escape");
    await expect(alert).toBeHidden();
    await expect(wipe).toBeFocused();
  }
  expect(wipes).toBe(0);

  await page.getByRole("button", { name: "Ensure Asset IDs", exact: true }).click();
  const harmless = page.getByRole("alertdialog", { name: "Ensure Asset IDs" });
  await expect(harmless.getByRole("button", { name: "Cancel", exact: true })).toBeFocused();
  await expect(harmless.getByRole("button", { name: "Ensure Asset IDs", exact: true })).toHaveClass(/\bbg-primary\b/);
  await harmless.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(harmless).toBeHidden();
});
