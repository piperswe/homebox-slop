import { expect, test, type APIRequestContext } from "../playwright";
import { setSessionCookies } from "./session";
import { choose, offered } from "./form-controls";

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
  await page.goto(`/garage/${item.id}?tab=ownership`);
  await page.getByRole("button", { name: "Show costs" }).press("Enter");
  await page.getByRole("button", { name: "Record expense or credit" }).click();
  const editor = page.locator("form").filter({
    has: page.getByRole("heading", { name: "Record expense or credit" }),
  });
  await choose(editor.getByRole("combobox", { name: "Category", exact: true }), "fuel");
  await editor.getByLabel("Description").fill("Fuel receipt");
  await editor.getByLabel("Date", { exact: true }).fill("2025-01-05");
  await editor.getByLabel("Amount", { exact: true }).fill("60.25");
  await editor.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Fuel receipt", { exact: true })).toBeVisible();
  const costs = page.getByRole("region", { name: "Ownership costs" });
  await costs.getByLabel("Year", { exact: true }).fill("2025");
  await choose(costs.getByRole("combobox", { name: "Category", exact: true }), "fuel");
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
  await expect(preview.getByText("Inspect vehicle", { exact: true })).toBeVisible();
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
  await page.goto(`/garage/${item.id}?tab=ownership`);
  await page.getByRole("button", { name: "Show costs" }).click();
  await page.getByRole("button", { name: "Record sale or other disposal", exact: true }).click();
  const form = page.locator("form").filter({
    has: page.getByRole("heading", { name: "Record sale or other disposal", exact: true }),
  });
  await expect(form.getByRole("heading", { name: "Review pending work and retained parts" })).toBeVisible();
  await expect(form.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  await form.getByLabel("Date", { exact: true }).fill("2025-09-01");
  await form.getByLabel("Proceeds (USD)", { exact: true }).fill("25000");
  // The review is required of the form itself, not only by its Save button.
  const unmet = () =>
    form.evaluate((form: HTMLFormElement) =>
      [...form.elements].filter(e => !(e as HTMLInputElement).validity.valid).map(e => (e as HTMLInputElement).name)
    );
  expect(await unmet()).toEqual(["review-sale"]);
  await form.getByLabel("I’ve reviewed pending work and retained parts.").check();
  expect(await unmet()).toEqual([]);
  await form.getByRole("button", { name: "Save", exact: true }).click();
  const partsReview = page.getByRole("alertdialog");
  await expect(partsReview.getByText(/Retained original carburetor/)).toBeVisible();
  await partsReview.getByRole("button", { name: "Record sale", exact: true }).click();
  await page.getByRole("tab", { name: "More", exact: true }).click();
  await expect(page.getByText("Vehicle sold", { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Ownership", exact: true }).click();
  await expect(page.getByText("$7,000.00", { exact: true })).toBeVisible();
  await page.goto("/garage");
  await page.getByRole("button", { name: "No longer owned" }).click();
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
  await page.goto(`/garage/${item.id}?tab=ownership`);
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
  await choose(editor.getByRole("combobox", { name: "Related restoration project", exact: true }), projectId);
  await editor.getByRole("button", { name: "Save", exact: true }).click();
  await expect(projectRow.getByText("$25.00", { exact: true })).toBeVisible();
});

test.describe("credit visit selection", () => {
  test.use({ serviceWorkers: "block" });

  test("links a credit to an older visit and retains the link when editing", async ({ page, request }) => {
    test.setTimeout(60_000);
    const { item, path, headers, session } = await ownershipFixture(request);
    const oldVisit = "Original project service";
    let oldVisitId = "";
    for (let index = 0; index < 32; index++) {
      const visit = await request.post(`${path}/visits`, {
        headers,
        data: {
          title: index === 0 ? oldVisit : `Later visit ${index}`,
          date: new Date(Date.UTC(2025, 0, index + 1)).toISOString().slice(0, 10),
          payer: "current_owner",
          costKind: index === 0 ? "actual" : "no_charge",
          currency: "usd",
          totalMinor: index === 0 ? 50000 : 0,
          requestKey: crypto.randomUUID(),
          lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
        },
      });
      expect(visit.ok(), await visit.text()).toBeTruthy();
      if (index === 0) oldVisitId = (await visit.json()).id;
    }
    const projectTitle = "Restore fuel system";
    const project = await request.post(`${path}/restoration-projects`, {
      headers,
      data: { name: projectTitle, status: "active", requestKey: crypto.randomUUID() },
    });
    expect(project.ok(), await project.text()).toBeTruthy();
    const { id: projectId } = await project.json();
    const task = await request.post(`${path}/restoration-projects/${projectId}/tasks`, {
      headers,
      data: {
        name: "Inspection",
        phase: "work",
        status: "completed",
        progress: 100,
        visitId: oldVisitId,
        requestKey: crypto.randomUUID(),
      },
    });
    expect(task.ok(), await task.text()).toBeTruthy();

    const staleScopes = [{ groupId: crypto.randomUUID() }, { itemId: crypto.randomUUID() }];
    await page.route(
      url =>
        url.pathname === `${path}/service-history` &&
        url.searchParams.has("cursor") &&
        url.searchParams.get("historicalCursor") === "ffffffff-ffff-ffff-ffff-ffffffffffff",
      async route => {
        const scope = staleScopes.shift();
        if (!scope) return route.continue();
        const response = await route.fetch();
        await route.fulfill({ response, json: { ...(await response.json()), ...scope } });
      }
    );
    await setSessionCookies(page, session);
    await page.goto(`/garage/${item.id}?tab=ownership`);
    const costs = page.getByRole("region", { name: "Ownership costs" });
    await costs.getByRole("button", { name: "Show costs" }).click();
    await costs.getByRole("button", { name: "Record expense or credit" }).click();
    const editor = costs.locator("form").filter({
      has: page.getByRole("heading", { name: /expense or credit/ }),
    });
    await choose(editor.getByRole("combobox", { name: "Expense type" }), "credit");
    await editor.getByText("Evidence and links", { exact: true }).click();
    const selector = editor.getByRole("combobox", { name: "Related service visit" });
    const loadOlder = editor.getByRole("button", { name: "Load older service records" });
    const visits = () => offered(selector, "label");
    const oldOption = expect.stringContaining(oldVisit);
    await expect(loadOlder).toBeVisible();
    await expect.poll(visits).toHaveLength(31);
    expect(await visits()).not.toContainEqual(oldOption);
    await loadOlder.click();
    const retry = editor.getByRole("button", { name: "Try again", exact: true });
    await expect(retry).toBeVisible();
    expect(await visits()).not.toContainEqual(oldOption);
    await retry.click();
    await expect(retry).toBeVisible();
    expect(await visits()).not.toContainEqual(oldOption);
    await retry.click();
    await expect.poll(visits).toContainEqual(oldOption);
    expect(staleScopes).toHaveLength(0);
    await expect.poll(visits).toHaveLength(33);
    await expect(loadOlder).toHaveCount(0);
    await choose(selector, oldVisitId);
    const creditTitle = "Reimbursement for older service";
    await editor.getByLabel("Description").fill(creditTitle);
    await editor.getByLabel("Date", { exact: true }).fill("2025-02-05");
    await editor.getByLabel("Amount", { exact: true }).fill("40.00");
    const expenses = `${path}/ownership-costs/expenses`;
    const saving = page.waitForResponse(
      response => new URL(response.url()).pathname === expenses && response.request().method() === "POST"
    );
    await editor.getByRole("button", { name: "Save", exact: true }).click();
    const saved = await saving;
    expect(saved.ok()).toBeTruthy();
    const credit = await saved.json();
    expect(credit.creditVisitId).toBe(oldVisitId);
    expect(credit.projectId).toBeUndefined();
    const projectRow = costs.getByRole("listitem").filter({
      has: page.getByRole("heading", { name: projectTitle }),
    });
    await expect(projectRow.getByText("$460.00", { exact: true })).toBeVisible();

    await costs.getByRole("listitem").filter({ hasText: creditTitle }).getByRole("button", { name: "Edit" }).click();
    await editor.getByText("Evidence and links", { exact: true }).click();
    await expect(loadOlder).toBeVisible();
    await expect(selector).toHaveAttribute("data-value", oldVisitId);
    await expect(selector).toHaveText("Currently linked record");
    await editor.getByLabel("Description").fill("Reimbursement after review");
    await editor.getByRole("button", { name: "Save", exact: true }).click();
    await expect(costs.getByText("Reimbursement after review", { exact: true })).toBeVisible();
    const stored = await request.get(`${expenses}/${credit.id}`, { headers });
    expect(stored.ok()).toBeTruthy();
    expect((await stored.json()).creditVisitId).toBe(oldVisitId);
    await expect(projectRow.getByText("$460.00", { exact: true })).toBeVisible();
  });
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
      await page.goto(`/garage/${item.id}?tab=ownership`);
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

test("records, corrects and clears a vehicle disposition without inventing dates or proceeds", async ({
  page,
  request,
}) => {
  const { item, path, headers, session } = await ownershipFixture(request);
  await page.setViewportSize({ width: 390, height: 844 });
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=ownership`);
  await page.getByRole("button", { name: "Show costs" }).click();
  await page.getByRole("button", { name: "Record sale or other disposal" }).click();
  const edit = page.locator("form").filter({ has: page.getByRole("heading", { name: /sale or (other )?disposal$/ }) });
  const activity = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Recent activity", exact: true }) });
  await choose(edit.getByLabel("Disposition type"), "gift");
  await choose(edit.getByLabel("Date precision"), "unknown");
  await expect(edit.getByLabel("Date", { exact: true })).toHaveCount(0);
  await edit.getByLabel("Proceeds (USD)").fill("0");
  await edit.getByLabel("Source notes").fill("Donation receipt without a date");
  await edit.getByText("I’ve reviewed pending work and retained parts.").click();
  await edit.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("tab", { name: "More", exact: true }).click();
  await expect(activity.getByText("Date unknown", { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Ownership", exact: true }).click();
  const saved = await (await request.get(`${path}/ownership-costs`, { headers })).json();
  expect(saved.disposition).toMatchObject({ kind: "gift", precision: "unknown", proceeds: { amountMinor: 0 } });
  expect(saved.disposition.date).toBeUndefined();

  await page.getByRole("button", { name: "Edit sale or disposal" }).click();
  await choose(edit.getByLabel("Date precision"), "month");
  await edit.getByLabel("Date", { exact: true }).fill("2025-02");
  await edit.getByLabel("Proceeds (USD)").clear();
  await edit.getByText("I’ve reviewed pending work and retained parts.").click();
  await edit.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("tab", { name: "More", exact: true }).click();
  await expect(activity.getByText("Feb 2025", { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Ownership", exact: true }).click();
  const corrected = await (await request.get(`${path}/ownership-costs`, { headers })).json();
  expect(corrected.disposition).toMatchObject({
    date: "2025-02",
    precision: "month",
    notes: "Donation receipt without a date",
  });
  expect(corrected.disposition.proceeds).toBeUndefined();

  await page.getByRole("button", { name: "Edit sale or disposal" }).click();
  await choose(edit.getByLabel("Date precision"), "day");
  await edit.getByLabel("Date", { exact: true }).fill("2025-02-03");
  await edit.getByText("I’ve reviewed pending work and retained parts.").click();
  await edit.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("tab", { name: "More", exact: true }).click();
  await expect(activity.getByRole("listitem").getByText("Gifted", { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Ownership", exact: true }).click();

  await page.getByRole("button", { name: "Edit sale or disposal" }).click();
  await edit.getByText("I’ve reviewed pending work and want to clear this disposition.").click();
  await edit.getByRole("button", { name: "Clear disposition" }).click();
  await expect(page.getByRole("button", { name: "Record sale or other disposal" })).toBeVisible();
  const active = await (await request.get(`${path}/vehicle`, { headers })).json();
  expect(active.lifecycle).toBe("active");
});

test("reviews a partial disposition CSV before making the vehicle former", async ({ page, request }) => {
  const { item, path, headers, session } = await ownershipFixture(request);
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=imports`);
  await page.getByRole("button", { name: "Capture documents and mileage" }).click();
  const panel = page.locator("section").filter({
    has: page.getByRole("heading", { name: "Capture documents and mileage" }),
  });
  await choose(panel.getByLabel("Capture type"), "csv");
  await panel.getByLabel("Add original file").setInputFiles({
    name: "partial-disposition.csv",
    mimeType: "text/csv",
    buffer: Buffer.from(
      "kind,date,disposition_type,date_precision,proceeds_minor,notes,source_id\n" +
        "disposition,2023,other,year,,Only the year is recorded,fixture-disposal\n"
    ),
  });
  await panel.getByRole("button", { name: "Save original to item" }).click();
  await expect(panel.getByLabel("Original attachment")).not.toHaveAttribute("data-value", "");
  await panel.getByRole("button", { name: "Check the file" }).click();
  await expect(panel.getByText("Only the year is recorded")).toBeVisible();
  const before = await (await request.get(`${path}/vehicle`, { headers })).json();
  expect(before.lifecycle).toBe("active");
  await panel.getByRole("checkbox", { name: "Import CSV line 2" }).check();
  await panel.getByRole("checkbox", { name: "I’ve reviewed pending work and retained parts." }).check();
  await panel.getByRole("checkbox", { name: "I checked the original, selected item and corrected entries." }).check();
  await panel.getByRole("button", { name: "Confirm selected records" }).click();
  await expect(page.getByText("No longer owned", { exact: true })).toBeVisible();
  const report = await (await request.get(`${path}/ownership-costs`, { headers })).json();
  expect(report.disposition).toMatchObject({
    kind: "other",
    precision: "year",
    date: "2023",
    notes: "Only the year is recorded",
  });
  expect(report.disposition.proceeds).toBeUndefined();
});

test("buyer history omits external links and downloads selected stored originals", async ({ page, request }) => {
  const { item, path, headers, session } = await ownershipFixture(request);
  const link = await request.post(`${path}/attachments/external`, {
    headers,
    data: {
      source_type: "link",
      external_id: "https://example.test/workshop",
      title: "External workshop link",
      attachment_type: "manual",
    },
  });
  expect(link.ok(), await link.text()).toBeTruthy();
  const attachmentId = (await link.json()).attachments[0].id;
  const local = await request.post(`${path}/attachments`, {
    headers,
    multipart: {
      name: "local-service-proof.txt",
      file: { name: "local-service-proof.txt", mimeType: "text/plain", buffer: Buffer.from("Local service proof") },
    },
  });
  expect(local.ok(), await local.text()).toBeTruthy();
  const invalid = await request.post(`${path}/buyer-history/preview`, {
    headers,
    data: { attachmentIds: [attachmentId] },
  });
  expect(invalid.status()).toBe(400);
  expect(await invalid.text()).toContain("external link");
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=ownership`);
  await page.getByRole("button", { name: "Show costs" }).click();
  await page.getByRole("button", { name: "Buyer service history" }).click();
  await page.getByRole("button", { name: "Choose attachments" }).click();
  const chooser = page.getByRole("group", { name: "Attachments to include" });
  const file = chooser.getByRole("checkbox", { name: "local-service-proof.txt" });
  await expect(file).toBeVisible();
  await expect(chooser.getByText("External workshop link")).toHaveCount(0);
  await file.check();
  await page.getByRole("button", { name: "Preview redaction" }).click();
  const download = page.getByRole("button", { name: "Download printable history" });
  await expect(download).toBeVisible();
  const result = page.waitForEvent("download");
  await download.click();
  expect((await result).suggestedFilename()).toBe("service-history.zip");
});

test("requires a fresh sale form when the vehicle changed before checklist loading", async ({ page, request }) => {
  const { item, path, headers, session } = await ownershipFixture(request);
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=ownership`);
  await page.getByRole("button", { name: "Show costs" }).click();
  await expect(page.getByRole("button", { name: "Record sale or other disposal", exact: true })).toBeVisible();

  const version = await (await request.get(`${path}/ownership-costs`, { headers })).json();
  const sale = await request.put(`${path}/ownership-costs/sale`, {
    headers,
    data: {
      date: "2025-09-01",
      amountMinor: 2500000,
      expectedUpdatedAt: version.itemUpdatedAt,
      reviewSale: true,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(sale.ok(), await sale.text()).toBeTruthy();

  await page.getByRole("button", { name: "Record sale or other disposal", exact: true }).click();
  const form = page.locator("form").filter({
    has: page.getByRole("heading", { name: "Record sale or other disposal", exact: true }),
  });
  await expect(form.getByRole("alert")).toContainText("The record changed. Reload it and try again.");
  await expect(form.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  const saved = await (await request.get(`${path}/ownership-costs`, { headers })).json();
  expect(saved.sale.amountMinor).toBe(2500000);
  expect(saved.saleDate).toBe("2025-09-01");
});
