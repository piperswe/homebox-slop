import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function signIn(page: Page, label: string) {
  const email = `${label}-${crypto.randomUUID()}@example.com`,
    password = "Enrichment limits test account password";
  expect(
    (
      await page.request.post("/api/v1/users/register", { data: { email, password, name: "Collection owner" } })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  await setSessionCookies(page, await login.json());
}

test("an owner edits an enrichment ceiling, reloads and sees it", async ({ page }, info) => {
  test.setTimeout(90000);
  page.setDefaultTimeout(10000);
  await signIn(page, "enrich-limits");

  await page.goto("/collection/ai");
  const card = page.locator("[data-enrich-limits]");
  await expect(card.getByRole("heading", { name: "Enrichment limits" })).toBeVisible();
  const perItem = card.getByLabel("Per item", { exact: true });
  const perBatch = card.getByLabel("Per batch", { exact: true });
  const perDay = card.getByLabel("Per day", { exact: true });
  const perMonth = card.getByLabel("Per month", { exact: true });
  const save = card.getByRole("button", { name: "Save limits", exact: true });

  // The defaults: $0.50 an item, $10 a batch, $10 a day, $100 a month.
  await expect(perItem).toHaveValue("0.5");
  await expect(perBatch).toHaveValue("10");
  await expect(perDay).toHaveValue("10");
  await expect(perMonth).toHaveValue("100");
  await expect(save).toBeDisabled();
  await card.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("enrichment-limits-defaults.png"), fullPage: true });

  await perItem.fill("0.75");
  await perMonth.fill("0");
  await expect(save).toBeEnabled();
  await save.click();
  await expect(card.getByText("Limits saved.")).toBeVisible();
  await expect(save).toBeDisabled();

  await page.reload();
  await expect(perItem).toHaveValue("0.75");
  await expect(perBatch).toHaveValue("10");
  await expect(perDay).toHaveValue("10");
  await expect(perMonth).toHaveValue("0");

  // A ceiling above the next one is refused before anything is sent.
  let writes = 0;
  page.on("request", req => {
    if (req.method() === "PUT" && req.url().includes("/api/v1/enrichment/settings")) writes++;
  });
  await perItem.fill("50");
  await save.click();
  await expect(card.getByRole("alert")).toHaveText(/Per item can’t be above Per batch/);
  expect(writes).toBe(0);
  await perItem.fill("-1");
  await save.click();
  await expect(card.getByRole("alert")).toHaveText(/zero or more/);
  expect(writes).toBe(0);
  await page.screenshot({ path: info.outputPath("enrichment-limits-invalid.png"), fullPage: true });

  // Someone else saves first: this save is refused and the card shows their values.
  const current = await (await page.request.get("/api/v1/enrichment/settings")).json();
  expect(current.perItemMicros).toBe(750000);
  expect(current.version).toBe(1);
  const other = await page.request.put("/api/v1/enrichment/settings", {
    data: { ...current, perItemMicros: 250000 },
  });
  expect(other.status()).toBe(200);
  await perItem.fill("1");
  await save.click();
  await expect(card.getByRole("alert")).toHaveText(/Someone else changed these limits/);
  await expect(perItem).toHaveValue("0.25");
  expect(writes).toBe(1);

  await page.setViewportSize({ width: 390, height: 844 });
  await card.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("enrichment-limits-narrow.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});

test("the limits card stays hidden from someone who may not read the settings", async ({ page }) => {
  page.setDefaultTimeout(10000);
  await signIn(page, "enrich-limits-member");
  let reads = 0;
  await page.route("**/api/v1/enrichment/settings", route => {
    reads++;
    return route.fulfill({ status: 403, json: { error: "Forbidden" } });
  });
  await page.goto("/collection/ai");
  await expect(page.locator("[data-ai-settings]")).toBeVisible();
  await expect.poll(() => reads).toBeGreaterThan(0);
  await expect(page.locator("[data-enrich-limits]")).toHaveCount(0);
  await expect(page.getByText("Enrichment limits")).toHaveCount(0);
});
