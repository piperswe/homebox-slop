import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test.beforeEach(async ({ page }) => {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBeTruthy();
  await setSessionCookies(page, await response.json());
});

test("cancelled password change never restores typed passwords", async ({ page }) => {
  await page.goto("/profile");
  const button = page.getByRole("button", { name: "Change Password", exact: true });
  await button.click();
  const dialog = page.getByRole("dialog");
  await dialog.locator("#current-password").fill("not-the-current-password");
  await dialog.locator("#new-password").fill("not-the-new-password");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await button.click();
  await expect(dialog.locator("#current-password")).toHaveValue("");
  await expect(dialog.locator("#new-password")).toHaveValue("");
});

test("cancelled template creation starts with empty defaults", async ({ page }) => {
  await page.goto("/templates");
  const create = page.getByRole("main").getByRole("button", { name: "Create", exact: true });
  await create.click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Template Name").fill("Discard me");
  await dialog.locator("#defaultInsured").click();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await create.click();
  await expect(dialog.getByLabel("Template Name")).toHaveValue("");
  await expect(dialog.locator("#defaultInsured")).toHaveAttribute("aria-checked", "false");
});

test("failed notifier creation retains the entered form for retry", async ({ page }) => {
  await page.route("**/api/v1/notifiers", async route => {
    if (route.request().method() === "POST") {
      await route.fulfill({ status: 400, json: { error: "Invalid URL" } });
    } else {
      await route.continue();
    }
  });
  await page.goto("/collection/notifiers");
  await page.getByRole("main").getByRole("button", { name: "Create", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Create Notifier" });
  await dialog.getByLabel("Name", { exact: true }).fill("Retry notifier");
  await dialog.getByLabel("URL", { exact: true }).fill("https://example.invalid/notifier");
  await dialog.getByRole("button", { name: "Submit", exact: true }).click();
  await expect(page.getByText("Failed to create notifier", { exact: false })).toBeVisible();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByLabel("Name", { exact: true })).toHaveValue("Retry notifier");
  await expect(dialog.getByLabel("URL", { exact: true })).toHaveValue("https://example.invalid/notifier");
});

test("cancelled tag creation starts empty", async ({ page }) => {
  await page.goto("/tags");
  await page.getByRole("heading", { name: "Tags", exact: true }).waitFor();
  const openTag = async () => {
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Tag" }).click();
  };
  await openTag();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Tag Name").fill("Discard tag");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await openTag();
  await expect(dialog.getByLabel("Tag Name")).toHaveValue("");
});

test("cancelled entity type creation starts empty", async ({ page }) => {
  await page.goto("/collection/entity-types");
  const create = page.getByRole("heading", { name: "Entity Types", exact: true }).locator("..").getByRole("button", {
    name: "Create",
    exact: true,
  });
  await create.click();
  const dialog = page.getByRole("dialog", { name: "Create Entity Type" });
  // The accessible name includes the live character count; role matching
  // normalizes the whitespace around the label's separate spans.
  const name = dialog.getByRole("textbox", { name: /^Name\b/ });
  await name.fill("Discard type");
  await expect(name).toHaveValue("Discard type");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await create.click();
  await expect(name).toHaveValue("");
});

test("reports a failed clipboard fallback without blaming HTTP on localhost", async ({ page }) => {
  const created = await page.request.post("/api/v1/entities", {
    data: { name: "Clipboard fixture", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  await page.addInitScript(() => {
    let attempts = 0;
    Object.defineProperty(navigator, "clipboard", {
      value: {
        async writeText() {
          if (++attempts > 1) throw new Error("Clipboard unavailable");
        },
      },
    });
    document.execCommand = () => false;
  });

  await page.goto("/item/" + id);
  const overview = page.getByRole("tabpanel").filter({
    has: page.getByRole("heading", { name: "Details", exact: true }),
  });
  const button = overview.getByRole("button", { name: "Copy to clipboard", exact: true }).first();
  await button.click();
  await expect(button.locator("[data-copied]")).toHaveAttribute("data-copied", "true");
  await button.click();
  const failure = page.getByRole("alertdialog");
  await expect(failure).toContainText("Failed to copy text to clipboard");
  await expect(failure).not.toContainText("HTTPS is required");
});
