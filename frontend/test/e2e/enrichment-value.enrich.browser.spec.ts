import type { Locator } from "@playwright/test";
import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";
import { setSessionCookies } from "./session";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test.use({ serviceWorkers: "block", colorScheme: "light" });

test("review limited evidence, preserve an approval and revalue a stale estimate", async ({ page, baseURL }) => {
  test.setTimeout(240000);
  page.setDefaultTimeout(20000);
  const owner = await configureEnrichment(page.request, { value: true });
  await setSessionCookies(page, owner);
  const headers = { Authorization: owner.token, Origin: baseURL! };
  async function create(name: string) {
    const created = await page.request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
    expect(created.ok(), await created.text()).toBeTruthy();
    return created.json();
  }
  async function capture(target: Locator, name: string) {
    const dir = process.env.ENRICH_VALUE_SCREENSHOTS;
    if (!dir) return;
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: name === "batch" ? 810 : 1540 });
      await page.evaluate(() => document.fonts.ready);
      await target.evaluate(el => el.scrollIntoView({ block: "center", behavior: "instant" }));
      await target.screenshot({ path: dir + "/" + name + "-" + width + ".png", animations: "disabled" });
    }
  }
  const lamp = await create("Fictum reading lamp");
  const stale = await create("Fictum desk lamp");
  const updated = await page.request.put("/api/v1/entities/" + stale.id, {
    headers,
    data: {
      id: stale.id,
      name: stale.name,
      quantity: 1,
      entityTypeId: stale.entityType.id,
      estimatedMarketValue: 25,
      estimatedMarketValueDate: "2020-01-01",
    },
  });
  expect(updated.ok(), await updated.text()).toBeTruthy();
  const batch = await page.request.post("/api/v1/enrichment/batches", {
    headers,
    data: { itemIds: [lamp.id], explicit: true, stages: ["value"] },
  });
  expect(batch.ok(), await batch.text()).toBeTruthy();
  await page.goto("/item/" + lamp.id + "#enrichment");
  const panel = page.getByTestId("enrichment-panel");
  const note = panel.getByRole("textbox", { name: /Reason for your decision/ });
  await expect(async () => {
    await page.reload();
    await expect(note).toBeVisible({ timeout: 5000 });
  }).toPass({ timeout: 60000 });
  const card = panel.locator("section").filter({ hasText: "No matching offers" });
  const apply = panel.getByRole("button", { name: "Apply", exact: true });
  await expect(apply).toBeDisabled();
  await expect(panel.getByRole("button", { name: "Skip", exact: true })).toBeDisabled();
  await capture(card, "question");
  await page.goto("/inbox");
  const row = page.getByRole("listitem").filter({ hasText: lamp.name });
  await expect(row).toContainText("38.5 USD");
  await capture(row, "inbox");
  await page.goto("/item/" + lamp.id + "#enrichment");
  await note.fill("I checked the shade and tested the switch.");
  await apply.click();
  const saved = panel.getByTestId("saved-value");
  await expect(saved).toBeVisible({ timeout: 20000 });
  await saved.locator("summary").click();
  await expect(saved).toContainText("I checked the shade");
  await expect(panel.getByRole("button", { name: "Undo run" })).toBeVisible({ timeout: 30000 });
  await capture(panel, "item-panel");
  await page.goto("/item/" + lamp.id + "#market-value-details");
  await capture(page.locator("#market-value-details"), "item-detail");
  await page.goto("/item/" + lamp.id + "#enrichment");
  await panel.getByRole("button", { name: "Undo run" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Undo run" }).click();
  await expect(panel.getByRole("status")).toBeVisible();
  await expect(saved).toBeVisible();
  await page.goto("/collection/enrichment");
  const action = page.getByRole("button", { name: "Revalue 1 stale estimate", exact: true });
  await expect(action).toBeEnabled({ timeout: 20000 });
  await capture(page.getByTestId("revalue").locator(".."), "settings");
  await action.click();
  const dialog = page.getByRole("dialog");
  const start = dialog.getByRole("button", { name: "Start", exact: true });
  await expect(start).toBeEnabled();
  await capture(dialog, "dialog");
  await start.click();
  await expect(page).toHaveURL(/\/enrichment\/[a-f0-9-]+$/);
  await expect(page.getByText(stale.name, { exact: true })).toBeVisible();
  await capture(page.locator("main").first(), "batch");
});
