import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";
import { choose } from "./form-controls";
import { setSessionCookies } from "./session";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test.use({ serviceWorkers: "block" });
test("dry run, waiting rename, transcript and change history", async ({ page }) => {
  test.setTimeout(90000);
  page.setDefaultTimeout(10000);
  await setSessionCookies(page, await configureEnrichment(page.request));
  const name = "Workshop drill";
  const item = await page.request.post("/api/v1/entities", {
    data: { name, quantity: 1, description: "Cordless drill with a spare battery." },
  });
  const { id } = await item.json();
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const screenshots = process.env.ENRICH_SCREENSHOTS;
  const capture = async (file: string) => {
    if (screenshots)
      await page.screenshot({
        path: screenshots + "/" + file + ".png",
        fullPage: file !== "dialog",
        animations: "disabled",
      });
  };
  await page.goto("/item/" + id);
  await button("Enrich").click();
  await page.getByLabel("Preview changes only", { exact: true }).check();
  await expect(button("Start")).toBeEnabled();
  await choose(page.getByRole("combobox", { name: "Stage to compare" }), "record");
  await choose(page.getByRole("combobox", { name: "Model profile" }), "test");
  await expect(button("Start")).toBeEnabled();
  await capture("dialog");
  await button("Start").click();
  await expect(page).toHaveURL(/\/enrichment\//);
  await expect(page.getByText("Finished", { exact: true })).toBeVisible({ timeout: 25000 });
  await expect(page.getByText("1 of 1", { exact: true })).toBeVisible();
  await expect(page.getByText(/0 proposals agree with the current values, 2 differ/)).toHaveCount(2);
  await capture("batch");
  await page.getByRole("link", { name, exact: true }).click();
  const panel = page.getByTestId("enrichment-panel");
  const status = await (await page.request.get("/api/v1/entities/" + id + "/enrichment")).json();
  expect(status.run.Stages.length).toBeGreaterThanOrEqual(9);
  await expect(panel.getByTestId("enrichment-stage")).toHaveCount(status.run.Stages.length);
  await expect(panel.getByText("Rename this item?")).toHaveCount(0);
  await expect(panel.getByRole("button", { name: "Undo run" })).toHaveCount(0);
  await button("Run again").click();
  await page.getByRole("checkbox", { name: "Run every stage again" }).click();
  await button("Start").click();
  await expect(button("Accept all renames")).toBeVisible({ timeout: 25000 });
  await expect(page.getByText("Finished", { exact: true })).toBeVisible();
  await page.getByRole("link", { name, exact: true }).click();
  await expect(panel.getByText("Rename this item?")).toBeVisible();
  await expect(panel.getByText(name + " (enriched)", { exact: true })).toBeVisible();
  if (screenshots) await panel.screenshot({ path: screenshots + "/item-panel.png" });
  await panel.getByText("Record", { exact: true }).click();
  await panel.getByRole("link", { name: "Transcript" }).first().click();
  await expect(panel.getByText("Instructions", { exact: true })).toBeVisible();
  const transcript = page.getByTestId("transcript");
  await expect(transcript.getByText("Tool call", { exact: true })).toBeVisible();
  if (screenshots) await transcript.screenshot({ path: screenshots + "/transcript.png" });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await panel.getByRole("button", { name: "Apply", exact: true }).click();
  await expect(panel.getByText("Rename this item?")).toHaveCount(0);
  await panel.getByRole("link", { name: "View changes" }).click();
  await expect(page.getByTestId("history-run").first()).toBeVisible();
  await page.getByTestId("history-run").first().click();
  await expect(panel).toBeVisible();
  await panel.getByRole("button", { name: "Undo run" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Undo run" }).click();
  await expect(panel.getByRole("status")).toContainText("Restored fields (1)");
  const restored = await (await page.request.get("/api/v1/entities/" + id)).json();
  expect(restored.name).toBe(name + " (enriched)");
  expect(restored.aiDescription).toBeFalsy();
});
