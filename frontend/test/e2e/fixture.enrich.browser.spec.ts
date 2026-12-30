import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test("the owner can publish and retest the scripted assignment", async ({ page }) => {
  await configureEnrichment(page.request);
  await configureEnrichment(page.request);
  const reply = await page.request.get("/api/v1/groups/ai");
  expect((await reply.json()).state.active.assignments.enrich.profile).toBe("test");
});
