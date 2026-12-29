import { editServiceDetails, expandEditorSection } from "./garage-fixture";
import { expect, test, type APIRequestContext, type Page } from "../playwright";
import type {
  HistoricalService,
  MaintenanceEntryWithDetails,
  ServiceInvoiceView,
  ServiceVisit,
} from "../../lib/api/types/data-contracts";
import { setSessionCookies } from "./session";
import { choose, offered } from "./form-controls";

async function serviceSession(request: APIRequestContext, enabled = true, currency?: string) {
  const email = `garage-service-${crypto.randomUUID()}@example.com`;
  const password = "Garage service browser fixture";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Garage service fixture", email, password },
  });
  expect(registration.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const collection = await (await request.get("/api/v1/groups", { headers })).json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: collection.name, currency: currency ?? collection.currency, garage: { enabled } },
      })
    ).ok()
  ).toBeTruthy();

  return { session, headers };
}

test("reads a complete service record and reveals an invalid collapsed operation when editing", async ({
  page,
  request,
}, testInfo) => {
  const { session, headers } = await serviceSession(request, true, "usd");
  const item = await serviceFixtureItem(request, headers, "2018 Volvo V60");
  const root = "/api/v1/entities/" + item.id;
  const provider = await request.post("/api/v1/garage/providers", {
    headers,
    data: { name: "North Loop Auto", requestKey: crypto.randomUUID() },
  });
  expect(provider.ok(), await provider.text()).toBeTruthy();
  const evidence = await request.post(root + "/attachments/external", {
    headers,
    data: {
      source_type: "link",
      external_id: "https://example.test/volvo-service",
      title: "Workshop receipt",
      attachment_type: "manual",
    },
  });
  expect(evidence.ok(), await evidence.text()).toBeTruthy();
  const attachment = (await evidence.json()).attachments[0];
  const saved = await request.post(root + "/visits", {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      title: "60,000-mile service",
      date: "2025-12-01",
      notes: "Oil and filter changed.\nRecheck the accessory belt next visit.",
      providerId: (await provider.json()).id,
      invoiceNumber: "NL-1842",
      payer: "current_owner",
      costKind: "actual",
      currency: "usd",
      totalMinor: 18500,
      evidence: [{ attachmentId: attachment.id, kind: "receipt" }],
      lines: [
        {
          operationKey: "engine_oil.replace",
          operationRevision: 1,
          answers: { product: { value: "Full synthetic 0W-20" } },
          amountMinor: 10000,
          followUp: true,
        },
        {
          operationKey: "engine_oil_filter.replace",
          operationRevision: 1,
          answers: {},
          partsMinor: 3000,
          laborMinor: 4500,
        },
        {
          operationKey: "receipt.recommendation",
          operationRevision: 1,
          answers: { source_text: { value: "Inspect belt at next service" }, stated_amount: { value: "1250" } },
          relatedLine: { index: 0 },
        },
      ],
    },
  });
  expect(saved.ok(), await saved.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto("/garage/" + item.id + "?tab=service");
  const trigger = page.getByRole("button", { name: "Service details" });
  await trigger.click();
  const details = page.getByRole("dialog", { name: "60,000-mile service" });
  await expect(details.getByRole("heading", { name: "60,000-mile service" })).toBeFocused();
  await expect(details.getByText("North Loop Auto")).toBeVisible();
  await expect(details.getByText("NL-1842")).toBeVisible();
  await expect(details.getByText("$185.00", { exact: true })).toBeVisible();
  await expect(details.getByText("$12.50", { exact: true })).toBeVisible();
  await expect(details.getByText("Full synthetic 0W-20")).toBeVisible();
  await expect(details.getByText("Inspect belt at next service")).toBeVisible();
  await expect(details.getByRole("link", { name: "Workshop receipt" })).toHaveAttribute("href", /garageEvidence=true/);
  await expect(details.getByRole("textbox")).toHaveCount(0);
  const screenshots = process.env.SERVICE_DETAILS_SCREENSHOTS;
  if (screenshots && testInfo.project.name === "chromium") {
    await page.setViewportSize({ width: 1280, height: 960 });
    await page.screenshot({ path: screenshots + "/service-details-desktop.png", animations: "disabled" });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({ path: screenshots + "/service-details-mobile.png", animations: "disabled" });
    await page.setViewportSize({ width: 1280, height: 900 });
  }

  await page.keyboard.press("Escape");
  await expect(details).toHaveCount(0);
  await expect(trigger).toBeFocused();
  await trigger.press("Enter");
  await editServiceDetails(page);
  const editor = page.getByRole("form", { name: "Service visit" });
  await expect(editor.getByLabel("Notes", { exact: true })).toHaveValue(/Oil and filter changed/);
  await expect(editor.getByText("Unallocated amount: $10.00", { exact: true })).toBeVisible();
  if (screenshots && testInfo.project.name === "chromium") {
    await editor.screenshot({ path: screenshots + "/service-edit-desktop.png", animations: "disabled" });
  }
  await editor.getByRole("button", { name: "Add operation", exact: true }).click();
  const newRow = editor.locator('details[id^="service-line-"]').last();
  await expandEditorSection(newRow.locator(":scope > summary"));
  await newRow.locator(":scope > summary").click();
  await expect(newRow).not.toHaveAttribute("open", "");
  await editor.getByRole("button", { name: "Save service record" }).click();
  await expect(newRow).toHaveAttribute("open", "");
  await expect(newRow.getByRole("combobox", { name: "Operation", exact: true })).toBeFocused();
  await editor.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(details).toBeVisible();
  await expect(details.getByText("Full synthetic 0W-20")).toBeVisible();
});

test("reads historical receipt amounts with collection precision and safely undoes reconciliation", async ({
  page,
  request,
}) => {
  const { session, headers } = await serviceSession(request, true, "usd");
  const item = await serviceFixtureItem(request, headers, "Historical service fixture");
  const root = "/api/v1/entities/" + item.id + "/historical-services";
  const created = await request.post(root, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      title: "Service book inspection",
      precision: "month",
      dateFrom: "2025-12-01",
      dateTo: "2025-12-31",
      confidence: "reported",
      provenance: "service_book",
      payer: "previous_owner",
      costKind: "unknown",
      lines: [
        { operationKey: "vehicle.inspect", operationRevision: 1, answers: {} },
        {
          operationKey: "receipt.recommendation",
          operationRevision: 1,
          answers: { stated_amount: { value: "1250" } },
        },
      ],
    },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const history: HistoricalService = await created.json();
  await setSessionCookies(page, session);
  await page.goto("/garage/" + item.id + "?tab=service");
  const trigger = page.getByRole("button", { name: "Service details" });
  const details = page.getByRole("dialog", { name: "Service book inspection" });
  await trigger.click();
  await expect(details.getByText("December 2025", { exact: true })).toBeVisible();
  await expect(details.getByText("$12.50", { exact: true })).toBeVisible();
  await details.getByRole("button", { name: "Close", exact: true }).click();

  const reconciled = await request.post(root + "/" + history.id + "/reconcile", {
    headers,
    data: { date: "2025-12-14", requestKey: crypto.randomUUID(), expectedRevision: history.revision },
  });
  expect(reconciled.ok(), await reconciled.text()).toBeTruthy();
  await page.reload();
  await trigger.click();
  await expect(details.getByRole("button", { name: "Edit", exact: true })).toHaveCount(0);
  await details.getByRole("button", { name: "Service history", exact: true }).click();
  await expect(details.getByText("December 2025")).toBeVisible();
  await details.getByRole("button", { name: "Back to service visit" }).click();
  const undo = details.getByRole("button", { name: "Undo reconciliation" });
  await undo.click();
  const confirm = page.getByRole("alertdialog");
  await confirm.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(undo).toBeVisible();
  await undo.click();
  await confirm.getByRole("button", { name: "Undo reconciliation", exact: true }).click();
  await expect(details).toHaveCount(0);
  await trigger.click();
  await expect(details.getByText("December 2025")).toBeVisible();
  await expect(details.getByRole("button", { name: "Edit", exact: true })).toBeVisible();
});

