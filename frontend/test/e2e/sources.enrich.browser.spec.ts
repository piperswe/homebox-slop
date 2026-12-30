import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";
import { setSessionCookies } from "./session";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test.use({ serviceWorkers: "block", colorScheme: "light" });

test("owners see which catalog sources are available before enabling research", async ({ page }) => {
  test.setTimeout(90000);
  await setSessionCookies(page, await configureEnrichment(page.request));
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
});
