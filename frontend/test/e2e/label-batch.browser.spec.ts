import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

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

  await page.goto("/label-templates/print");
  await expect(page.getByText("101 results, 0 selected")).toBeVisible();
  await page.getByRole("checkbox", { name: "Fixture cable 1", exact: true }).click();
  const copies = page.getByRole("listitem").filter({ hasText: "Fixture cable 1" }).first().getByRole("spinbutton");
  await copies.fill("1.5");
  await expect(page.getByText(/1 label from 1 selected/)).toBeVisible();
  await expect(page.getByRole("radio", { name: /Download PDF/ })).toBeVisible();
  await expect(page.getByText(/First sheet · 6 per sheet/)).toBeVisible();

  const skipRender = page.waitForRequest(
    request =>
      request.url().endsWith(`/label-templates/${templateId}/render`) && request.postDataJSON()?.skipLabels === 2
  );
  await page.getByLabel("Start at label position").fill("3");
  await skipRender;

  await page.getByRole("button", { name: "Next page" }).click();
  await expect(page.getByRole("checkbox", { name: "Fixture cable 101" })).toBeVisible();
  await page.getByRole("checkbox", { name: "Fixture cable 101" }).click();
  await expect(page.getByText("101 results, 2 selected")).toBeVisible();
  await page.getByRole("button", { name: "Previous page" }).click();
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
  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: "Fixture cable 1" }).click();
  await page.getByRole("radio", { name: /Print in this browser/ }).click();
  await page.getByRole("button", { name: "Print 1 label" }).click();
  await expect(page.getByText("Failed to print label", { exact: true })).toBeVisible();
  await expect(page.getByText("Label sent to print", { exact: true })).toHaveCount(0);
});

test("batch labels preserve hidden copies, follow late preferences, and enforce the 500-label cap", async ({
  page,
}) => {
  const email = `batch-labels-${crypto.randomUUID()}@example.test`;
  const password = "Label fixture for batch selection";
  await expect(async () => {
    const result = await page.request.post("/api/v1/users/register", {
      data: { name: "Batch label owner", email, password },
    });
    expect(result.status()).toBe(204);
  }).toPass({ intervals: [5000], timeout: 60_000 });
  const loggedIn = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(loggedIn.ok()).toBeTruthy();
  await setSessionCookies(page, await loggedIn.json());

  const updatedAt = "2026-06-01T12:00:00Z";
  const secondId = "0b6e4a4e-2f0e-4b0a-9a55-2f4f4a1d9c12";
  const rows = Array.from({ length: 6 }, (_, index) => row(index + 1));
  await page.route("**/api/v1/entities?*", async route => {
    const url = new URL(route.request().url());
    if (url.searchParams.get("pageSize") !== "100") return route.continue();
    const query = url.searchParams.get("q") ?? "";
    const filtered = rows.filter(item => item.name.includes(query));
    await route.fulfill({ json: payload(filtered, 1, filtered.length) });
  });
  await page.route("**/api/v1/label-templates", route =>
    route.fulfill({
      json: [
        { id: templateId, name: "First flat template", preset: "", width: 30, height: 20, updatedAt },
        { id: secondId, name: "Preferred flat template", preset: "", width: 30, height: 20, updatedAt },
      ],
    })
  );
  // Asked for before the PDF is made, to see that nobody has changed it.
  for (const id of [templateId, secondId])
    await page.route(`**/api/v1/label-templates/${id}`, route => route.fulfill({ json: { id, updatedAt } }));
  const submitted: number[] = [];
  await page.route("**/api/v1/label-templates/*/render", async route => {
    const body = route.request().postDataJSON();
    if (body.format === "pdf") {
      submitted.push(body.itemIds.length);
      await route.fulfill({ contentType: "application/pdf", body: "%PDF-1.4\n%%EOF\n" });
    } else {
      await route.fulfill({ contentType: "image/png", body: image });
    }
  });

  await page.goto("/label-templates/print");
  const template = page.getByRole("combobox", { name: "Choose a template" });
  await expect(template).toContainText("First flat template");
  const setPreference = (id: string) =>
    page.evaluate(defaultTemplateId => {
      const key = "homebox/preferences/location";
      const oldValue = localStorage.getItem(key);
      const value = JSON.stringify({ ...JSON.parse(oldValue ?? "{}"), defaultTemplateId });
      localStorage.setItem(key, value);
      window.dispatchEvent(new StorageEvent("storage", { key, oldValue, newValue: value, storageArea: localStorage }));
    }, id);
  await setPreference(secondId);
  await expect(template).toContainText("Preferred flat template");
  await template.click();
  await page.getByRole("option", { name: /First flat template/ }).click();
  await setPreference(templateId);
  await setPreference(secondId);
  await expect(template).toContainText("First flat template");

  const select = (index: number) => page.getByRole("checkbox", { name: `Fixture cable ${index}`, exact: true });
  const copies = (index: number) =>
    page
      .getByRole("listitem")
      .filter({ hasText: `Fixture cable ${index}` })
      .first()
      .getByRole("spinbutton");
  await select(1).click();
  await copies(1).fill("100");
  const search = page.getByPlaceholder("Search", { exact: true }).last();
  await search.fill("cable 6");
  await expect(select(1)).toHaveCount(0);
  const selectAll = page.getByRole("checkbox", { name: "Select all", exact: true });
  await selectAll.click();
  await expect(select(6)).toBeChecked();
  await selectAll.click();
  await expect(select(6)).not.toBeChecked();
  await search.fill("");
  await expect(select(1)).toBeChecked();
  await expect(copies(1)).toHaveValue("100");

  for (let index = 2; index <= 5; index++) {
    await select(index).click();
    await copies(index).fill("100");
  }
  const allowed = page.getByRole("button", { name: "Download PDF, 500 labels" });
  await expect(allowed).toBeEnabled();
  await select(6).click();
  await expect(page.getByRole("button", { name: "Download PDF, 501 labels" })).toBeDisabled();
  await expect(page.getByText("Select up to 500 labels per download or print request.")).toBeVisible();
  expect(submitted).toEqual([]);
  await select(6).click();
  await allowed.click();
  await expect.poll(() => submitted).toEqual([500]);
});