test("displays structured Maintenance prices in a built-in four-letter currency", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request, true, "slsh");
  const item = await serviceFixtureItem(request, headers, "Somaliland shilling fixture");
  const itemPath = `/api/v1/entities/${item.id}`;
  const legacy = await request.post(`${itemPath}/maintenance`, {
    headers,
    data: { name: "Original entry", completedDate: "2025-12-01", cost: "12.50" },
  });
  expect(legacy.ok(), await legacy.text()).toBeTruthy();
  for (const [costKind, totalMinor] of [
    ["actual", 8251],
    ["estimate", 1520],
  ] as const) {
    const saved = await request.post(`${itemPath}/visits`, {
      headers,
      data: {
        requestKey: crypto.randomUUID(),
        title: `${costKind} maintenance`,
        date: "2025-12-01",
        payer: "current_owner",
        costKind,
        currency: "slsh",
        totalMinor,
      },
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
  }
  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}/maintenance`);
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  await expect(page.getByText("Original entry", { exact: true })).toBeVisible();
  await expect(page.getByText("82.51 SLSH", { exact: true })).toBeVisible();
  await expect(page.getByText("15.20 SLSH", { exact: true })).toBeVisible();
});

for (const recordKind of ["visit", "history"] as const) {
  test(`confirms clearing incompatible line prices from an existing ${recordKind}`, async ({ page, request }) => {
    const { session, headers } = await serviceSession(request);
    const item = await serviceFixtureItem(request, headers, "Clear line price fixture");
    const historical = recordKind === "history";
    const newItem = async (name: string, quantity: number) => {
      const response = await request.post("/api/v1/entities", { headers, data: { name, quantity } });
      expect(response.ok(), await response.text()).toBeTruthy();
      return (await response.json()).id as string;
    };
    const supply = await newItem("Oil for price clearing", 4);
    let physicalTarget: { partId: string; installationId: string } | undefined;
    if (!historical) {
      const partId = await newItem("Oil filter housing", 1);
      const fit = await request.post("/api/v1/garage/installations", {
        headers,
        data: {
          requestKey: crypto.randomUUID(),
          changes: [{ kind: "fit", hostId: item.id, partId, at: { date: "2025-11-01", order: 1 } }],
        },
      });
      expect(fit.ok(), await fit.text()).toBeTruthy();
      physicalTarget = { partId, installationId: (await fit.json()).changes[0].id };
    }
    const path = `/api/v1/entities/${item.id}/${historical ? "historical-services" : "visits"}`;
    const creation = await request.post(path, {
      headers,
      data: {
        requestKey: crypto.randomUUID(),
        title: "Keep priced operation details",
        ...(historical
          ? { precision: "unknown", confidence: "reported", provenance: "invoice" }
          : { date: "2025-12-01" }),
        payer: "current_owner",
        costKind: "actual",
        currency: "usd",
        totalMinor: 8251,
        lines: [
          {
            operationKey: "engine_oil.replace",
            operationRevision: 1,
            amountMinor: 3504,
            notes: "Keep these notes",
            followUp: true,
            answers: { product: { value: "Fixture oil" } },
            stock: [{ itemId: supply, quantity: "1.125", existingPurchase: false }],
          },
          {
            operationKey: "engine_oil_filter.replace",
            operationRevision: 1,
            answers: {},
            partsMinor: 1000,
            laborMinor: 1500,
            discountMinor: -250,
            physicalTarget,
          },
        ],
      },
    });
    expect(creation.ok(), await creation.text()).toBeTruthy();
    const before: HistoricalService | ServiceVisit = await creation.json();
    const recordPath = `${path}/${before.id}`;
    await setSessionCookies(page, session);
    await page.goto(`/garage/${item.id}?tab=service`);
    await page.getByRole("button", { name: "Service details" }).click();
    await editServiceDetails(page);
    const cost = page.getByRole("combobox", { name: "Cost status", exact: true });
    for (const summary of await page.locator('details[id^="service-line-"] > summary').all()) {
      await expandEditorSection(summary);
    }
    const dialog = page.getByRole("alertdialog");
    await cost.selectOption("unknown");
    await expect(dialog).toContainText("Clear all operation prices");
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(cost).toHaveValue("actual");
    await expect(page.getByLabel(/Total \(/)).toHaveValue("82.51");
    await expect(page.getByLabel("Amount", { exact: true }).first()).toHaveValue("35.04");
    await expect(page.getByLabel("Parts", { exact: true }).last()).toHaveValue("10.00");
    await expect(page.getByLabel("Labor", { exact: true }).last()).toHaveValue("15.00");
    await expect(page.getByLabel("Discount (negative amount)", { exact: true }).last()).toHaveValue("-2.50");
    await expect(page.getByRole("textbox", { name: "Quantity used", exact: true })).toHaveValue("1.125");
    await cost.selectOption("unknown");
    await dialog.getByRole("button", { name: "Clear prices", exact: true }).click();
    await expect(cost).toHaveValue("unknown");
    await expect(page.getByLabel("Amount", { exact: true })).toHaveCount(0);
    await expect(page.getByRole("textbox", { name: "Quantity used", exact: true })).toHaveValue("1.125");

    if (!historical) {
      const preview = page.waitForResponse(response => response.url().endsWith(`${recordPath}/preview`));
      await page.getByRole("button", { name: "Preview effects" }).click();
      const response = await preview;
      expect(response.ok(), await response.text()).toBeTruthy();
      const checked: ServiceVisit = await response.json();
      expect(checked.costKind).toBe("unknown");
      expect(checked.lines[0]?.stock).toEqual(before.lines[0]?.stock);
      expect(checked.lines[1]?.physicalTarget).toEqual(physicalTarget);
      expect((await (await request.get(recordPath, { headers })).json()).costKind).toBe("actual");
    }

    const saving = page.waitForResponse(r => r.url().endsWith(recordPath) && r.request().method() === "PUT");
    await page.getByRole("button", { name: "Save service record" }).click();
    const saved = await saving;
    expect(saved.ok(), await saved.text()).toBeTruthy();
    await page.getByRole("button", { name: "Service details" }).click();
    await editServiceDetails(page);
    await expect(cost).toHaveValue("unknown");
    await expandEditorSection(page.locator('details[id^="service-line-"] > summary').first());
    await expect(page.getByLabel("Line notes", { exact: true }).first()).toHaveValue("Keep these notes");
    const reopened = await request.get(recordPath, { headers });
    const after: HistoricalService | ServiceVisit = await reopened.json();
    expect(after.totalMinor ?? null).toBeNull();
    expect(after.costKind).toBe("unknown");
    expect(after.lines).toEqual(
      before.lines.map(({ amountMinor, partsMinor, laborMinor, discountMinor, ...line }) => line)
    );
    expect((await (await request.get(`/api/v1/entities/${supply}`, { headers })).json()).quantity).toBe(2.875);
  });
}

async function serviceFixtureItem(request: APIRequestContext, headers: Record<string, string>, name: string) {
  const item = await (
    await request.post("/api/v1/entities", {
      headers,
      data: { name, quantity: 1, tagIds: [] },
    })
  ).json();
  expect(
    (
      await request.put(`/api/v1/entities/${item.id}/vehicle`, {
        headers,
        data: { kind: "automobile", requestKey: crypto.randomUUID() },
      })
    ).ok()
  ).toBeTruthy();

  return item as { id: string; name: string };
}

async function showCurrencyPrecision(page: Page, itemId: string, currencyExponent: number) {
  // Simulate a change to the configured currency while retaining stored records.
  await page.route(`**/api/v1/entities/${itemId}/service-history`, async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), currencyExponent } });
  });
}

test("fits an inventory part and undoes the fit from the Garage component panel", async ({ page, request }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 390, height: 740 });
  const { session, headers } = await serviceSession(request);
  const host = await serviceFixtureItem(request, headers, "Fitment fixture car");
  const response = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Replacement amplifier", quantity: 1 },
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const part = await response.json();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${host.id}?tab=equipment`);
  const panel = page.getByRole("region", { name: "Components", exact: true });
  await panel.getByRole("button", { name: "Fit existing part" }).click();
  await panel.getByLabel("Search inventory", { exact: true }).fill("Replacement amplifier");
  await choose(panel.getByRole("combobox", { name: "Part", exact: true }), part.id);
  await panel.getByRole("button", { name: "Preview fitment" }).click();
  await expect(panel.getByText("Review the fitment changes before recording them.")).toBeVisible();
  await panel.getByRole("button", { name: "Record fitment" }).click();
  await expect(panel.getByRole("link", { name: "Replacement amplifier" })).toBeVisible();
  await panel.getByRole("button", { name: "Undo fitment change" }).click();
  await panel.getByLabel("Correction reason").fill("Wrong vehicle");
  await panel.getByRole("button", { name: "Preview fitment" }).click();
  await panel.getByRole("button", { name: "Record fitment" }).click();
  await expect(panel.getByText("Undone", { exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();
});

test("retries installation history and keeps selected inventory visible while searching", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request);
  const host = await serviceFixtureItem(request, headers, "Installation picker test vehicle");
  const add = async (name: string) => {
    const response = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
    expect(response.ok(), await response.text()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const amplifier = await add("Fixture amplifier");
  const adapter = await add("Fixture harness adapter");
  const path = `**/api/v1/entities/${host.id}/installations`;
  await page.route(path, route => route.fulfill({ status: 503, json: { error: "Installation list unavailable" } }));
  await setSessionCookies(page, session);
  await page.goto(`/garage/${host.id}?tab=equipment`);
  const panel = page.getByRole("region", { name: "Components", exact: true });
  await expect(panel.getByRole("alert").filter({ hasText: "Could not load the installation history." })).toBeVisible();
  await expect(panel.getByText("No installation history yet.")).toHaveCount(0);
  await page.unroute(path);
  await panel.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(panel.getByText("No installation history yet.")).toBeVisible();
  await expect(panel.getByRole("alert").filter({ hasText: "Could not load the installation history." })).toHaveCount(0);

  await panel.getByRole("button", { name: "Fit existing part" }).click();
  const search = panel.getByLabel("Search inventory", { exact: true });
  const partSelect = panel.getByRole("combobox", { name: "Part", exact: true });
  const adapterSelect = panel.getByRole("combobox", { name: "Adapter item", exact: true });
  await search.fill("Fixture amplifier");
  await choose(partSelect, amplifier);
  await search.fill("Fixture harness adapter");
  await choose(adapterSelect, adapter);
  await expect(partSelect).toHaveAttribute("data-value", amplifier);
  await expect(partSelect).toHaveText("Fixture amplifier");
  await choose(partSelect, adapter);
  await expect(adapterSelect).toHaveText("Choose…");
  await expect(partSelect).toHaveAttribute("data-value", adapter);
});

test("pull to refresh reloads Garage components and preserves an open fitment draft", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { session, headers } = await serviceSession(request);
  const host = await serviceFixtureItem(request, headers, "Fitment refresh vehicle");
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Externally fitted amplifier", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const part = await created.json();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${host.id}?tab=equipment`);
  const panel = page.getByRole("region", { name: "Components", exact: true });
  const fitButton = panel.getByRole("button", { name: "Fit existing part" });
  await expect(fitButton).toBeVisible();
  await expect(panel.getByText("No installation history yet.")).toBeVisible();

  const fitted = await request.post("/api/v1/garage/installations", {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      changes: [{ kind: "fit", partId: part.id, hostId: host.id, at: { date: "2025-12-01", order: 1 } }],
    },
  });
  expect(fitted.ok(), await fitted.text()).toBeTruthy();
  const fittedPart = panel.getByRole("link", { name: "Externally fitted amplifier" });
  await expect(fittedPart).toHaveCount(0);

  const pullToRefresh = () =>
    page
      .locator("main")
      .first()
      .evaluate(main => {
        window.scrollTo({ top: 0, behavior: "instant" });
        for (const [type, y] of [
          ["touchstart", 300],
          ["touchmove", 500],
          ["touchend", 500],
        ] as const) {
          const event = new Event(type, { bubbles: true });
          Object.defineProperty(event, "touches", { value: [{ clientX: 195, clientY: y }] });
          main.dispatchEvent(event);
        }
      });

  await pullToRefresh();
  await expect(fittedPart).toBeVisible({ timeout: 5000 });
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);

  await fitButton.click();
  const draftSearch = panel.getByLabel("Search inventory", { exact: true });
  await draftSearch.fill("Spare dashboard unit");
  const refresh = page.waitForResponse(
    response => new URL(response.url()).pathname === `/api/v1/entities/${host.id}/detail-context`
  );
  await pullToRefresh();
  await refresh;
  await expect(draftSearch).toHaveValue("Spare dashboard unit");
});

