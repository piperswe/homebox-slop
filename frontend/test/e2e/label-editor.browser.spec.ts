import type { Page } from "@playwright/test";
import { expect, test } from "../playwright";

const EMAIL = "demo@example.com";
const PASSWORD = process.env.E2E_PASSWORD || "demodemo";

async function login(page: Page) {
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", EMAIL);
  await page.fill("input[type='password']", PASSWORD);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
}

async function apiToken(page: Page): Promise<string> {
  const res = await page.request.post("/api/v1/users/login", {
    data: { username: EMAIL, password: PASSWORD, stayLoggedIn: false },
  });
  expect(res.ok()).toBeTruthy();
  const { token } = (await res.json()) as { token: string };
  return token.startsWith("Bearer") ? token : `Bearer ${token}`;
}

async function createTemplate(
  page: Page,
  token: string,
  canvasData: Record<string, unknown> = { version: "6.0.0", objects: [] },
  dimensions = { width: 62, height: 29 }
): Promise<string> {
  const res = await page.request.post("/api/v1/label-templates", {
    headers: { Authorization: token },
    data: {
      name: `e2e tool rail ${Date.now()}`,
      description: "",
      ...dimensions,
      dpi: 300,
      isShared: false,
      outputFormat: "png",
      preset: "brother_dk1209",
      canvasData,
    },
  });
  expect(res.ok()).toBeTruthy();
  const { id } = (await res.json()) as { id: string };
  return id;
}

/**
 * Opens a tool-rail menu and checks that it is actually placed next to the button.
 * A menu that exists but was never positioned sits above the viewport, so a plain
 * visibility check is not enough.
 */
async function expectMenuOpens(page: Page, buttonName: string) {
  const button = page.getByRole("button", { name: buttonName, exact: true });
  await button.hover();
  await button.click();
  const menu = page.locator("[role='menu'][data-state='open']");
  await expect(menu).toBeVisible();
  const box = await menu.boundingBox();
  const viewport = page.viewportSize()!;
  expect(box).not.toBeNull();
  expect(box!.x).toBeGreaterThanOrEqual(0);
  expect(box!.y).toBeGreaterThanOrEqual(0);
  expect(box!.x + box!.width).toBeLessThanOrEqual(viewport.width);
  expect(box!.y + box!.height).toBeLessThanOrEqual(viewport.height);
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
}

