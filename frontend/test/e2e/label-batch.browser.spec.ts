import { expect, test } from "@playwright/test";

test.use({ serviceWorkers: "block" });

const image = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jJcoAAAAASUVORK5CYII=",
  "base64"
);
const templateId = "0b6e4a4e-2f0e-4b0a-9a55-2f4f4a1d9c11";
const row = (index: number, name = `Fixture cable ${index}`) => ({
  id: `00000000-0000-4000-8000-${String(index).padStart(12, "0")}`,
  name,
  assetId: `000-${String(index).padStart(3, "0")}`,
});
const payload = (items: ReturnType<typeof row>[], page: number, total: number) => ({
  items,
  page,
  pageSize: 100,
  total,
  totalPrice: 0,
});

test("batch print pages through matching assets and keeps selected copies across pages", async ({ page }) => {
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", "demo@example.com");
  await page.fill("input[type='password']", process.env.E2E_PASSWORD || "demodemo");
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");

  await page.route("**/api/v1/entities?*", async route => {
    const url = new URL(route.request().url());
    if (url.searchParams.get("pageSize") !== "100") return route.continue();
    const requested = Number(url.searchParams.get("page") || 1);
    const items = requested === 1 ? Array.from({ length: 100 }, (_, i) => row(i + 1)) : [row(101)];
    await route.fulfill({ json: payload(items, requested, 101) });
  });
  await page.route("**/api/v1/label-templates", route =>
    route.request().method() === "GET"
      ? route.fulfill({
          json: [
            {
              id: templateId,
              name: "Custom six-label sheet",
              preset: "",
              width: 30,
              height: 20,
              sheetLayout: {
                columns: 2,
                rows: 3,
                pageWidth: 210,
                pageHeight: 297,
                marginTop: 5,
                marginLeft: 5,
                gutterH: 2,
                gutterV: 2,
              },
            },
          ],
        })
      : route.continue()
  );
  await page.route(`**/api/v1/label-templates/${templateId}/render`, route =>
    route.fulfill({ contentType: "image/png", body: image })
  );

  await page.goto("/label-templates/batch");
  await expect(page.getByText("101 results, 0 selected")).toBeVisible();
  await page.getByRole("checkbox", { name: "Fixture cable 1", exact: true }).click();
  const copies = page.getByRole("listitem").filter({ hasText: "Fixture cable 1" }).first().getByRole("spinbutton");
  await copies.fill("1.5");
  await expect(page.getByText(/1 labels from 1 selected/)).toBeVisible();
  await expect(page.getByRole("radio", { name: /Download PDF/ })).toBeVisible();
  await expect(page.getByText(/First sheet · 6 per sheet/)).toBeVisible();

  const skipRender = page.waitForRequest(
    request =>
      request.url().endsWith(`/label-templates/${templateId}/render`) && request.postDataJSON()?.skipLabels === 2
  );
  await page.getByText("Skip first", { exact: true }).locator("input").fill("2");
  await skipRender;

  await page.getByRole("button", { name: "Next Page" }).click();
  await expect(page.getByRole("checkbox", { name: "Fixture cable 101" })).toBeVisible();
  await page.getByRole("checkbox", { name: "Fixture cable 101" }).click();
  await expect(page.getByText("101 results, 2 selected")).toBeVisible();
  await page.getByRole("button", { name: "Previous Page" }).click();
  await expect(page.getByRole("checkbox", { name: "Fixture cable 1", exact: true })).toBeChecked();
});

test("a blocked browser-print popup is not reported as success", async ({ page }) => {
  await page.addInitScript(() => {
    window.open = () => null;
  });
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", "demo@example.com");
  await page.fill("input[type='password']", process.env.E2E_PASSWORD || "demodemo");
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
  await page.route("**/api/v1/entities?*", async route => {
    const url = new URL(route.request().url());
    if (url.searchParams.get("pageSize") !== "100") return route.continue();
    await route.fulfill({ json: payload([row(1)], 1, 1) });
  });
  await page.route("**/api/v1/label-templates", route =>
    route.request().method() === "GET"
      ? route.fulfill({ json: [{ id: templateId, name: "Fixture label", preset: "", width: 30, height: 20 }] })
      : route.continue()
  );
  await page.route(`**/api/v1/label-templates/${templateId}/render`, route =>
    route.fulfill({ contentType: "image/png", body: image })
  );
  await page.goto("/label-templates/batch");
  await page.getByRole("checkbox", { name: "Fixture cable 1" }).click();
  await page.getByRole("radio", { name: /Print in this browser/ }).click();
  await page.getByRole("button", { name: "Print 1 labels" }).click();
  await expect(page.getByText("Failed to print label", { exact: true })).toBeVisible();
  await expect(page.getByText("Label sent to print", { exact: true })).toHaveCount(0);
});
