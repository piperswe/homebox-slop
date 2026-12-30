import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
test("Enrich explains a missing model and disables Start", async ({ page }) => {
  const email = `enrich-${crypto.randomUUID()}@example.com`;
  const password = "Workshop browser test password";
  const registered = await page.request.post("/api/v1/users/register", { data: { email, password, name: "Owner" } });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
  const item = await page.request.post("/api/v1/entities", { data: { name: "Bench vise", quantity: 1 } });
  await page.goto("/item/" + (await item.json()).id);
  await page.getByRole("button", { name: "Enrich", exact: true }).press("Enter");
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("A collection owner must assign a model for identification in AI settings.");
  await expect(dialog.getByRole("button", { name: "Start", exact: true })).toBeDisabled();
});

test("bulk Enrich distinguishes picks from all matching items across pages", async ({ page }) => {
  const email = `bulk-enrich-${crypto.randomUUID()}@example.com`;
  const password = "Workshop bulk browser test password";
  expect(
    (await page.request.post("/api/v1/users/register", { data: { email, password, name: "Owner" } })).status()
  ).toBe(204);
  await setSessionCookies(
    page,
    await (await page.request.post("/api/v1/users/login", { data: { username: email, password } })).json()
  );
  const ids: string[] = [];
  for (let i = 0; i < 13; i++) {
    const item = await page.request.post("/api/v1/entities", { data: { name: "Fixture wrench " + i, quantity: 1 } });
    ids.push((await item.json()).id);
  }
  await page.goto("/search?q=Fixture%20wrench");
  await page.getByRole("button", { name: "Card", exact: true }).click();
  await page.getByRole("checkbox", { name: "Select card" }).first().click();
  const bar = page.getByRole("region", { name: "Selected items" });
  async function estimate() {
    const request = page.waitForRequest(r => r.url().endsWith("/enrichment/estimate"));
    await bar.getByRole("button", { name: "Enrich" }).click();
    return (await request).postDataJSON();
  }
  expect(await estimate()).toMatchObject({ explicit: true, itemIds: [expect.any(String)] });
  await page.keyboard.press("Escape");
  await bar.getByRole("button", { name: "Select all 13 matching" }).click();
  const all = await estimate();
  expect(all.explicit).toBe(false);
  expect(all.itemIds.sort()).toEqual(ids.sort());
});