test.describe("label template editor", () => {
  let token: string;
  let templateId: string;

  test.beforeEach(async ({ page }) => {
    await login(page);
    token = await apiToken(page);
    templateId = await createTemplate(page, token);
    await page.goto(`/label-templates/${templateId}/edit`);
    await expect(page.getByRole("toolbar")).toBeVisible();
  });

  test.afterEach(async ({ page }) => {
    if (templateId) {
      await page.request.delete(`/api/v1/label-templates/${templateId}`, { headers: { Authorization: token } });
    }
  });

  test("ruler labels fit both axes and toggling rulers preserves the canvas", async ({ page }) => {
    const rulers = page.locator("[data-ruler-axis]");
    await expect(rulers).toHaveCount(2);
    const canvas = await page.locator("canvas.lower-canvas").elementHandle();
    expect(canvas).not.toBeNull();
    const boxes = await rulers.evaluateAll(axes =>
      axes.map(axis => {
        const viewport = axis.getBoundingClientRect();
        return Array.from(axis.querySelectorAll("text"), label => {
          const glyph = label.getBoundingClientRect();
          return (
            glyph.left >= viewport.left - 0.5 &&
            glyph.right <= viewport.right + 0.5 &&
            glyph.top >= viewport.top - 0.5 &&
            glyph.bottom <= viewport.bottom + 0.5
          );
        });
      })
    );
    for (const axis of boxes) {
      expect(axis.length).toBeGreaterThan(1);
      expect(axis.every(Boolean)).toBe(true);
    }

    await page.getByRole("button", { name: "100%", exact: true }).click();
    const zoomOut = page.getByRole("button", { name: "Zoom out", exact: true });
    for (let step = 0; step < 20 && (await zoomOut.isEnabled()); step++) await zoomOut.click();
    await expect(zoomOut).toBeDisabled();
    for (const axis of await rulers.all()) {
      const positions = await axis
        .locator("text")
        .evaluateAll(labels => labels.map(label => label.getBoundingClientRect().toJSON()));
      expect(positions.length).toBeGreaterThan(0);
      for (let index = 1; index < positions.length; index++) {
        const previous = positions[index - 1];
        const next = positions[index];
        expect(previous.right <= next.left || previous.bottom <= next.top).toBe(true);
      }
    }

    const rulerToggle = page.getByRole("checkbox", { name: "Rulers", exact: true });
    await rulerToggle.uncheck();
    await expect(rulers).toHaveCount(0);
    await rulerToggle.check();
    await expect(rulers).toHaveCount(2);
    expect(await canvas!.evaluate(element => element === document.querySelector("canvas.lower-canvas"))).toBe(true);
  });

  test("ruler labels fit short and tall template bounds", async ({ page }) => {
    const tall = await createTemplate(page, token, {}, { width: 8, height: 1000 });
    try {
      await page.goto(`/label-templates/${tall}/edit`);
      await page
        .getByRole("group", { name: "Units", exact: true })
        .getByRole("button", { name: "mm", exact: true })
        .click();
      await page.getByRole("button", { name: "100%", exact: true }).click();
      const vertical = page.locator('[data-ruler-axis="vertical"]');
      const last = vertical.locator("text").filter({ hasText: /^1000$/ });
      await expect(last).toHaveCount(1);
      expect(
        await last.evaluate(label => {
          const axis = label.closest("svg")!.getBoundingClientRect();
          const glyph = label.getBoundingClientRect();
          return glyph.right <= axis.right && glyph.bottom <= axis.bottom;
        })
      ).toBe(true);

      const zoomOut = page.getByRole("button", { name: "Zoom out", exact: true });
      for (let step = 0; step < 20 && (await zoomOut.isEnabled()); step++) await zoomOut.click();
      await expect(zoomOut).toBeDisabled();
      const horizontal = page.locator('[data-ruler-axis="horizontal"]');
      const zero = horizontal.locator("text").filter({ hasText: /^0$/ });
      await expect(zero).toHaveCount(1);
      expect(
        await zero.evaluate(
          label => label.getBoundingClientRect().right <= label.closest("svg")!.getBoundingClientRect().right
        )
      ).toBe(true);
    } finally {
      await page.request.delete(`/api/v1/label-templates/${tall}`, { headers: { Authorization: token } });
    }
  });

  test("a truly blank template keeps the first edit undoable and ignores control-focused Delete", async ({ page }) => {
    const blank = await createTemplate(page, token, {});
    try {
      await page.goto(`/label-templates/${blank}/edit`);
      await page.getByRole("button", { name: "Add Text", exact: true }).click();
      const undo = page.getByRole("button", { name: "Undo", exact: true });
      await expect(undo).toBeEnabled();
      await page.getByRole("tab", { name: /Layers/ }).click();
      const layers = page.getByRole("complementary", { name: "Inspector" }).getByRole("listitem");
      await expect(layers).toHaveCount(1);
      await page.getByRole("tab", { name: /Layers/ }).press("Delete");
      await expect(layers).toHaveCount(1);
      await undo.click();
      await expect(layers).toHaveCount(0);
      await expect(undo).toBeDisabled();
      await page.getByRole("button", { name: "Redo", exact: true }).click();
      await expect(layers).toHaveCount(1);
    } finally {
      await page.request.delete(`/api/v1/label-templates/${blank}`, { headers: { Authorization: token } });
    }
  });

  test("changing the template route replaces the canvas and its undo history", async ({ page }) => {
    const second = await createTemplate(page, token, {});
    try {
      await page.getByRole("button", { name: "Add Text", exact: true }).click();
      await expect(page.getByRole("button", { name: "Undo", exact: true })).toBeEnabled();
      // Exercise the app's actual client-side router, without a document reload.
      await page.evaluate(async id => {
        const root = document.getElementById("__nuxt") as HTMLElement & {
          __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<unknown> } } } };
        };
        await root.__vue_app__.config.globalProperties.$router.push(`/label-templates/${id}/edit`);
      }, second);
      await expect(page).toHaveURL(`/label-templates/${second}/edit`);
      await page.getByRole("tab", { name: /Layers/ }).click();
      await expect(page.getByRole("complementary", { name: "Inspector" }).getByRole("listitem")).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Undo", exact: true })).toBeDisabled();
    } finally {
      await page.request.delete(`/api/v1/label-templates/${second}`, { headers: { Authorization: token } });
    }
  });

  test("a newly selected continuous roll gets its own default height", async ({ page }) => {
    await page.getByRole("button", { name: "mm", exact: true }).click();
    await page.getByRole("tab", { name: "Label", exact: true }).click();
    await page.getByRole("combobox", { name: "Label Size" }).click();
    await page.getByRole("option", { name: /DK-2211/ }).click();
    await expect(page.locator("#ls-height")).toHaveValue("15.2");
    const saved = page.waitForResponse(
      response => response.url().endsWith(`/label-templates/${templateId}`) && response.request().method() === "PUT"
    );
    await page.getByRole("button", { name: "Save", exact: true }).click();
    expect((await saved).ok()).toBeTruthy();
    const fetched = await page.request.get(`/api/v1/label-templates/${templateId}`, {
      headers: { Authorization: token },
    });
    expect((await fetched.json()).height).toBe(15.24);
  });

  test("tool rail menus open next to their buttons", async ({ page }) => {
    await expectMenuOpens(page, "Add Barcode");
    await expectMenuOpens(page, "Add Shape");

    // Align is only enabled with a selection; adding a text element selects it.
    await page.getByRole("button", { name: "Add Text", exact: true }).click();
    await expect(page.getByRole("button", { name: "Align", exact: true })).toBeEnabled();
    await expectMenuOpens(page, "Align");
  });

  test("a barcode can be added from the tool rail", async ({ page }) => {
    await page.getByRole("button", { name: "Add Barcode", exact: true }).click();
    await page.getByRole("menuitem", { name: /QR Code/ }).hover();
    await page.getByRole("menuitem", { name: "Item URL" }).click();
    await page.getByRole("tab", { name: /Layers/ }).click();
    const layers = page.getByRole("complementary", { name: "Inspector" }).getByRole("listitem");
    await expect(layers).toHaveCount(1);
    await expect(layers.first()).toContainText(/QR/i);
  });
});
