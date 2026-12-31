import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";
import { choose } from "./form-controls";
import { setSessionCookies } from "./session";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test.use({ serviceWorkers: "block", colorScheme: "light" });

test("owners see which catalog sources are available before enabling research", async ({ page }) => {
  test.setTimeout(90000);
  await setSessionCookies(page, await configureEnrichment(page.request, { profiles: true }));
  await page.goto("/collection/enrichment");
  const music = page.locator('[data-source="musicbrainz"]');
  await expect(music.getByRole("switch")).not.toBeChecked();
  for (const key of ["igdb", "rebrickable", "openlibrary"]) {
    await expect(page.locator(`[data-source="${key}"]`).getByRole("switch")).toBeDisabled();
  }
  const dir = process.env.PROFILE_SCREENSHOTS;
  const section = music.locator("..");
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 1580 });
    await page.evaluate(() => document.fonts.ready);
    await expect(section).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await music.evaluate(el => el.scrollIntoView({ block: "start", behavior: "instant" }));
    const first = (await music.boundingBox())!;
    const last = (await page.locator('[data-source="nhtsa_recalls"]').boundingBox())!;
    if (dir)
      await page.screenshot({
        path: dir + "/sources-" + width + ".png",
        clip: { x: 0, y: first.y, width, height: last.y + last.height - first.y + 12 },
      });
  }
  await page.goto("/collection/ai");
  await page.getByRole("button", { name: "Assignments", exact: true }).click();
  const card = (stage: string) => page.locator('[id="ai-assignment-enrich.' + stage + '"]');
  for (const stage of ["identify", "record"]) {
    await choose(card(stage).getByRole("combobox", { name: "This feature is" }), "assigned");
    await choose(card(stage).getByLabel("Default profile"), "test");
    await card(stage).getByRole("checkbox", { name: "Name", exact: true }).check();
    if (stage === "record") await card(stage).getByRole("checkbox", { name: "Description" }).check();
  }
  await expect(card("identify").getByRole("checkbox", { name: /Description|Notes/ })).toHaveCount(0);
  await expect(card("record")).toContainText("private decision");
  for (const stage of ["cable", "garage"]) {
    await expect(card(stage).getByRole("checkbox", { name: /Profile type/ })).toBeChecked();
  }
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 1580 });
    await page.evaluate(() => document.fonts.ready);
    for (const stage of ["identify", "record", "cable", "garage"]) {
      const panel = card(stage);
      await panel.evaluate(el => el.scrollIntoView({ block: "center", behavior: "instant" }));
      expect(await panel.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
      if (dir) await panel.screenshot({ path: dir + "/assignment-" + stage + "-" + width + ".png" });
    }
  }
});
