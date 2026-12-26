import { expect, test, type APIRequestContext } from "@playwright/test";
import { setSessionCookies } from "./session";

async function ownershipFixture(request: APIRequestContext) {
  const email = `garage-cost-${crypto.randomUUID()}@example.test`;
  const password = "Garage cost fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Garage cost tester", email, password },
  });
  expect(registration.status()).toBe(204);
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password },
  });
  expect(login.ok()).toBeTruthy();
  const session = await login.json();
  const headers = { Authorization: session.token };
  const groupResponse = await request.get("/api/v1/groups", { headers });
  expect(groupResponse.ok()).toBeTruthy();
  const group = await groupResponse.json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: group.name, currency: "usd", garage: { enabled: true } },
      })
    ).ok()
  ).toBeTruthy();
  const response = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Ownership test motorcycle", quantity: 1 },
  });
  expect(response.ok()).toBeTruthy();
  const item = await response.json();
  const path = `/api/v1/entities/${item.id}`;
  expect(
    (
      await request.put(`${path}/vehicle`, {
        headers,
        data: { kind: "motorcycle", requestKey: crypto.randomUUID() },
      })
    ).ok()
  ).toBeTruthy();
  return { item, path, headers, session };
}

test("records costs, filters the ledger and downloads a redacted buyer history from a phone", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 375, height: 760 });
  const { item, path, headers, session } = await ownershipFixture(request);
  const visit = await request.post(`${path}/visits`, {
    headers,
    data: {
      title: "Private owner phone 555-555-5555",
      notes: "seller@example.test",
      payer: "current_owner",
      costKind: "unknown",
      date: "2025-01-04",
      requestKey: crypto.randomUUID(),
      lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
    },
  });
  expect(visit.ok()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}`);
  await page.getByRole("button", { name: "Show costs" }).press("Enter");
  await page.getByRole("button", { name: "Record expense or credit" }).click();
  const editor = page.locator("form").filter({
    has: page.getByRole("heading", { name: "Record expense or credit" }),
  });
  await editor.getByRole("combobox", { name: "Category", exact: true }).selectOption("fuel");
  await editor.getByLabel("Description").fill("Fuel receipt");
  await editor.getByLabel("Date", { exact: true }).fill("2025-01-05");
  await editor.getByLabel("Amount", { exact: true }).fill("60.25");
  await editor.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Fuel receipt", { exact: true })).toBeVisible();
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await costs.getByLabel("Year", { exact: true }).fill("2025");
  await costs.getByRole("combobox", { name: "Category", exact: true }).selectOption("fuel");
  await costs.getByRole("button", { name: "Apply filters" }).click();
  await expect(costs.getByText("Fuel · $60.25", { exact: true })).toBeVisible();
  await expect(costs.getByText("Private owner phone 555-555-5555", { exact: true })).toHaveCount(0);
  const downloadCSV = page.waitForEvent("download");
  await costs.getByRole("button", { name: "Download CSV" }).click();
  expect((await downloadCSV).suggestedFilename()).toBe("ownership-costs.csv");

  await costs.getByRole("button", { name: "Buyer service history" }).click();
  await costs.getByRole("button", { name: "Preview redaction" }).click();
  const preview = costs.getByRole("article").filter({ has: page.getByRole("heading", { name: "Redaction preview" }) });
  await expect(preview.getByRole("heading", { name: "Redaction preview" })).toBeVisible();
  await expect(preview.getByText(/555|seller@example/)).toHaveCount(0);
  await expect(preview.getByText("Inspect vehicle or complete bicycle", { exact: true })).toBeVisible();
  await costs.getByLabel("Record titles", { exact: true }).check();
  await expect(preview).toHaveCount(0);
  await costs.getByRole("button", { name: "Preview redaction" }).click();
  await expect(preview.getByText(/555-555-5555/)).toBeVisible();
  await expect(preview.getByText(/seller@example/)).toHaveCount(0);
  const downloadHistory = page.waitForEvent("download");
  await preview.getByRole("button", { name: "Download printable history" }).click();
  expect((await downloadHistory).suggestedFilename()).toBe("service-history.html");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test("reviews the sale and keeps a former vehicle's history", async ({ page, request }) => {
  const { item, path, headers, session } = await ownershipFixture(request);
  const report = await (await request.get(`${path}/ownership-costs`, { headers })).json();
  const purchase = await request.put(`${path}/ownership-costs/purchase`, {
    headers,
    data: {
      date: "2025-01-01",
      amountMinor: 3000000,
      expectedUpdatedAt: report.itemUpdatedAt,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(purchase.ok()).toBeTruthy();
  const expense = await request.post(`${path}/ownership-costs/expenses`, {
    headers,
    data: {
      date: "2025-02-01",
      amountMinor: 200000,
      category: "repair",
      kind: "expense",
      title: "Repair paid",
      requestKey: crypto.randomUUID(),
    },
  });
  expect(expense.ok()).toBeTruthy();
  const partResponse = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Retained original carburetor", quantity: 1 },
  });
  expect(partResponse.ok()).toBeTruthy();
  const part = await partResponse.json();
  const retained = await request.put(`/api/v1/entities/${part.id}/components`, {
    headers,
    data: {
      kind: "part",
      origin: "factory",
      confidence: "confirmed",
      source: "Factory tag",
      originalHostId: item.id,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(retained.ok()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}`);
  await page.getByRole("button", { name: "Show costs" }).click();
  await page.getByRole("button", { name: "Record sale", exact: true }).click();
  const form = page.locator("form").filter({
    has: page.getByRole("heading", { name: "Record sale", exact: true }),
  });
  await expect(form.getByRole("heading", { name: "Sale checklist" })).toBeVisible();
  await expect(form.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  await form.getByLabel("Date", { exact: true }).fill("2025-09-01");
  await form.getByLabel("Amount (USD)", { exact: true }).fill("25000");
  await form.getByLabel("I reviewed the outstanding work and retained parts.").check();
  await form.getByRole("button", { name: "Save", exact: true }).click();
  const partsReview = page.getByRole("alertdialog");
  await expect(partsReview.getByText(/Retained original carburetor/)).toBeVisible();
  await partsReview.getByRole("button", { name: "Confirm", exact: true }).click();
  await expect(page.getByText("Vehicle sold", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Show costs" }).click();
  await expect(page.getByText("$7,000.00", { exact: true })).toBeVisible();
  await page.goto("/garage");
  await page.getByRole("button", { name: "Former vehicles" }).click();
  await expect(page.getByRole("link", { name: "Ownership test motorcycle" })).toBeVisible();
});

test("attributes an expense while preserving separate project budget, estimate and commitment", async ({
  page,
  request,
}) => {
  const { item, path, headers, session } = await ownershipFixture(request);
  const project = await request.post(`${path}/restoration-projects`, {
    headers,
    data: {
      name: "Fuel system restoration",
      status: "active",
      budgetMinor: 100_000,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(project.ok()).toBeTruthy();
  const { id: projectId } = await project.json();
  const task = await request.post(`${path}/restoration-projects/${projectId}/tasks`, {
    headers,
    data: {
      name: "Overhaul carburetors",
      phase: "work",
      status: "active",
      estimateMinor: 25_000,
      commitmentMinor: 15_000,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(task.ok()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}`);
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await costs.getByRole("button", { name: "Show costs" }).click();
  const projectRow = costs.getByRole("listitem").filter({
    has: page.getByRole("heading", { name: "Fuel system restoration" }),
  });
  await expect(projectRow.getByText("$1,000.00", { exact: true })).toBeVisible();
  await expect(projectRow.getByText("$250.00", { exact: true })).toBeVisible();
  await expect(projectRow.getByText("$150.00", { exact: true })).toHaveCount(2);

  await costs.getByRole("button", { name: "Record expense or credit" }).click();
  const editor = costs.locator("form").filter({
    has: page.getByRole("heading", { name: "Record expense or credit" }),
  });
  await editor.getByLabel("Description", { exact: true }).fill("Replacement gasket");
  await editor.getByLabel("Date", { exact: true }).fill("2025-02-14");
  await editor.getByLabel("Amount", { exact: true }).fill("25.00");
  await editor.getByText("Evidence and links", { exact: true }).click();
  await editor.getByRole("combobox", { name: "Related restoration project", exact: true }).selectOption(projectId);
  await editor.getByRole("button", { name: "Save", exact: true }).click();
  await expect(projectRow.getByText("$25.00", { exact: true })).toBeVisible();
});

test.describe("saved expense conversion precision", () => {
  test.use({ serviceWorkers: "block" });

  for (const currentExponent of [0, 4]) {
    test(`preserves the original conversion when the collection uses ${currentExponent} decimal places`, async ({
      page,
      request,
    }) => {
      const { item, path, headers, session } = await ownershipFixture(request);
      const expenses = `${path}/ownership-costs/expenses`;
      const create = await request.post(expenses, {
        headers,
        data: {
          requestKey: crypto.randomUUID(),
          date: "2025-01-05",
          title: "Foreign fuel receipt",
          kind: "expense",
          category: "fuel",
          currency: "cad",
          amountMinor: 22550,
          convertedMinor: 19025,
          conversionSource: "Card statement",
        },
      });
      expect(create.ok()).toBeTruthy();
      const original = await create.json();
      expect(original.converted).toEqual({ currency: "usd", currencyExponent: 2, amountMinor: 19025 });
      const expensePath = `${expenses}/${original.id}`;
      const reportPath = `${path}/ownership-costs`;

      // The saved expense remains at its original precision after the currency registry changes.
      await page.route(
        url => url.pathname === reportPath,
        async route => {
          const response = await route.fetch();
          await route.fulfill({
            response,
            json: { ...(await response.json()), currencyExponent: currentExponent },
          });
        }
      );

      await setSessionCookies(page, session);
      await page.goto(`/garage/${item.id}`);
      const costs = page.getByRole("region", { name: "Ownership costs" });
      const report = page.waitForResponse(response => new URL(response.url()).pathname === reportPath);
      await costs.getByRole("button", { name: "Show costs" }).click();
      expect((await (await report).json()).currencyExponent).toBe(currentExponent);
      await costs.getByRole("button", { name: "Edit", exact: true }).click();
      const editor = costs.locator("form").filter({
        has: page.getByRole("heading", { name: "Edit expense or credit" }),
      });
      await expect(editor.getByLabel("Confirmed converted amount (USD)", { exact: true })).toHaveValue("190.25");
      const updatedTitle = "Fuel receipt with updated description";
      await editor.getByLabel("Description").fill(updatedTitle);
      const saved = page.waitForResponse(
        response => new URL(response.url()).pathname === expensePath && response.request().method() === "PUT"
      );
      await editor.getByRole("button", { name: "Save", exact: true }).click();
      expect((await saved).ok()).toBeTruthy();
      await expect(costs.getByText(updatedTitle, { exact: true })).toBeVisible();

      const result = await request.get(expensePath, { headers });
      expect(result.ok()).toBeTruthy();
      const stored = await result.json();
      expect(stored.title).toBe(updatedTitle);
      expect(stored.converted).toEqual(original.converted);
      expect(stored.amountMinor).toBe(original.amountMinor);
      expect(stored.currencyExponent).toBe(original.currencyExponent);
    });
  }
});
