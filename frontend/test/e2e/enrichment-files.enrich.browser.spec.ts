import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";
import { setSessionCookies } from "./session";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test.use({ serviceWorkers: "block", viewport: { width: 1440, height: 1000 }, colorScheme: "light" });

test("an untrusted manual stays a link and drivers show platform coverage", async ({ page, baseURL }) => {
  test.setTimeout(90000);
  const screenshots = process.env.ENRICH_FILES_SCREENSHOTS;
  const owner = await configureEnrichment(page.request, { files: true });
  await setSessionCookies(page, owner);
  const external: string[] = [];
  await page.route("**/*", route => {
    if (new URL(route.request().url()).origin === baseURL) return route.continue();
    external.push(route.request().url());
    return route.abort();
  });
  await page.goto("/collection/enrichment");
  const sites = page.getByLabel("Trusted download sites", { exact: true });
  await sites.fill("support.example.com");
  const download = page.locator('[data-source="download"]');
  await download.getByRole("switch").click();
  const documents = download.getByRole("checkbox", { name: "Documents" });
  const drivers = download.getByRole("checkbox", { name: "Drivers" });
  await expect(documents).toBeChecked();
  await expect(drivers).toBeChecked();
  await drivers.click();
  await page.getByRole("button", { name: "Save settings", exact: true }).click();
  await expect(page.getByText("Settings saved.", { exact: true })).toBeVisible();
  await page.reload();
  await expect(sites).toHaveValue("support.example.com");
  await expect(documents).toBeChecked();
  await expect(drivers).not.toBeChecked();
  if (screenshots) {
    await page.evaluate(() => document.fonts.ready);
    for (const [title, file] of [
      ["File downloads", "downloads"],
      ["Product research cache", "cache"],
    ] as const) {
      await page
        .getByRole("heading", { name: title, exact: true })
        .locator("..")
        .screenshot({ path: screenshots + "/" + file + ".png" });
    }
  }

  const name = "Fictum workshop printer";
  const headers = { Authorization: owner.token, Origin: baseURL! };
  const item = await page.request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
  expect(item.ok(), await item.text()).toBeTruthy();
  const { id } = await item.json();
  const batch = await page.request.post("/api/v1/enrichment/batches", {
    headers,
    data: { explicit: true, itemIds: [id], stages: ["identify", "documents", "drivers"] },
  });
  expect(batch.ok(), await batch.text()).toBeTruthy();
  await page.goto("/enrichment/" + (await batch.json()).ID);
  await expect(page.getByText("Finished", { exact: true })).toBeVisible({ timeout: 25000 });
  const counts = "0 files archived, 1 link";
  await expect(page.getByRole("listitem").filter({ hasText: name })).toContainText(counts);
  await page.getByRole("link", { name, exact: true }).click();
  const panel = page.getByTestId("enrichment-panel");
  const manual = { name: "Workshop printer manual", exact: true };
  const url = "https://files.example.org/manual.pdf";
  await panel.getByText("Documents", { exact: true }).click();
  await expect(panel.getByText(counts, { exact: true })).toBeVisible();
  await expect(panel.getByRole("link", manual)).toHaveAttribute("href", url);
  await expect(
    panel.getByText("files.example.org is not one of the collection's trusted download sites", { exact: true })
  ).toBeVisible();
  await panel.getByText("Drivers", { exact: true }).click();
  await expect(panel.getByRole("row").filter({ hasText: "Windows" }).getByRole("cell")).toHaveText([
    "Windows",
    "x86_64",
    "2.1",
    "Built in",
  ]);
  if (screenshots) await panel.screenshot({ path: screenshots + "/item-panel.png" });
  await page.getByRole("tab", { name: "Attachments" }).click();
  const attachments = page.getByText("Manuals", { exact: true }).locator("..");
  await expect(attachments.getByRole("link", manual)).toHaveAttribute("href", url);
  await page.getByRole("tab", { name: "Overview" }).click();
  await panel.getByRole("button", { name: "Undo run" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Undo run" }).click();
  // The manual link and the generated driver manifest are both attachments.
  await expect(panel.getByRole("status")).toContainText("Attachments removed (2)");
  expect(external).toEqual([]);
});