test.describe("installation pagination", () => {
  test.use({ serviceWorkers: "block" });

  test("finds an installed service target and removal on the second history page", async ({ page, request }) => {
    const { session, headers } = await serviceSession(request);
    const host = await serviceFixtureItem(request, headers, "Paged service vehicle");
    const created = await request.post("/api/v1/entities", {
      headers,
      data: { name: "Later-page fitted component", quantity: 1 },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    const part = await created.json();
    const fit = await request.post("/api/v1/garage/installations", {
      headers,
      data: {
        requestKey: crypto.randomUUID(),
        changes: [{ kind: "fit", partId: part.id, hostId: host.id, at: { date: "2025-12-01", order: 1 } }],
      },
    });
    expect(fit.ok(), await fit.text()).toBeTruthy();
    const installation = (await fit.json()).changes[0];
    await setSessionCookies(page, session);
    await page.goto(`/garage/${host.id}?tab=equipment`);
    await expect(page.getByRole("link", { name: "Later-page fitted component" })).toBeVisible();
    await page.getByRole("tab", { name: "Service", exact: true }).click();
    await page.getByRole("button", { name: "Log service visit" }).click();
    await page.getByRole("button", { name: "Add operation" }).click();
    await choose(page.getByRole("combobox", { name: "Operation", exact: true }), "vehicle.inspect");

    const cursor = crypto.randomUUID();
    const closed = Array.from({ length: 30 }, () => ({
      ...installation,
      id: crypto.randomUUID(),
      end: { date: "2025-12-02", order: 1 },
    }));
    let requests = 0;
    await page.route(
      url => url.pathname === `/api/v1/entities/${host.id}/installations`,
      async route => {
        requests++;
        await route.fulfill({
          json:
            new URL(route.request().url()).searchParams.get("cursor") === cursor
              ? { installations: [installation] }
              : { installations: closed, nextCursor: cursor },
        });
      }
    );
    await page.getByText("Parts and supplies", { exact: true }).click();
    const target = page.getByRole("combobox", { name: "Installed part serviced", exact: true });
    await choose(target, installation.id);
    await page.getByRole("button", { name: "Add fitment change" }).click();
    await choose(page.getByRole("combobox", { name: "Action", exact: true }), "remove");
    await choose(page.getByRole("combobox", { name: "Part", exact: true }), installation.id);
    const inventory = page.waitForResponse(response => new URL(response.url()).searchParams.get("q") === "No matches");
    await page.getByLabel("Search inventory", { exact: true }).fill("No matches");
    await inventory;
    await expect(target).toHaveAttribute("data-value", installation.id);
    expect(requests).toBe(2);
  });
});

test("corrects a fit and shows confirmed mounted distance through today", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request);
  const host = await serviceFixtureItem(request, headers, "Reading fixture vehicle");
  const addItem = async (name: string) => {
    const result = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
    expect(result.ok(), await result.text()).toBeTruthy();
    return (await result.json()).id as string;
  };
  const part = await addItem("Fixture amplifier");
  const adapter = await addItem("Fixture wiring adapter");
  const meters = `/api/v1/entities/${host.id}/meters`;
  const meterResult = await request.post(meters, {
    headers,
    data: {
      name: "Odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      requestKey: crypto.randomUUID(),
    },
  });
  expect(meterResult.ok(), await meterResult.text()).toBeTruthy();
  const meter = (await meterResult.json()).id as string;
  const day = "2025-12-01";
  const readingResult = await request.post(`${meters}/${meter}/readings`, {
    headers,
    data: { at: { date: day, time: "09:00", order: 1 }, rawValue: "1950", unit: "mi", requestKey: crypto.randomUUID() },
  });
  expect(readingResult.ok(), await readingResult.text()).toBeTruthy();
  const reading = (await readingResult.json()).id as string;

  await setSessionCookies(page, session);
  await page.goto(`/garage/${host.id}?tab=equipment`);
  const panel = page.getByRole("region", { name: "Components", exact: true });
  await panel.getByRole("button", { name: "Fit existing part", exact: true }).click();
  await choose(panel.getByRole("combobox", { name: "Part", exact: true }), part);
  await choose(panel.getByRole("combobox", { name: "Adapter item", exact: true }), adapter);
  await panel.getByLabel("Event date", { exact: true }).fill(day);
  await panel.getByLabel("Local time", { exact: true }).fill("09:00");
  await panel.getByText("Fitment readings", { exact: true }).click();
  await choose(panel.getByRole("combobox", { name: "Host meter", exact: true }), meter);
  await choose(panel.getByRole("combobox", { name: "Confirmed reading", exact: true }), reading);
  await panel.getByRole("button", { name: "Preview fitment", exact: true }).click();
  await panel.getByRole("button", { name: "Record fitment", exact: true }).click();
  await panel.getByRole("button", { name: "Correct fitment", exact: true }).click();
  await expect(panel.getByRole("combobox", { name: "Adapter item", exact: true })).toHaveAttribute(
    "data-value",
    adapter
  );
  await panel.getByLabel("Same-day event order", { exact: true }).fill("2");
  await panel.getByLabel("Correction reason", { exact: true }).fill("Corrected work order");
  await panel.getByRole("button", { name: "Preview fitment", exact: true }).click();
  await panel.getByRole("button", { name: "Record fitment", exact: true }).click();
  await expect(panel.getByRole("button", { name: "Correct fitment", exact: true })).toBeVisible();

  const history = await request.get(`/api/v1/entities/${host.id}/installations`, { headers });
  expect(history.ok(), await history.text()).toBeTruthy();
  expect((await history.json()).installations).toMatchObject([
    {
      partId: part,
      adapterId: adapter,
      start: { date: day, time: "09:00", order: 2 },
      startReadings: [{ meterId: meter, readingId: reading }],
    },
  ]);

  const list = await request.get(meters, { headers });
  expect(list.ok(), await list.text()).toBeTruthy();
  const today = (await list.json()).today as string;
  const latest = await request.post(`${meters}/${meter}/readings`, {
    headers,
    data: { at: { date: today, order: 1 }, rawValue: "2250", unit: "mi", requestKey: crypto.randomUUID() },
  });
  expect(latest.ok(), await latest.text()).toBeTruthy();
  await panel.getByRole("link", { name: "Fixture amplifier", exact: true }).click();
  await expect(page).toHaveURL(`/item/${part}?tab=equipment`);
  await page.getByRole("button", { name: "Confirmed mounted usage", exact: true }).click();
  await expect(page.getByText("300 mi", { exact: false })).toBeVisible();
  await expect(page.getByText(`Through ${today}`, { exact: true })).toBeVisible();
});

