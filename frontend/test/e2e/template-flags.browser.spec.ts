import type { Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

const EMAIL = "demo@example.com";
const PASSWORD = process.env.E2E_PASSWORD || "demodemo";

/**
 * Signs in through the API and writes the session into the cookie jar. WebKit on
 * Linux rejects the form login's `Domain=localhost` cookies, which left the session
 * to a race with the signed-out answers the home page was still waiting for.
 */
async function login(page: Page): Promise<string> {
  const res = await page.request.post("/api/v1/users/login", {
    data: { username: EMAIL, password: PASSWORD, stayLoggedIn: false },
  });
  expect(res.ok()).toBeTruthy();
  const { token, attachmentToken } = (await res.json()) as { token: string; attachmentToken: string };
  await setSessionCookies(page, { token, attachmentToken });
  return token.startsWith("Bearer") ? token : `Bearer ${token}`;
}

function detailValue(page: Page, label: string) {
  return page.locator("dl > div", { has: page.locator("dt", { hasText: label }) }).locator("dd");
}

test.describe("template default boolean flags", () => {
  let token: string;
  let templateId: string | undefined;

  test.beforeEach(async ({ page }) => {
    token = await login(page);
    templateId = undefined;
  });

  test.afterEach(async ({ page }) => {
    if (templateId) {
      await page.request.delete(`/api/v1/templates/${templateId}`, {
        headers: { Authorization: token },
      });
    }
  });

  test("insured and lifetime warranty switches persist on create and edit", async ({ page }) => {
    const templateName = `e2e-flags-${Date.now()}`;

    await page.goto("/templates");
    await page.getByRole("main").getByRole("button", { name: "Create", exact: true }).click();

    const createDialog = page.getByRole("dialog");
    await expect(createDialog).toBeVisible();
    await createDialog.getByLabel("Template Name").fill(templateName);

    const createInsured = createDialog.locator("#defaultInsured");
    const createWarranty = createDialog.locator("#defaultLifetimeWarranty");
    await createInsured.click();
    await createWarranty.click();
    await expect(createInsured).toHaveAttribute("aria-checked", "true");
    await expect(createWarranty).toHaveAttribute("aria-checked", "true");

    await createDialog.getByRole("button", { name: "Create", exact: true }).click();
    await expect(createDialog).toBeHidden();
    await expect(page.getByText(templateName)).toBeVisible();

    const listRes = await page.request.get("/api/v1/templates", {
      headers: { Authorization: token },
    });
    expect(listRes.ok()).toBeTruthy();
    const templates = (await listRes.json()) as Array<{
      id: string;
      name: string;
    }>;
    templateId = templates.find(item => item.name === templateName)?.id;
    expect(templateId).toBeTruthy();

    await page.goto(`/template/${templateId}`);
    await expect(detailValue(page, "Insured")).toHaveText("Yes");
    await expect(detailValue(page, "Lifetime Warranty")).toHaveText("Yes");

    await page.reload();
    await expect(detailValue(page, "Insured")).toHaveText("Yes");
    await expect(detailValue(page, "Lifetime Warranty")).toHaveText("Yes");

    await page.getByRole("button", { name: "Edit", exact: true }).click();
    const editDialog = page.getByRole("dialog");
    await expect(editDialog).toBeVisible();

    const editInsured = editDialog.locator("#editInsured");
    const editWarranty = editDialog.locator("#editWarranty");
    await expect(editInsured).toHaveAttribute("aria-checked", "true");
    await expect(editWarranty).toHaveAttribute("aria-checked", "true");

    await editInsured.click();
    await editWarranty.click();
    await expect(editInsured).toHaveAttribute("aria-checked", "false");
    await expect(editWarranty).toHaveAttribute("aria-checked", "false");

    await editDialog.getByRole("button", { name: "Update", exact: true }).click();
    await expect(editDialog).toBeHidden();
    await expect(detailValue(page, "Insured")).toHaveText("No");
    await expect(detailValue(page, "Lifetime Warranty")).toHaveText("No");

    await page.reload();
    await expect(detailValue(page, "Insured")).toHaveText("No");
    await expect(detailValue(page, "Lifetime Warranty")).toHaveText("No");
  });
});

test("both template pickers preserve the selected option across empty searches and Enter", async ({ page }) => {
  const token = await login(page);
  const headers = { Authorization: token };
  const existing = await page.request.get("/api/v1/templates", { headers });
  expect(existing.ok()).toBeTruthy();
  const names = [`A selector fixture ${Date.now()}`, `B selector fixture ${Date.now()}`];
  const templateIds: string[] = [];
  try {
    for (const name of names) {
      const response = await page.request.post("/api/v1/templates", {
        headers,
        data: { name, defaultQuantity: 1 },
      });
      expect(response.ok(), await response.text()).toBeTruthy();
      templateIds.push((await response.json()).id);
    }
    const typeResponse = await page.request.get("/api/v1/entity-types", { headers });
    expect(typeResponse.ok()).toBeTruthy();
    const types = (await typeResponse.json()) as { id: string; isLocation: boolean }[];
    const locationResponse = await page.request.post("/api/v1/entities", {
      headers,
      data: {
        name: "Template picker location",
        quantity: 1,
        entityTypeId: types.find(type => type.isLocation)!.id,
      },
    });
    expect(locationResponse.ok(), await locationResponse.text()).toBeTruthy();
    const locationId = (await locationResponse.json()).id as string;

    const exercise = async (trigger: ReturnType<Page["getByRole"]>) => {
      const search = page.getByPlaceholder("Search templates…");
      const chosen = page.getByRole("option", { name: names[1], exact: true });
      const first = page.getByRole("option", { name: names[0], exact: true });
      const clear = page.getByRole("option", { name: "Clear Template Selection", exact: true });
      await trigger.click();
      await chosen.click();
      await expect(search).toBeHidden();
      await trigger.click();
      await expect(chosen).toHaveAttribute("aria-selected", "true");
      await search.press("Enter");
      await expect(search).toBeHidden();
      await trigger.click();
      await expect(chosen).toHaveAttribute("aria-selected", "true");

      await search.fill(" ");
      await expect(first).toBeVisible();
      await expect(chosen).toBeVisible();
      await search.fill("zzzxxyynoresults");
      await expect(page.getByText("No template found", { exact: true })).toBeVisible();
      await expect(clear).toBeHidden();
      await search.press("Enter");
      await expect(search).toBeVisible();
      await search.clear();
      await expect(chosen).toHaveAttribute("aria-selected", "true");
      const separator = page
        .locator('[role="listbox"]')
        .locator(':scope > [role="presentation"] > [aria-hidden="true"]');
      await expect(separator).toHaveCount(1);
      await clear.click();
      await expect(search).toBeHidden();
      await trigger.click();
      await expect(chosen).toHaveAttribute("aria-selected", "false");
      await expect(separator).toHaveCount(0);
    };

    await page.goto("/collection/entity-types");
    await page.getByRole("main").getByRole("button", { name: "Create", exact: true }).click();
    const full = page.getByRole("dialog", { name: "Create Entity Type" });
    await exercise(full.getByRole("combobox", { name: "Template (Optional)", exact: true }));

    await page.goto(`/location/${locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const compact = page.getByRole("dialog");
    await expect(compact.getByRole("combobox", { name: "Apply a template" })).toBeVisible();
    await page.waitForLoadState("networkidle");
    await exercise(compact.getByRole("combobox", { name: "Apply a template" }));
  } finally {
    for (const id of templateIds) await page.request.delete(`/api/v1/templates/${id}`, { headers });
  }
});
