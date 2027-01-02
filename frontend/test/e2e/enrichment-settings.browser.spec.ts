import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function signIn(page: Page, label: string) {
  const email = `${label}-${crypto.randomUUID()}@example.com`,
    password = "Enrichment settings test account password";
  expect(
    (
      await page.request.post("/api/v1/users/register", {
        data: { email, password, name: "Collection owner" },
      })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password },
  });
  await setSessionCookies(page, await login.json());
}

test("an owner saves enrichment settings and sees missing keys beside the source", async ({ page }, info) => {
  test.setTimeout(90000);
  await signIn(page, "enrich-settings");
  await page.goto("/collection/tools");
  await page.getByText("Open enrichment settings", { exact: true }).click();
  const parallel = page.getByLabel("Parallelism", { exact: true });
  const conventions = page.getByLabel("Conventions", { exact: true });
  const save = page.getByRole("button", { name: "Save settings", exact: true });
  const price = page.locator('[data-source="exa"]').getByLabel("Price per request in US dollars");
  await price.fill("0.008");
  await parallel.fill("3");
  await conventions.fill("Use the manufacturer’s spelling.");
  await save.click();
  await expect(page.getByText("Settings saved.", { exact: true })).toBeVisible();
  await page.reload();
  await expect(parallel).toHaveValue("3");
  await expect(price).toHaveValue("0.008");
  await page.getByRole("button", { name: "Enrichment limits", exact: true }).click();
  await expect(page.getByLabel("Per item", { exact: true })).toHaveValue("0.5");
  await page.getByRole("button", { name: "General settings" }).click();
  await expect(parallel).toBeEnabled();
  await expect(conventions).toHaveValue("Use the manufacturer’s spelling.");
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({
      path: info.outputPath("enrichment-settings-" + width + ".png"),
      fullPage: true,
    });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  }
  await page.getByRole("switch", { name: "Exa", exact: true }).click();
  await save.click();
  await expect(page.locator('[data-source="exa"]').getByRole("alert")).toHaveText(
    "Save a key before enabling this source."
  );
});

test("a member is redirected without loading owner settings", async ({ page }) => {
  await signIn(page, "enrich-member");
  await page.route("**/api/v1/groups/members", async route => {
    const rows = await (await route.fetch()).json();
    await route.fulfill({
      json: rows.map((row: { role: string }) => ({ ...row, role: "member" })),
    });
  });
  let reads = 0;
  page.on("request", req => {
    if (req.url().includes("/api/v1/enrichment/")) reads++;
  });
  await page.goto("/collection/enrichment");
  await expect(page).toHaveURL(/\/collection\/tools$/);
  await expect(page.locator("[data-ai-entry]")).toHaveCount(0);
  expect(reads).toBe(0);
});

test("source keys stay write-only and conflicting edits survive until reload", async ({ page }) => {
  // Multiple real interactions can consume the default 30s budget on loaded WebKit CI runners.
  // Keep individual assertions and action checks unchanged, as in the owner-settings test above.
  test.setTimeout(90000);
  await signIn(page, "enrich-secrets");
  await page.route("**/api/v1/enrichment/secrets/exa", route => route.fulfill({ status: 204 }));
  await page.goto("/collection/enrichment");
  const source = page.locator('[data-source="exa"]');
  const input = source.getByLabel("Exa API key");
  for (const action of ["Save key", "Replace"]) {
    await input.fill("private-" + action);
    await source.getByRole("button", { name: action, exact: true }).click();
    await expect(input).toHaveValue("");
    await expect(source.getByText("Saved", { exact: true })).toBeVisible();
    await expect(source).not.toContainText("private-");
  }
  await source.getByRole("button", { name: "Remove" }).click();
  await expect(source.getByText("Not set", { exact: true })).toBeVisible();
  const parallel = page.getByLabel("Parallelism", { exact: true });
  await parallel.fill("4");
  const path = "/api/v1/enrichment/settings";
  const current = await (await page.request.get(path)).json();
  expect((await page.request.put(path, { data: { ...current, parallelism: 5 } })).status()).toBe(200);
  await page.getByRole("button", { name: "Save settings", exact: true }).click();
  await expect(page.getByText(/Someone else saved/)).toBeVisible();
  await expect(parallel).toHaveValue("4");
  await page.getByRole("button", { name: "Reload settings" }).click();
  await expect(parallel).toHaveValue("5");
  await page.getByRole("link", { name: "Model settings for Record" }).click();
  await expect(page.locator('[id="ai-assignment-enrich.record"]')).toBeVisible();
});

test("listing credentials have one status and do not enable a provider", async ({ page }) => {
  // The source catalog loads after the membership check on both visits.
  test.setTimeout(90_000);
  await signIn(page, "listing-keys");
  await page.goto("/collection/enrichment");
  const ebay = page.locator('[data-source="ebay"]');
  const status = ebay.getByRole("status");
  await ebay.waitFor({ state: "visible", timeout: 30_000 });
  await expect(ebay.getByRole("switch")).toBeDisabled();
  await expect(ebay.getByText("Value", { exact: true })).toBeVisible();
  await expect(ebay.getByText("EBAY_US", { exact: true }).first()).toBeVisible();
  await expect(status).toHaveText("Not set");
  const id = ebay.getByLabel("Client ID", { exact: true });
  const secret = ebay.getByLabel("Client secret", { exact: true });
  await id.fill("fixture-id");
  await ebay.getByRole("button", { name: "Save key" }).click();
  await expect(ebay.getByRole("alert")).toHaveText("Enter both the client ID and the client secret.");
  await expect(id).toHaveValue("");
  await id.fill("fixture-id");
  await secret.fill("fixture-secret");
  await ebay.getByRole("button", { name: "Save key" }).click();
  await expect(status).toHaveText("Saved");
  await expect(secret).toHaveValue("");
  await page.reload();
  await ebay.waitFor({ state: "visible", timeout: 30_000 });
  await expect(status).toHaveText("Saved");
  await ebay.getByRole("button", { name: "Remove" }).click();
  await expect(status).toHaveText("Not set");
});