test("attributes backdated work to a transferred part on the original host", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request);
  const host = await serviceFixtureItem(request, headers, "Original host");
  const destination = await serviceFixtureItem(request, headers, "Transfer destination");
  const addPart = async (name: string) => {
    const result = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
    expect(result.ok(), await result.text()).toBeTruthy();
    return (await result.json()).id as string;
  };
  const part = await addPart("Transferred amplifier");
  const voided = await addPart("Mistaken component");
  const change = async (body: object) => {
    const result = await request.post("/api/v1/garage/installations", {
      headers,
      data: { requestKey: crypto.randomUUID(), ...body },
    });
    expect(result.ok(), await result.text()).toBeTruthy();
    return result.json();
  };
  const fitDay = { date: "2025-12-01", order: 1 };
  const fit = await change({ changes: [{ kind: "fit", partId: part, hostId: host.id, at: fitDay }] });
  const previous = fit.changes[0];
  await change({
    changes: [
      {
        kind: "transfer",
        partId: part,
        hostId: destination.id,
        installationId: previous.id,
        expectedRevision: previous.revision,
        at: { date: "2025-12-10", order: 1 },
      },
    ],
  });
  const wrongHost = await change({ changes: [{ kind: "fit", partId: host.id, hostId: destination.id, at: fitDay }] });
  const mistake = await change({ changes: [{ kind: "fit", partId: voided, hostId: host.id, at: fitDay }] });
  await change({ undoOfId: mistake.id, reason: "Part never mounted" });

  await setSessionCookies(page, session);
  await page.goto(`/garage/${host.id}?tab=service`);
  await page.getByRole("button", { name: "Log service visit" }).click();
  await page.getByLabel("Title", { exact: true }).fill("Amplifier inspection before transfer");
  await page.getByRole("button", { name: "Add operation" }).click();
  await choose(page.getByRole("combobox", { name: "Operation", exact: true }), "vehicle.inspect");
  const day = page.getByLabel("Completed date", { exact: true });
  await day.fill("2025-12-05");
  await page.getByText("Parts and supplies", { exact: true }).click();
  const target = page.getByRole("combobox", { name: "Installed part serviced", exact: true });
  await choose(target, previous.id);
  const targets = await offered(target);
  expect(targets).toContain(previous.id);
  expect(targets).not.toContain(wrongHost.changes[0].id);
  expect(targets).not.toContain(mistake.changes[0].id);
  await day.fill("2025-12-11");
  await expect(
    page.getByText("This part was not installed in the selected position on the service date.")
  ).toBeVisible();
  await day.fill("2025-12-10");
  await expect(
    page.getByText("This part was not installed in the selected position on the service date.")
  ).toBeHidden();
  await expect(target).toHaveAttribute("data-value", previous.id);
  await page.getByRole("button", { name: "Add fitment change" }).click();
  await choose(page.getByRole("combobox", { name: "Action", exact: true }), "remove");
  expect(await offered(page.getByRole("combobox", { name: "Part", exact: true }))).toEqual([""]);
  await page.getByRole("button", { name: "Remove fitment change" }).click();
  const preview = page.waitForResponse(response => response.url().endsWith("/visits/preview"));
  await page.getByRole("button", { name: "Preview effects" }).click();
  expect((await preview).ok()).toBeTruthy();
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(target).toHaveCount(0);
  await expect(page.getByText("Amplifier inspection before transfer", { exact: true })).toHaveCount(0);
});

