import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";
import { setSessionCookies } from "./session";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test.use({ serviceWorkers: "block", colorScheme: "light" });

test("Cable review and model year recalls use fictional profiles", async ({ page, baseURL }) => {
  test.setTimeout(120000);
  const owner = await configureEnrichment(page.request, { profiles: true });
  await setSessionCookies(page, owner);
  const headers = { Authorization: owner.token, Origin: baseURL! };
  const api = page.request;
  const group = await (await api.get("/api/v1/groups", { headers })).json();
  const settings = await api.put("/api/v1/groups", {
    headers,
    data: {
      name: group.name,
      currency: group.currency,
      cablesEnabled: true,
      garage: { enabled: true, timeZone: "UTC" },
    },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();
  for (const key of ["cable", "garage"]) {
    const cable = key === "cable";
    const name = cable ? "Fictum X10 speaker wire" : "Fictum X10 hatchback";
    const created = await api.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
    expect(created.ok(), await created.text()).toBeTruthy();
    const { id } = await created.json();
    const root = "/api/v1/entities/" + id;
    const profile = await api.put(root + (cable ? "/cable-profile" : "/vehicle"), {
      headers,
      data: {
        requestKey: crypto.randomUUID(),
        ...(cable
          ? { profile: { kind: "bulk_wire_spool", lengthMm: 10000, lengthEvidence: "marked", colors: "Blue" } }
          : { kind: "automobile", modelYear: 2024 }),
      },
    });
    expect(profile.ok(), await profile.text()).toBeTruthy();
    const batch = await api.post("/api/v1/enrichment/batches", {
      headers,
      data: { explicit: true, itemIds: [id], stages: ["identify", key] },
    });
    expect(batch.ok(), await batch.text()).toBeTruthy();
    await page.goto("/enrichment/" + (await batch.json()).ID);
    await expect(page.getByRole("link", { name, exact: true })).toBeVisible();
    await page.getByRole("link", { name, exact: true }).click();
    const panel = page.getByTestId("enrichment-panel");
    const stage = panel.getByTestId("enrichment-stage").filter({ hasText: cable ? /^Cable/ : /^Garage/ });
    await expect(stage).toContainText(cable ? "Waiting" : "Verified", { timeout: 35000 });
    await stage.locator("summary").click();
    await expect(panel.getByText(cable ? /Slate blue/ : /DEMO-24/).first()).toBeVisible();
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 1840 });
      await page.evaluate(() => document.fonts.ready);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
      await panel.evaluate(el => el.scrollIntoView({ block: "center", behavior: "instant" }));
      const bounds = (await panel.boundingBox())!;
      if (process.env.PROFILE_SCREENSHOTS)
        await page.screenshot({
          clip: { x: 0, y: bounds.y, width, height: bounds.height },
          path: process.env.PROFILE_SCREENSHOTS + "/" + key + "-" + width + ".png",
          animations: "disabled",
        });
    }
    if (cable) {
      await page.goto("/inbox");
      await expect(page.getByText(/Slate blue/).first()).toBeVisible();
      for (const width of [390, 1280]) {
        await page.setViewportSize({ width, height: 980 });
        if (process.env.PROFILE_SCREENSHOTS)
          await page.screenshot({
            path: process.env.PROFILE_SCREENSHOTS + "/inbox-profile-" + width + ".png",
            animations: "disabled",
          });
      }
    }
  }
});