test("logs a detailed visit on a phone and opens the same visit from Maintenance", async ({ page, request }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 360, height: 740 });
  const { session, headers } = await serviceSession(request);
  const item = await serviceFixtureItem(request, headers, "Service fixture vehicle");

  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=service`);

  // Only mounted panels need to reconcile a committed service visit.
  for (const name of ["Usage", "Equipment", "Issues", "Service"]) {
    await page.getByRole("tab", { name, exact: true }).click();
    await expect(page.getByRole("tabpanel", { name, exact: true })).toBeVisible();
  }

  await page.getByRole("button", { name: "Log service visit" }).click();
  await page.getByLabel("Title", { exact: true }).fill("Oil service fixture");
  await page.getByRole("button", { name: "Add operation" }).click();
  await choose(page.getByRole("combobox", { name: "Operation", exact: true }), "engine_oil.replace");
  const preview = page.waitForResponse(response => response.url().endsWith("/visits/preview"));
  await page.getByRole("button", { name: "Preview effects" }).click();
  expect((await preview).ok()).toBeTruthy();
  const dependencyPaths = ["meters", "tire-sets", "installations", "issues"];
  const refreshed = dependencyPaths.map(path =>
    page.waitForResponse(
      response =>
        new URL(response.url()).pathname === `/api/v1/entities/${item.id}/${path}` &&
        response.request().method() === "GET"
    )
  );
  await page.getByRole("button", { name: "Save service record" }).click();
  for (const response of await Promise.all(refreshed)) expect(response.ok()).toBeTruthy();
  await expect(page.getByText("Oil service fixture", { exact: true }).first()).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();

  await page.goto(`/item/${item.id}/maintenance`);
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  await expect(page.getByText("Oil service fixture", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Service details" }).click();
  const detail = page.getByRole("dialog", { name: "Oil service fixture" });
  await expect(detail.getByRole("heading", { name: "Work performed" })).toBeVisible();
  await expect(detail.getByRole("textbox")).toHaveCount(0);

  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto("/maintenance");
  await page.getByRole("button", { name: "Completed", exact: true }).click();
  const detailsLink = page.getByRole("link", { name: "Service details" });
  const target = new URL((await detailsLink.getAttribute("href"))!, page.url());
  await detailsLink.click();
  await editServiceDetails(page);
  await expect(page.getByLabel("Title", { exact: true })).toHaveValue("Oil service fixture");

  const visitPath = new URL(page.url()).pathname;
  const visitId = target.searchParams.get("visit");
  await expect(page).toHaveURL(url => url.pathname === "/item/" + item.id && url.search === "?tab=service");
  expect(visitId).toBeTruthy();
  const deletePath = `/api/v1/entities/${item.id}/visits/${visitId}`;
  await page.evaluate(path => {
    const fetch = window.fetch;
    window.fetch = async (input, init) => {
      const response = await fetch.call(window, input, init);
      const url = new URL(input instanceof Request ? input.url : input, window.location.href);
      if (init?.method === "DELETE" && url.pathname === path) {
        window.fetch = fetch;
        const release = new Promise<void>(resolve => {
          window.addEventListener("release-service-deletion", () => resolve(), { once: true });
        });
        document.documentElement.dataset.serviceDeleteStatus = String(response.status);
        await release;
      }
      return response;
    };
  }, deletePath);
  const deleteStatus = page.locator("html");
  try {
    await page.getByRole("button", { name: "Delete service record", exact: true }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete service record" }).click();
    await expect(deleteStatus).toHaveAttribute("data-service-delete-status", "204");
    await page.getByRole("link", { name: "Locations", exact: true }).first().click();
    await expect(page).toHaveURL(url => url.pathname === "/locations");
    await expect(deleteStatus).toHaveAttribute("data-service-delete-status", "204");
    await page.evaluate(() => window.dispatchEvent(new Event("release-service-deletion")));
    await expect(page.waitForURL(url => url.pathname === visitPath, { timeout: 1500 })).rejects.toThrow();
    await expect(page).toHaveURL(url => url.pathname === "/locations");
  } finally {
    if (!page.isClosed()) await page.evaluate(() => window.dispatchEvent(new Event("release-service-deletion")));
  }
});

test("keeps visit and line prices when editing a record saved at the previous currency precision", async ({
  page,
  request,
}) => {
  const { session, headers } = await serviceSession(request);
  const item = await serviceFixtureItem(request, headers, "Visit price precision");
  const visits = `/api/v1/entities/${item.id}/visits`;
  const creation = await request.post(visits, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      title: "Visit before precision change",
      date: "2025-12-01",
      payer: "current_owner",
      costKind: "actual",
      currency: "usd",
      totalMinor: 8251,
      lines: [{ operationKey: "engine_oil.replace", operationRevision: 1, amountMinor: 3504 }],
    },
  });
  expect(creation.ok(), await creation.text()).toBeTruthy();
  const visit: ServiceVisit = await creation.json();
  const path = `${visits}/${visit.id}`;
  await showCurrencyPrecision(page, item.id, 1);
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=service`);
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  await expect(page.getByLabel(/Total \(/)).toHaveValue("82.51");
  await expect(page.getByLabel("Amount", { exact: true })).toHaveValue("35.04");
  await page.getByLabel("Title", { exact: true }).fill("Visit after precision change");
  const saving = page.waitForResponse(r => r.url().endsWith(path) && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save service record" }).click();
  const save = await saving;
  expect(save.ok(), await save.text()).toBeTruthy();
  const saved: ServiceVisit = await save.json();
  expect(saved.currencyExponent).toBe(2);
  expect(saved.totalMinor).toBe(8251);
  expect(saved.lines[0]).toMatchObject({ id: visit.lines[0]?.id, amountMinor: 3504 });

  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  await expect(page.getByLabel(/Total \(/)).toHaveValue("82.51");
  await expect(page.getByLabel("Amount", { exact: true })).toHaveValue("35.04");
  const maintenance = await request.get(`/api/v1/entities/${item.id}/maintenance?status=completed`, { headers });
  expect(maintenance.ok(), await maintenance.text()).toBeTruthy();
  const entries: MaintenanceEntryWithDetails[] = await maintenance.json();
  expect(Number(entries.find(entry => entry.serviceVisitId === visit.id)?.cost)).toBe(82.51);
});

test("edits allocated operations and retains visit links when correcting the invoice split", async ({
  page,
  request,
}) => {
  test.setTimeout(60_000);
  const { session, headers } = await serviceSession(request);
  const first = await serviceFixtureItem(request, headers, "First invoice vehicle");
  const second = await serviceFixtureItem(request, headers, "Second invoice vehicle");
  const roleFor = async (item: typeof first, name: string, position: string) => {
    const result = await request.post(`/api/v1/entities/${item.id}/equipment-roles`, {
      headers,
      data: { name, position, component: "brake_pad", requestKey: crypto.randomUUID() },
    });
    expect(result.ok(), await result.text()).toBeTruthy();
    return (await result.json()).id as string;
  };
  const frontBrake = await roleFor(first, "First vehicle front brakes", "front");
  const rearBrake = await roleFor(second, "Second vehicle rear brakes", "rear");
  const date = "2025-12-01";

  await setSessionCookies(page, session);
  await page.goto(`/garage/${first.id}?tab=service`);
  await page.getByRole("button", { name: "Shared invoice", exact: true }).click();
  await page.getByLabel(/Total \(/).fill("295");
  const one = page.getByRole("group", { name: "Allocation 1", exact: true });
  const two = page.getByRole("group", { name: "Allocation 2", exact: true });
  await one.getByLabel("Title", { exact: true }).fill("First allocated service");
  await one.getByLabel("Completed date").fill(date);
  await one.getByLabel("Amount", { exact: true }).fill("180");
  await two.getByRole("combobox", { name: "Item", exact: true }).selectOption(second.id);
  await two.getByLabel("Title", { exact: true }).fill("Second allocated service");
  await two.getByLabel("Completed date").fill(date);
  await two.getByLabel("Amount", { exact: true }).fill("115");

  for (const [row, itemId, owned, foreign] of [
    [one, first.id, frontBrake, rearBrake],
    [two, second.id, rearBrake, frontBrake],
  ] as const) {
    await row.getByRole("button", { name: "Add operation" }).click();
    await choose(row.getByRole("combobox", { name: "Operation", exact: true }), "brake_pad.replace");
    const picker = row.getByRole("combobox", { name: "Component role" });
    const roles = await offered(picker);
    expect(roles).toContain(owned);
    expect(roles).not.toContain(foreign);
    await choose(picker, owned);
    await row.getByLabel("Amount", { exact: true }).last().fill("25.04");
    const suggestionResponse = page.waitForResponse(response => {
      const url = new URL(response.url());
      return (
        url.pathname.endsWith(`/entities/${itemId}/service-operations/answers`) &&
        url.searchParams.get("roleId") === owned
      );
    });
    await row.getByRole("button", { name: "Find previous answers" }).click();
    expect((await suggestionResponse).ok()).toBeTruthy();
  }
  const invoiceResponse = page.waitForResponse(
    response => response.url().endsWith("/garage/service-invoices") && response.request().method() === "POST"
  );
  await page.getByRole("button", { name: "Save service record" }).click();
  const createdResponse = await invoiceResponse;
  expect(createdResponse.ok(), await createdResponse.text()).toBeTruthy();
  const created: ServiceInvoiceView = await createdResponse.json();
  const visit = created.visits.find(v => v.itemId === first.id)!;
  expect(visit.lines[0]?.definition.effect).toBe("component_replaced");
  expect(visit.lines[0]?.roleId).toBe(frontBrake);
  expect(created.visits.find(v => v.itemId === second.id)?.lines[0]?.roleId).toBe(rearBrake);

  // Add independent visit references so subsequent form edits verify that both survive.
  const meters = `/api/v1/entities/${first.id}/meters`;
  const meterResult = await request.post(meters, {
    headers,
    data: {
      name: "Odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      requestKey: "invoice-fixture-meter",
    },
  });
  expect(meterResult.ok(), await meterResult.text()).toBeTruthy();
  const meter = await meterResult.json();
  const readingResult = await request.post(`${meters}/${meter.id}/readings`, {
    headers,
    data: {
      at: { date, order: 1 },
      rawValue: "1950",
      unit: "mi",
      requestKey: "invoice-fixture-reading",
    },
  });
  expect(readingResult.ok(), await readingResult.text()).toBeTruthy();
  const reading = await readingResult.json();
  const attachment = await request.post(`/api/v1/entities/${first.id}/attachments/external`, {
    headers,
    data: {
      source_type: "link",
      external_id: "https://example.test/brake-record",
      title: "Brake receipt",
      attachment_type: "manual",
    },
  });
  expect(attachment.ok(), await attachment.text()).toBeTruthy();
  const original = (await attachment.json()).attachments[0].id;
  const invoicePath = `/api/v1/garage/service-invoices/${created.id}`;
  const seeded = await request.put(invoicePath, {
    headers,
    data: {
      ...created,
      expectedRevision: created.revision,
      requestKey: "invoice-visit-refs",
      items: created.visits.map(v => ({
        itemId: v.itemId,
        visitId: v.id,
        visit: {
          ...v,
          expectedRevision: v.revision,
          lines: v.lines.map(line => ({ ...line, lineId: line.id })),
          reading: v.id === visit.id ? { readingId: reading.id } : undefined,
          evidence: v.id === visit.id ? [{ attachmentId: original, kind: "receipt" }] : [],
        },
      })),
    },
  });
  expect(seeded.ok(), await seeded.text()).toBeTruthy();

  await showCurrencyPrecision(page, first.id, 1);
  await page.goto(`/garage/${first.id}?tab=service`);
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  const index = created.visits.findIndex(v => v.id === visit.id);
  const target = page.getByRole("group", { name: `Allocation ${index + 1}`, exact: true });
  await expect(page.getByLabel(/Total \(/)).toHaveValue("295.00");
  await expect(target.getByLabel("Amount", { exact: true }).first()).toHaveValue("180.00");
  await expandEditorSection(target.locator('details[id^="service-line-"] > summary').first());
  for (const summary of await target.locator('details[id^="service-line-"] > summary').all()) {
    await expandEditorSection(summary);
  }
  await expect(target.getByLabel("Amount", { exact: true }).last()).toHaveValue("25.04");
  await target.getByLabel("Line notes", { exact: true }).fill("Retained line with revised notes");
  const editedResponse = page.waitForResponse(
    response => response.url().endsWith(invoicePath) && response.request().method() === "PUT"
  );
  await page.getByRole("button", { name: "Save service record" }).click();
  const edit = await editedResponse;
  expect(edit.ok(), await edit.text()).toBeTruthy();
  const edited: ServiceInvoiceView = await edit.json();
  const editedVisit = edited.visits.find(v => v.id === visit.id)!;
  expect(edited).toMatchObject({ currencyExponent: 2, totalMinor: 29500 });
  expect(editedVisit.totalMinor).toBe(18000);
  expect(editedVisit.lines[0]?.id).toBe(visit.lines[0]?.id);
  expect(editedVisit.lines[0]?.amountMinor).toBe(2504);
  expect(editedVisit.lines[0]?.notes).toBe("Retained line with revised notes");
  expect(editedVisit.reading?.id).toBe(reading.id);
  expect(editedVisit.evidence.map(link => link.attachmentId)).toEqual([original]);
  // The HTTP response precedes Vue closing the prior editor and refreshing the list.
  await expect(page.getByRole("button", { name: "Save service record", exact: true })).toHaveCount(0);

  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  await expect(page.getByLabel(/Total \(/)).toHaveValue("295.00");
  // The form follows the server order, which is stable across edits.
  for (const [i, v] of edited.visits.entries()) {
    const allocation = page.getByRole("group", { name: `Allocation ${i + 1}`, exact: true });
    await expandEditorSection(page.locator('details[id^="service-allocation-"] > summary').nth(i));
    await allocation
      .getByLabel("Amount", { exact: true })
      .first()
      .fill(v.id === visit.id ? "185" : "110");
  }
  const correctedResponse = page.waitForResponse(
    response => response.url().endsWith(invoicePath) && response.request().method() === "PUT"
  );
  await page.getByRole("button", { name: "Save service record" }).click();
  const correction = await correctedResponse;
  expect(correction.ok(), await correction.text()).toBeTruthy();
  const corrected: ServiceInvoiceView = await correction.json();
  const correctedVisit = corrected.visits.find(v => v.id === visit.id)!;
  expect(correctedVisit.totalMinor).toBe(18500);
  expect(correctedVisit.lines).toEqual(editedVisit.lines);
  expect(correctedVisit.evidence).toEqual(editedVisit.evidence);
  expect(correctedVisit.reading).toEqual(editedVisit.reading);
  // The HTTP response precedes Vue closing the prior editor and refreshing the list.
  await expect(page.getByRole("button", { name: "Save service record", exact: true })).toHaveCount(0);
  // Only the adaptive service feed has a clickable amount on the visit row.
  await expect(page.getByRole("button", { name: "$185.00", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  const correctedIndex = corrected.visits.findIndex(v => v.id === visit.id);
  const readingAllocation = page.getByRole("group", { name: `Allocation ${correctedIndex + 1}`, exact: true });
  await expect(readingAllocation.getByLabel("Amount", { exact: true }).first()).toHaveValue("185.00");
  const keepReading = readingAllocation.getByRole("checkbox", { name: "Keep the linked reading" });
  await expect(keepReading).toBeChecked();
  // Keeping a linked reading while changing its date must be explicitly refused.
  await readingAllocation.getByLabel("Completed date").fill("2025-12-02");
  await page.getByRole("button", { name: "Save service record", exact: true }).click();
  await expect(page.getByRole("alert").filter({ hasText: "Uncheck Keep the linked reading" })).toBeVisible();
  await keepReading.uncheck();
  const unlinkSave = page.waitForResponse(
    response => response.url().endsWith(invoicePath) && response.request().method() === "PUT"
  );
  await page.getByRole("button", { name: "Save service record", exact: true }).click();
  const unlinked = await unlinkSave;
  expect(unlinked.ok(), await unlinked.text()).toBeTruthy();
  const changed: ServiceInvoiceView = await unlinked.json();
  const changedVisit = changed.visits.find(v => v.id === visit.id)!;
  expect(changedVisit.date).toBe("2025-12-02");
  expect(changedVisit.reading ?? null).toBeNull();
  expect(changedVisit.evidence).toEqual(correctedVisit.evidence);
  expect(changedVisit.lines).toEqual(correctedVisit.lines);
  const readings = await request.get(`${meters}/${meter.id}`, { headers });
  expect(readings.ok(), await readings.text()).toBeTruthy();
  expect((await readings.json()).readings.map((entry: { id: string }) => entry.id)).toContain(reading.id);
});

test.describe("legacy Maintenance east of UTC", () => {
  test.use({ timezoneId: "Australia/Sydney", serviceWorkers: "block" });

  test("completes and filters an entry on the browser's local date", async ({ page, request }) => {
    const { session, headers } = await serviceSession(request, false);
    const item = await request.post("/api/v1/entities", {
      headers,
      data: { name: "Legacy calendar fixture", quantity: 1 },
    });
    expect(item.ok(), await item.text()).toBeTruthy();
    const { id } = await item.json();
    // Pick a local midnight that has already passed on the API server.
    const evening = new Date();
    evening.setUTCHours(21, 0, 0, 0);
    if (evening.getTime() > Date.now()) evening.setUTCDate(evening.getUTCDate() - 1);
    const utcDay = evening.toISOString().slice(0, 10);
    const tomorrowUTC = new Date(evening);
    tomorrowUTC.setUTCDate(tomorrowUTC.getUTCDate() + 1);
    const localDay = tomorrowUTC.toISOString().slice(0, 10);
    const entry = await request.post(`/api/v1/entities/${id}/maintenance`, {
      headers,
      data: { name: "Local completion fixture", scheduledDate: utcDay, cost: "0" },
    });
    expect(entry.ok(), await entry.text()).toBeTruthy();
    await page.clock.setFixedTime(evening);
    await setSessionCookies(page, session);
    await page.goto(`/item/${id}/maintenance`);
    const completed = page.waitForResponse(response =>
      /\/maintenance\/[^/]+\/complete$/.test(new URL(response.url()).pathname)
    );
    await page.getByRole("button", { name: "Complete", exact: true }).click();
    const response = await completed;
    expect(response.ok(), await response.text()).toBeTruthy();
    expect((await response.json()).completedDate).toBe(localDay);
    await expect(page.getByText("Local completion fixture")).toHaveCount(0);
    await page.getByRole("button", { name: "Completed", exact: true }).click();
    await expect(page.getByText("Local completion fixture")).toBeVisible();
    await expect(page.getByRole("button", { name: "Complete", exact: true })).toHaveCount(0);
  });
});

test("changes a package vehicle filter while retaining an unchanged retired step", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request);
  const item = await serviceFixtureItem(request, headers, "Retired service package vehicle");
  const garage = "/api/v1/garage";
  const definition = {
    key: "custom.original-package-check",
    label: "Original workshop check",
    component: "custom",
    category: "custom",
    action: "custom",
    effect: "custom",
  };
  const operation = await request.post(garage + "/operations", {
    headers,
    data: { definition, requestKey: crypto.randomUUID() },
  });
  expect(operation.ok(), await operation.text()).toBeTruthy();
  const original = await request.post(garage + "/service-packages", {
    headers,
    data: {
      name: "Retired-step package",
      steps: [{ operation: definition.key, quantity: 1 }],
      requestKey: crypto.randomUUID(),
    },
  });
  expect(original.ok(), await original.text()).toBeTruthy();
  const pkg = await original.json();
  const retire = await request.post(garage + "/operations", {
    headers,
    data: {
      definition,
      expectedRevision: (await operation.json()).revision,
      retired: true,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(retire.ok(), await retire.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=service`);
  await page.getByRole("button", { name: "Providers, roles and operations", exact: true }).click();
  await page.getByRole("button", { name: "Service packages", exact: true }).click();
  await choose(page.getByRole("combobox", { name: "Service package", exact: true }), pkg.id);
  await page.getByRole("checkbox", { name: "Automobile", exact: true }).check();
  const save = page.waitForResponse(
    response => response.url().endsWith(`${garage}/service-packages/${pkg.id}`) && response.request().method() === "PUT"
  );
  await page.getByRole("button", { name: "Save service package", exact: true }).click();
  const updated = await save;
  expect(updated.ok(), await updated.text()).toBeTruthy();
  const result = await updated.json();
  expect(result.kinds).toEqual(["automobile"]);
  expect(result.steps).toEqual(pkg.steps);
});

test("finds Garage operations by alias and confirms package work alongside a receipt note", async ({
  page,
  request,
}) => {
  const { session, headers } = await serviceSession(request);
  const item = await serviceFixtureItem(request, headers, "Garage catalog fixture");
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=service`);
  await page.getByRole("button", { name: "Log service visit" }).click();
  await page.getByLabel("Title", { exact: true }).fill("Alias, package and receipt");
  await page.getByRole("button", { name: "Add operation" }).click();
  const search = page.getByRole("searchbox", { name: "Search operations", exact: true });
  await search.fill("poly v belt");
  const operation = page.getByRole("combobox", { name: "Operation", exact: true });
  await expect.poll(() => offered(operation)).not.toContain("wiper_blade.replace");
  expect(await offered(operation)).toContain("accessory_belt.replace");
  await choose(operation, "accessory_belt.replace");
  await search.clear();
  const packages = page.getByRole("combobox", { name: "Service package", exact: true });
  const packageKeys = await offered(packages);
  expect(packageKeys).toContain("oil_filter");
  expect(packageKeys).not.toContain("bicycle_tune");
  await choose(packages, "oil_filter");
  await page.getByRole("button", { name: "Add proposed operations" }).click();
  const pending = page.getByRole("checkbox", { name: "Confirm this operation was performed" });
  await expect(pending).toHaveCount(2);
  await pending.first().check();
  await pending.nth(1).check();
  await page.getByRole("button", { name: "Add charge or note" }).click();
  await choose(page.getByRole("combobox", { name: "Charge or note", exact: true }), "receipt.recommendation");
  await page.getByLabel("Original wording", { exact: true }).fill("Rear pads advised");
  const saving = page.waitForResponse(
    response => response.request().method() === "POST" && response.url().endsWith(`/entities/${item.id}/visits`)
  );
  await page.getByRole("button", { name: "Save service record", exact: true }).click();
  const savedResponse = await saving;
  expect(savedResponse.ok(), await savedResponse.text()).toBeTruthy();
  const history = await request.get(`/api/v1/entities/${item.id}/service-history`, { headers });
  expect(history.ok(), await history.text()).toBeTruthy();
  const saved = (await history.json()).visits.find(
    (visit: ServiceVisit) => visit.title === "Alias, package and receipt"
  );
  expect(saved.lines.map((line: ServiceVisit["lines"][number]) => line.operationKey)).toEqual([
    "accessory_belt.replace",
    "engine_oil.replace",
    "engine_oil_filter.replace",
    "receipt.recommendation",
  ]);
});

test.describe("invoice receipt request races", () => {
  // These fixtures intercept actual browser requests. A claiming service
  // worker may bypass page.route, particularly in WebKit.
  test.use({ serviceWorkers: "block" });

  test("keeps the service readable while retrying a shared invoice", async ({ page, request }) => {
    const { session, headers } = await serviceSession(request, true, "usd");
    const first = await serviceFixtureItem(request, headers, "Invoice service truck");
    const second = await serviceFixtureItem(request, headers, "Invoice service trailer");
    const created = await request.post("/api/v1/garage/service-invoices", {
      headers,
      data: {
        requestKey: crypto.randomUUID(),
        number: "TR-024",
        currency: "usd",
        totalMinor: 20000,
        items: [first, second].map((item, index) => ({
          itemId: item.id,
          visit: {
            title: index ? "Trailer inspection" : "Truck inspection",
            date: "2025-12-01",
            payer: "current_owner",
            costKind: "actual",
            currency: "usd",
            totalMinor: 10000,
            lines: [{ operationKey: "vehicle.inspect", operationRevision: 1, answers: {} }],
          },
        })),
      },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    const invoice: ServiceInvoiceView = await created.json();
    await page.route("**/garage/service-invoices/" + invoice.id, route => route.fulfill({ status: 503 }), {
      times: 1,
    });
    await setSessionCookies(page, session);
    await page.goto("/garage/" + first.id + "?tab=service");
    await page.getByRole("button", { name: "Service details" }).click();
    const detail = page.getByRole("dialog", { name: "Truck inspection" });
    await expect(detail.getByRole("heading", { name: "Work performed" })).toBeVisible();
    await expect(detail.getByRole("alert")).toHaveText("Shared invoice details could not be loaded.");
    await detail.getByRole("button", { name: "Retry", exact: true }).click();
    await expect(detail.getByText("$200.00", { exact: true })).toBeVisible();
    await expect(detail.getByRole("link", { name: "Trailer inspection" })).toHaveAttribute(
      "href",
      new RegExp("/item/" + second.id + "/maintenance\\?visit=")
    );
  });

  test("cancels a pending invoice-only receipt-details request without an unhandled watcher error", async ({
    page,
    request,
  }) => {
    const { session, headers } = await serviceSession(request);
    const first = await serviceFixtureItem(request, headers, "Cancelled invoice fixture");
    const released = Promise.withResolvers<void>();
    const finished = Promise.withResolvers<void>();
    let parentRequested = false;
    const errors: string[] = [];
    page.on("pageerror", error => errors.push(error.message));
    page.on("console", message => {
      if (
        ["warning", "error"].includes(message.type()) &&
        /AbortError|watcher callback|aborted/i.test(message.text())
      ) {
        errors.push(message.text());
      }
    });
    // The parent watcher initiates its read before nested allocation editors,
    // but browser network routing does not guarantee that arrival order.
    await page.addInitScript(() => {
      const fetch = window.fetch.bind(window);
      let marked = false;
      window.fetch = (input, init) => {
        const url = new URL(input instanceof Request ? input.url : String(input), location.href);
        if (!marked && url.pathname === "/api/v1/garage/receipt-details") {
          marked = true;
          const headers = new Headers(init?.headers ?? (input instanceof Request ? input.headers : undefined));
          headers.set("X-HB-Fixture-Invoice-Parent", "1");
          const signal = init?.signal ?? (input instanceof Request ? input.signal : undefined);
          signal?.addEventListener(
            "abort",
            () => {
              document.documentElement.dataset.fixtureInvoiceParentAborted = "true";
            },
            { once: true }
          );
          return fetch(input, { ...init, headers });
        }
        return fetch(input, init);
      };
    });
    await page.route("**/api/v1/garage/receipt-details", async route => {
      if (route.request().headers()["x-hb-fixture-invoice-parent"] !== "1") return route.continue();
      parentRequested = true;
      await released.promise;
      try {
        // Closing the form can cancel this browser request before release.
        await route.continue().catch(() => {});
      } finally {
        finished.resolve();
      }
    });
    try {
      await setSessionCookies(page, session);
      await page.goto(`/garage/${first.id}?tab=service`);
      await page.getByRole("button", { name: "Shared invoice", exact: true }).click();
      await expect.poll(() => parentRequested).toBeTruthy();
      await expect(page.getByRole("heading", { name: "Invoice details" })).toHaveCount(0);
      // All unrelated operation-editor reads finished; only the parent
      // invoice-catalog request is held.
      await expect(page.getByRole("button", { name: "Add operation", exact: true })).toBeEnabled();
      await page.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(page.getByRole("heading", { name: "Shared invoice", exact: true })).toHaveCount(0);
      await expect(page.locator("html")).toHaveAttribute("data-fixture-invoice-parent-aborted", "true");
      released.resolve();
      await finished.promise;
      await page.evaluate(
        () => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
      );
      expect(errors).toEqual([]);
    } finally {
      released.resolve();
    }
  });

  test("replays a committed shared invoice when its receipt catalog loads after the first response is lost", async ({
    page,
    request,
  }) => {
    const { session, headers } = await serviceSession(request, true, "usd");
    const first = await serviceFixtureItem(request, headers, "Replay first allocation");
    const second = await serviceFixtureItem(request, headers, "Replay second allocation");
    const invoicePath = "/api/v1/garage/service-invoices";
    const catalog = Promise.withResolvers<void>();
    let catalogRequests = 0;
    await page.route("**/api/v1/garage/receipt-details", async route => {
      catalogRequests++;
      await catalog.promise;
      await route.continue();
    });
    let committed: ServiceInvoiceView | undefined;
    const bodies: unknown[] = [];
    await page.route(`**${invoicePath}`, async route => {
      if (route.request().method() !== "POST") return route.continue();
      bodies.push(route.request().postDataJSON());
      const response = await route.fetch();
      if (!committed) {
        expect(response.ok(), await response.text()).toBeTruthy();
        committed = await response.json();
        await route.fulfill({ status: 502, json: { error: "Fixture response lost after commit" } });
      } else await route.fulfill({ response });
    });
    try {
      await setSessionCookies(page, session);
      await page.goto(`/garage/${first.id}?tab=service`);
      await page.getByRole("button", { name: "Shared invoice", exact: true }).click();
      await expect.poll(() => catalogRequests).toBeGreaterThan(0);
      await expect(page.getByRole("heading", { name: "Invoice details" })).toHaveCount(0);
      await page.getByLabel(/Total \(/).fill("50");
      const one = page.getByRole("group", { name: "Allocation 1", exact: true });
      const two = page.getByRole("group", { name: "Allocation 2", exact: true });
      await one.getByLabel("Title", { exact: true }).fill("First replay");
      await one.getByLabel("Amount", { exact: true }).fill("20");
      await two.getByRole("combobox", { name: "Item", exact: true }).selectOption(second.id);
      await two.getByLabel("Title", { exact: true }).fill("Second replay");
      await two.getByLabel("Amount", { exact: true }).fill("30");
      const save = page.getByRole("button", { name: "Save service record", exact: true });
      await save.click();
      await expect(page.getByRole("alert").filter({ hasText: "Fixture response lost after commit" })).toBeVisible();
      catalog.resolve();
      await expect(page.getByRole("heading", { name: "Invoice details" })).toBeVisible();
      const replay = page.waitForResponse(
        response => response.url().endsWith(invoicePath) && response.request().method() === "POST" && response.ok()
      );
      await save.click();
      const result = await replay;
      await expect.poll(() => bodies.length).toBe(2);
      expect(bodies[1]).toEqual(bodies[0]);
      expect(result.ok(), await result.text()).toBeTruthy();
      expect((await result.json()).id).toBe(committed?.id);
      const history = await request.get(`/api/v1/entities/${first.id}/service-history`, { headers });
      expect(history.ok()).toBeTruthy();
      const visits: ServiceVisit[] = (await history.json()).visits;
      expect(visits.filter(visit => visit.title === "First replay")).toHaveLength(1);
    } finally {
      catalog.resolve();
    }
  });
});

test("saves invoice-wide printed amounts from input events before blur", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request, true, "usd");
  const first = await serviceFixtureItem(request, headers, "Printed amount first allocation");
  const second = await serviceFixtureItem(request, headers, "Printed amount second allocation");
  const path = "/api/v1/garage/service-invoices";
  const response = await request.post(path, {
    headers,
    data: {
      currency: "usd",
      totalMinor: 1000,
      requestKey: crypto.randomUUID(),
      details: [{ key: "receipt.subtotal_or_printed_tax", answers: { stated_amount: { value: "500" } }, notes: "" }],
      items: [first, second].map(item => ({
        itemId: item.id,
        visit: {
          title: "Printed amount fixture",
          date: "2025-12-01",
          currency: "usd",
          totalMinor: 500,
          payer: "current_owner",
          costKind: "actual",
          lines: [],
        },
      })),
    },
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const invoice: ServiceInvoiceView = await response.json();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${first.id}?tab=service`);
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  const amount = page.getByLabel("Amount as printed", { exact: true });
  await expect(amount).toHaveValue("5.00");
  const putBodies: unknown[] = [];
  page.on("request", submitted => {
    if (submitted.method() === "PUT" && submitted.url().endsWith(`${path}/${invoice.id}`)) {
      putBodies.push(submitted.postDataJSON());
    }
  });
  await amount.fill("5.555");
  await amount.evaluate(input => (input as HTMLInputElement).form!.requestSubmit());
  await expect(page.getByRole("alert").filter({ hasText: "more decimal places" })).toBeVisible();
  expect(putBodies).toHaveLength(0);
  await amount.fill("550");
  // Trigger a reactive update without moving the focus or dispatching change
  // on the amount. Then submit directly, so the blur handler cannot save it.
  await page.getByLabel("Invoice number", { exact: true }).evaluate(input => {
    (input as HTMLInputElement).value = "Fixture reference";
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await expect(amount).toHaveValue("550");
  const saving = page.waitForResponse(
    result => result.url().endsWith(`${path}/${invoice.id}`) && result.request().method() === "PUT"
  );
  await amount.evaluate(input => (input as HTMLInputElement).form!.requestSubmit());
  const saved = await saving;
  expect(saved.ok(), await saved.text()).toBeTruthy();
  expect((await saved.json()).details[0].answers.stated_amount.value).toBe("55000");
  expect(putBodies).toHaveLength(1);
});

test("keeps allocated receipt reference amounts in the shared invoice currency", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request, true, "jpy");
  const first = await serviceFixtureItem(request, headers, "JPY first allocation");
  const second = await serviceFixtureItem(request, headers, "JPY second allocation");
  const invoicePath = "/api/v1/garage/service-invoices";
  const invoiceResponse = await request.post(invoicePath, {
    headers,
    data: {
      currency: "jpy",
      totalMinor: 1000,
      requestKey: crypto.randomUUID(),
      items: [first, second].map((item, index) => ({
        itemId: item.id,
        visit: {
          title: index === 0 ? "JPY receipt" : "Other allocation",
          date: "2025-12-01",
          currency: "jpy",
          totalMinor: 500,
          payer: "current_owner",
          costKind: "actual",
          lines:
            index === 0
              ? [
                  {
                    operationKey: "receipt.subtotal_or_printed_tax",
                    operationRevision: 1,
                    answers: { stated_amount: { value: "500" } },
                    notes: "",
                  },
                ]
              : [],
        },
      })),
    },
  });
  expect(invoiceResponse.ok(), await invoiceResponse.text()).toBeTruthy();
  const invoice: ServiceInvoiceView = await invoiceResponse.json();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${first.id}?tab=service`);
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  const reference = page.getByLabel("Amount as printed", { exact: true });
  await expect(reference).toHaveValue("500");
  await reference.fill("550");
  const saving = page.waitForResponse(
    response => response.request().method() === "PUT" && response.url().endsWith(`${invoicePath}/${invoice.id}`)
  );
  await page.getByRole("button", { name: "Save service record" }).click();
  const savedResponse = await saving;
  expect(savedResponse.ok(), await savedResponse.text()).toBeTruthy();
  const saved: ServiceInvoiceView = await savedResponse.json();
  expect(saved.totalMinor).toBe(1000);
  expect(saved.visits.find(visit => visit.itemId === first.id)?.lines[0]?.answers.stated_amount?.value).toBe("550");
});

test("replaces a generic service line with window film and preserves the price", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request, true, "usd");
  const item = await serviceFixtureItem(request, headers, "Window film fixture");
  const path = `/api/v1/entities/${item.id}/visits`;
  const creation = await request.post(path, {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      title: "Glazing service",
      date: "2025-12-01",
      payer: "current_owner",
      costKind: "actual",
      currency: "usd",
      totalMinor: 75000,
      lines: [
        { operationKey: "vehicle.service", operationRevision: 1, amountMinor: 75000, notes: "Keep installer notes" },
      ],
    },
  });
  expect(creation.ok(), await creation.text()).toBeTruthy();
  const before: ServiceVisit = await creation.json();
  const recordPath = `${path}/${before.id}`;
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=service`);
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  const operation = page.getByRole("combobox", { name: "Operation", exact: true });
  await choose(operation, { label: "Install window film" });
  await page.getByLabel("Glazing positions", { exact: true }).fill("Front side windows and panoramic roof");
  await page.getByLabel("Film brand and product", { exact: true }).fill("Documented brand and series");
  await page.getByLabel("Tint or visible light transmission (VLT)", { exact: true }).fill("Side windows 35% VLT");
  await expect(page.getByLabel("Line notes", { exact: true })).toHaveValue("Keep installer notes");
  await expect(page.getByLabel("Amount", { exact: true })).toHaveValue("750.00");
  const saving = page.waitForResponse(r => r.url().endsWith(recordPath) && r.request().method() === "PUT");
  await page.getByRole("button", { name: "Save service record" }).click();
  const saved = await saving;
  expect(saved.ok(), await saved.text()).toBeTruthy();
  await page.reload();
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  await expect(operation).toHaveAttribute("data-value", "window_film.install");
  await expect(page.getByLabel("Glazing positions", { exact: true })).toHaveValue(
    "Front side windows and panoramic roof"
  );
  const updated: ServiceVisit = await (await request.get(recordPath, { headers })).json();
  expect(updated.totalMinor).toBe(75000);
  expect(updated.lines).toHaveLength(1);
  expect(updated.lines[0]).toMatchObject({
    operationKey: "window_film.install",
    amountMinor: 75000,
    notes: "Keep installer notes",
  });
  expect(updated.lines[0]?.id).not.toBe(before.lines[0]?.id);
});

test("uses the bicycle inspection label in service editing and previews", async ({ page, request }) => {
  const { session, headers } = await serviceSession(request);
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Inspection bicycle", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  const path = `/api/v1/entities/${id}`;
  const profile = await request.put(`${path}/vehicle`, {
    headers,
    data: { kind: "bicycle", requestKey: crypto.randomUUID() },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=service`);
  await page.getByRole("button", { name: "Log service visit" }).click();
  await page.getByLabel("Title", { exact: true }).fill("Bicycle inspection");
  await page.getByRole("button", { name: "Add operation" }).click();
  await choose(page.getByRole("combobox", { name: "Operation", exact: true }), { label: "Inspect complete bicycle" });
  const checking = page.waitForResponse(r => r.url().endsWith(`${path}/visits/preview`));
  await page.getByRole("button", { name: "Preview effects" }).click();
  const preview = await checking;
  expect(preview.ok(), await preview.text()).toBeTruthy();
  expect((await preview.json()).lines[0]).toMatchObject({
    operationKey: "vehicle.inspect",
    displayLabel: "Inspect complete bicycle",
  });
  await page.getByRole("button", { name: "Save service record" }).click();
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  await expect(page.getByRole("combobox", { name: "Operation", exact: true })).toHaveText("Inspect complete bicycle");
});

test.describe("superseded service visit request races", () => {
  // Keep these real browser requests under the fixture's route control rather
  // than allowing a claiming service worker to bypass interception.
  test.use({ serviceWorkers: "block" });

  for (const firstResponse of ["A", "B"] as const) {
    test(`superseded service visit responses cannot change the editor target (${firstResponse} resolves first)`, async ({
      page,
      request,
    }) => {
      const { session, headers } = await serviceSession(request);
      const item = await serviceFixtureItem(request, headers, "Racing service visit fixture");
      const path = `/api/v1/entities/${item.id}/visits`;
      const visit = async (name: string) => {
        const response = await request.post(path, {
          headers,
          data: {
            requestKey: crypto.randomUUID(),
            title: `Visit ${name}`,
            notes: `Notes ${name}`,
            date: "2025-12-01",
            payer: "current_owner",
            costKind: "unknown",
          },
        });
        expect(response.ok(), await response.text()).toBeTruthy();
        return (await response.json()) as ServiceVisit;
      };
      const records = { A: await visit("A"), B: await visit("B") };
      const gates = {
        A: Promise.withResolvers<void>(),
        B: Promise.withResolvers<void>(),
      };
      const started = { A: false, B: false };
      for (const name of ["A", "B"] as const) {
        await page.route(`**${path}/${records[name].id}`, async route => {
          if (route.request().method() !== "GET") return route.continue();
          started[name] = true;
          await gates[name].promise;
          await route.continue();
        });
      }
      try {
        await setSessionCookies(page, session);
        await page.goto(`/garage/${item.id}?tab=service`);
        for (const name of ["A", "B"] as const) {
          await page
            .getByRole("listitem")
            .filter({ hasText: `Visit ${name}` })
            .getByRole("button", { name: "Service details" })
            .click();
          await expect.poll(() => started[name], { message: `Visit ${name} GET intercepted` }).toBeTruthy();
        }
        const secondResponse = firstResponse === "A" ? "B" : "A";
        for (const name of [firstResponse, secondResponse] as const) {
          const response = page.waitForResponse(
            r => r.request().method() === "GET" && r.url().endsWith(`${path}/${records[name].id}`)
          );
          gates[name].resolve();
          expect((await response).ok()).toBeTruthy();
          if (name === "B") await expect(page.getByRole("dialog", { name: "Visit B" })).toBeVisible();
        }
        await expect(page.getByRole("dialog", { name: "Visit B" })).toBeVisible();
        await editServiceDetails(page);
        await page.getByLabel("Title", { exact: true }).fill("Edited B");
        const save = page.waitForResponse(
          r => r.request().method() === "PUT" && r.url().endsWith(`${path}/${records.B.id}`)
        );
        await page.getByRole("button", { name: "Save service record" }).click();
        expect((await save).ok()).toBeTruthy();
        const a = await (await request.get(`${path}/${records.A.id}`, { headers })).json();
        const b = await (await request.get(`${path}/${records.B.id}`, { headers })).json();
        expect(a.title).toBe("Visit A");
        expect(a.revision).toBe(records.A.revision);
        expect(b.title).toBe("Edited B");
      } finally {
        // Always release intercepted reads, including when a test assertion fails.
        gates.A.resolve();
        gates.B.resolve();
        await page.unrouteAll({ behavior: "wait" });
      }
    });
  }
});

test("opens one legacy Maintenance editor for an item with children and refreshes the list", async ({
  page,
  request,
}) => {
  const { session, headers } = await serviceSession(request, false);
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Parent maintenance fixture", quantity: 1 },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const item = await created.json();
  const child = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Child maintenance fixture", quantity: 1, parentId: item.id },
  });
  expect(child.ok(), await child.text()).toBeTruthy();
  const entry = await request.post(`/api/v1/entities/${item.id}/maintenance`, {
    headers,
    data: { name: "Legacy scheduled work", scheduledDate: "2027-01-01", cost: "0" },
  });
  expect(entry.ok(), await entry.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}/maintenance`);
  await expect(page.getByText("Child maintenance fixture", { exact: true })).toBeVisible();
  await expect(page.getByText("Legacy scheduled work", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  const dialogs = page.locator('[role="dialog"][data-state="open"]');
  await expect(dialogs).toHaveCount(1);
  const dialog = page.getByRole("dialog", { name: "Edit Entry" });
  await expect(dialog.getByLabel("Entry Name")).toHaveValue("Legacy scheduled work");
  await dialog.getByLabel("Entry Name").fill("Edited once");
  await dialog.getByRole("button", { name: "Update", exact: true }).click();
  await expect(dialogs).toHaveCount(0);
  await expect(page.getByText("Edited once", { exact: true })).toBeVisible();
  await page.goto("/maintenance");
  await expect(page.getByText("Edited once", { exact: false })).toBeVisible();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(dialogs).toHaveCount(1);
  await expect(dialog.getByLabel("Entry Name")).toHaveValue("Edited once");
});

// Keep the network-only and cached fixtures under Playwright route control.
const routedTest = test.extend({ serviceWorkers: "block" });
routedTest("Garage root pulls require live results and preserve vehicles on failure", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { session, headers } = await serviceSession(request);
  const vehicle = await serviceFixtureItem(request, headers, "Garage root pull fixture");
  await setSessionCookies(page, session);
  await page.goto("/garage");
  const current = page.getByText("Garage root pull fixture", { exact: true });
  await expect(current).toBeVisible();

  const pull = () =>
    page
      .getByRole("main")
      .first()
      .evaluate(main => {
        window.scrollTo({ top: 0, behavior: "instant" });
        for (const [type, y] of [
          ["touchstart", 300],
          ["touchmove", 530],
          ["touchend", 530],
        ] as const) {
          const event = new Event(type, { bubbles: true });
          Object.defineProperty(event, "touches", { value: [{ clientX: 195, clientY: y }] });
          main.dispatchEvent(event);
        }
      });
  let mode = "live";
  const attempts: string[] = [];
  await page.route(
    url => url.pathname === "/api/v1/garage",
    route => {
      attempts.push(route.request().headers()["x-hb-network-only"] ?? "");
      if (mode === "live") return route.continue();
      if (mode === "cached") return route.fulfill({ headers: { "X-HB-Cache": "hit" }, json: { vehicles: [] } });
      return route.fulfill({ status: 500, json: { error: "Unavailable fixture" } });
    }
  );
  await serviceFixtureItem(request, headers, "Garage root fresh vehicle");
  const fresh = page.getByText("Garage root fresh vehicle", { exact: true });
  await expect(fresh).toHaveCount(0);
  await pull();
  await expect(fresh).toBeVisible();
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
  mode = "cached";
  await pull();
  await expect.poll(() => attempts.length).toBe(2);
  await expect(page.getByText(/Could not refresh\. Showing/)).toBeVisible();
  await expect(current).toBeVisible();
  mode = "failed";
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
  await pull();
  await expect.poll(() => attempts.length).toBe(3);
  await expect(current).toBeVisible();
  expect(attempts).toEqual(["1", "1", "1"]);

  await page.goto(`/item/${vehicle.id}/edit`);
  await expect
    .poll(() => page.evaluate(() => getComputedStyle(document.documentElement).overscrollBehaviorY))
    .toBe("contain");
  await pull();
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
  expect(attempts).toHaveLength(3);
});
