import { adaptiveDetail } from "./garage-fixture";
import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

for (const width of [390, 1280]) {
  test(`renews a registration and keeps overlapping warranties at ${width}px`, async ({ page, request }) => {
    await page.setViewportSize({ width, height: 900 });
    const email = `ownership-${crypto.randomUUID()}@example.com`;
    const password = "Ownership fixture password";
    const registration = await request.post("/api/v1/users/register", {
      data: { name: "Ownership Owner", email, password },
    });
    expect(registration.status()).toBe(204);
    const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
    const headers = { Authorization: session.token };
    const group = await (await request.get("/api/v1/groups", { headers })).json();
    const settings = await request.put("/api/v1/groups", {
      headers,
      data: { name: group.name, currency: group.currency, garage: { enabled: true, remindersPaused: true } },
    });
    expect(settings.ok(), await settings.text()).toBeTruthy();
    const item = await (
      await request.post("/api/v1/entities", { headers, data: { name: "Ownership vehicle", quantity: 1 } })
    ).json();
    const root = `/api/v1/entities/${item.id}`;
    const profile = await request.put(`${root}/vehicle`, {
      headers,
      data: { kind: "automobile", requestKey: "profile" },
    });
    expect(profile.ok(), await profile.text()).toBeTruthy();
    const term = await request.post(`${root}/garage-ownership/renewals`, {
      headers,
      data: {
        kind: "registration",
        jurisdiction: "TX",
        effectiveOn: "2025-01-01",
        expiresOn: "2027-12-31",
        requestKey: "registration",
        plate: { jurisdiction: "TX", plate: "OLD FIXTURE", effectiveOn: "2025-01-01" },
      },
    });
    expect(term.ok(), await term.text()).toBeTruthy();
    const warranty = await request.post(`${root}/garage-ownership/warranties`, {
      headers,
      data: { kind: "factory", name: "Frame lifetime", lifetime: true, requestKey: "frame" },
    });
    expect(warranty.ok(), await warranty.text()).toBeTruthy();
    const upload = await request.post(`${root}/attachments`, {
      headers,
      multipart: {
        name: "original-registration.txt",
        file: {
          name: "original-registration.txt",
          mimeType: "text/plain",
          buffer: Buffer.from("Registration evidence"),
        },
      },
    });
    expect(upload.ok(), await upload.text()).toBeTruthy();
    const attached = (await upload.json()).attachments[0].id;
    await setSessionCookies(page, session);
    await page.goto(`/garage/${item.id}?tab=${adaptiveDetail ? "files" : "ownership"}`);
    const panel = page.locator("#garage-ownership");
    const documents = adaptiveDetail ? page.locator("#garage-documents") : panel;
    await expect(
      documents.getByRole("heading", { name: adaptiveDetail ? "Documents" : "Ownership records" })
    ).toBeVisible();
    await documents.getByRole("button", { name: "Index an attachment" }).click();
    await documents.getByLabel("Original attachment").selectOption(attached);
    await documents.getByLabel("Document title").fill("First registration evidence");
    await documents.getByRole("combobox", { name: "Category", exact: true }).last().selectOption("registration");
    await documents.getByRole("button", { name: "Save", exact: true }).click();
    await expect(documents.getByRole("heading", { name: "First registration evidence" })).toBeVisible();
    if (adaptiveDetail) {
      await documents.getByRole("button", { name: "Where used" }).click();
      await expect(documents.getByRole("link", { name: "Indexed document" })).toHaveAttribute(
        "href",
        `/item/${item.id}?tab=files`
      );
      await expect(documents.getByRole("link", { name: "View original item" })).toHaveAttribute(
        "href",
        `/item/${item.id}`
      );
    }
    const originalURL = await documents.getByRole("link", { name: "Open original" }).getAttribute("href");
    expect(originalURL).toContain("garageEvidence=true");
    const original = await request.get(originalURL!, { headers });
    expect(await original.text()).toBe("Registration evidence");
    expect(original.headers()["cache-control"]).toBe("private, no-store");

    if (adaptiveDetail) await page.getByRole("tab", { name: "Ownership", exact: true }).click();
    await panel.getByRole("button", { name: "Registration and inspections" }).click();
    await expect(panel.getByText("OLD FIXTURE")).toBeVisible();
    await panel.getByRole("button", { name: "Renew", exact: true }).click();
    await panel.getByLabel("Effective date").fill("2026-01-01");
    await panel.getByLabel("Last covered day").fill("2028-12-31");
    await panel.getByLabel("Record a plate change with this term").check();
    await panel.getByLabel("Plate", { exact: true }).fill("NEW FIXTURE");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByText("NEW FIXTURE")).toBeVisible();
    await expect(panel.getByText("OLD FIXTURE")).toBeVisible();
    await expect(panel.getByText("Superseded", { exact: true })).toBeVisible();
    await panel.getByRole("button", { name: "Record a term" }).click();
    await panel.getByLabel("Record a plate change with this term").check();
    await panel.getByLabel("Plate", { exact: true }).fill("DO NOT RECORD");
    await panel.getByLabel("Record type").selectOption("inspection");
    await panel.getByLabel("Jurisdiction").fill("Inspection fixture");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByRole("heading", { name: /Inspection fixture/ })).toBeVisible();
    await expect(panel.getByText("DO NOT RECORD")).toHaveCount(0);
    if (adaptiveDetail) await page.getByRole("tab", { name: "Files", exact: true }).click();
    else await panel.getByRole("button", { name: "Documents", exact: true }).click();
    await expect(documents.getByText("First registration evidence")).toBeVisible();
    if (adaptiveDetail) await page.getByRole("tab", { name: "Ownership", exact: true }).click();

    await panel.getByRole("button", { name: "Warranties", exact: true }).click();
    await expect(panel.getByText("Frame lifetime")).toBeVisible();
    await panel.getByRole("button", { name: "Add warranty" }).click();
    await panel.getByLabel("Warranty name").fill("Powertrain promise");
    await panel.getByLabel("Warranty type").selectOption("powertrain");
    await panel.getByLabel("Start date").fill("2020-01-01");
    await panel.getByLabel("Last covered day").fill("2090-12-31");
    await panel.getByLabel("Duration in months").fill("");
    await panel.getByLabel("Additional days").fill("");
    await panel.getByRole("button", { name: "Save", exact: true }).press("Enter");
    await expect(panel.getByText("Powertrain promise")).toBeVisible();
    await expect(panel.getByText("Frame lifetime")).toBeVisible();
    const initialWarranty = panel.getByRole("article").filter({ hasText: "Powertrain promise" });
    await initialWarranty.getByRole("button", { name: "Renew", exact: true }).click();
    await panel.getByLabel("Warranty name").fill("Renewed powertrain coverage");
    await panel.getByLabel("Start date").fill("2025-01-01");
    await panel.getByLabel("Last covered day").fill("2091-12-31");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    const successor = panel.getByRole("article").filter({ hasText: "Renewed powertrain coverage" });
    await expect(successor.getByRole("button", { name: "Renew", exact: true })).toBeVisible();
    await expect(initialWarranty.getByText(/Superseded/)).toBeVisible();
    await page.goto("/warranties");
    await page.getByRole("button", { name: /Active/ }).click();
    await expect(page.getByText("Renewed powertrain coverage")).toBeVisible();
    await expect(page.getByText("Powertrain promise")).toHaveCount(0);
    await page.getByRole("button", { name: /Lifetime/ }).click();
    await expect(page.getByText("Frame lifetime")).toBeVisible();

    const tire = await (
      await request.post("/api/v1/entities", { headers, data: { name: "Unmounted reference tire", quantity: 1 } })
    ).json();
    const tireRegistration = await request.put(`/api/v1/entities/${tire.id}/wheel-item`, {
      headers,
      data: { kind: "tire", expectedRevision: 0, requestKey: "reference-tire" },
    });
    expect(tireRegistration.ok(), await tireRegistration.text()).toBeTruthy();
    await page.goto(`/item/${tire.id}#garage-ownership`);
    await panel.getByRole("button", { name: "Warranties", exact: true }).click();
    await panel.getByRole("button", { name: "Add warranty" }).click();
    await panel.getByLabel("Warranty name").fill("Contracted tread distance");
    await panel.getByLabel("Warranty type").selectOption("tire");
    await panel.getByLabel("Usage evidence").selectOption("mounted");
    await panel.getByLabel("Usage limit", { exact: true }).fill("40000");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByText("Contracted tread distance")).toBeVisible();
    const tireTerm = panel.getByRole("article").filter({ hasText: "Contracted tread distance" });
    await expect(tireTerm.getByText(/Needs evidence/)).toBeVisible();
    await expect(tireTerm.getByText(/Mounted tire distance.*40000 mi/)).toBeVisible();
  });
}

test("pages both service record types without discarding a selected link", async ({ page, request }) => {
  test.setTimeout(120_000);
  const email = `document-targets-${crypto.randomUUID()}@example.com`;
  const password = "Ownership fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Document target fixture", email, password },
  });
  expect(registration.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const settings = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true, remindersPaused: true } },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();
  const create = async (path: string, data: Record<string, unknown>) => {
    const response = await request.post(path, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const item = await create("/api/v1/entities", { name: "Long service history", quantity: 1 });
  const root = `/api/v1/entities/${item.id}`;
  const firstDay = "2024-01-01";
  const common = { payer: "current_owner", costKind: "unknown" };
  const historyCommon = { ...common, precision: "day", confidence: "verified", provenance: "invoice" };
  const visit = await create(`${root}/visits`, {
    ...common,
    title: "Oldest visit fixture",
    date: firstDay,
    requestKey: crypto.randomUUID(),
  });
  const historical = await create(`${root}/historical-services`, {
    ...historyCommon,
    title: "Oldest historical fixture",
    dateFrom: firstDay,
    dateTo: firstDay,
    requestKey: crypto.randomUUID(),
  });
  for (let index = 1; index <= 60; index++) {
    const date = new Date(Date.UTC(2024, 0, 1 + index)).toISOString().slice(0, 10);
    if (index <= 30) {
      await create(`${root}/visits`, {
        ...common,
        title: `Newer visit ${index}`,
        date,
        requestKey: crypto.randomUUID(),
      });
    }
    await create(`${root}/historical-services`, {
      ...historyCommon,
      title: `Newer historical record ${index}`,
      dateFrom: date,
      dateTo: date,
      requestKey: crypto.randomUUID(),
    });
  }
  const original = await request.post(`${root}/attachments`, {
    headers,
    multipart: {
      name: "service-evidence.txt",
      file: {
        name: "service-evidence.txt",
        mimeType: "text/plain",
        buffer: Buffer.from("Evidence for two older service records"),
      },
    },
  });
  expect(original.ok(), await original.text()).toBeTruthy();
  const targetDocument = await create(`${root}/garage-ownership/documents`, {
    attachmentId: (await original.json()).attachments[0].id,
    title: "Older service evidence",
    category: "invoice",
    requestKey: crypto.randomUUID(),
  });
  let interruptNextPage = true;
  await page.route(
    url => url.pathname === `${root}/service-history` && url.searchParams.has("historicalCursor"),
    async route => {
      if (!interruptNextPage) {
        await route.continue();
        return;
      }
      interruptNextPage = false;
      await route.fulfill({ status: 503, contentType: "application/json", body: "{}" });
    }
  );

  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}?tab=ownership`);
  const panel = page.locator("#garage-ownership");
  const article = panel.getByRole("article").filter({ hasText: "Older service evidence" });
  const linkEvidence = article.getByRole("button", { name: "Link evidence" });
  const linkForm = panel.getByRole("form", { name: "Link evidence" });
  const select = linkForm.getByRole("combobox", { name: "Related record" });
  const more = linkForm.getByRole("button", { name: "Load older service records" });
  const visitValue = `visit:${visit.id}`;
  const historicalValue = `historical_event:${historical.id}`;
  const olderVisit = select.locator(`option[value="${visitValue}"]`);
  const olderHistorical = select.locator(`option[value="${historicalValue}"]`);
  await linkEvidence.click();
  await expect(more).toBeVisible();
  await expect(olderVisit).toHaveCount(0);
  await expect(olderHistorical).toHaveCount(0);

  await more.click();
  await expect(linkForm.getByRole("alert")).toContainText("Could not load service records.");
  await linkForm.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(olderVisit).toHaveCount(1);
  await expect(olderHistorical).toHaveCount(0);
  await select.selectOption(visitValue);
  await more.click();
  await expect(olderHistorical).toHaveCount(1);
  await expect(select).toHaveValue(visitValue);
  await expect(olderVisit).toHaveCount(1);
  await expect(more).toHaveCount(0);

  const saveLink = async (kind: string, id: string, revision: number) => {
    const saved = page.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname === `${root}/garage-ownership/documents/${targetDocument.id}/links`
    );
    await linkForm.getByRole("button", { name: "Save", exact: true }).click();
    const response = await saved;
    expect(response.ok(), await response.text()).toBeTruthy();
    expect(response.request().postDataJSON().target).toEqual({ kind, id, expectedRevision: revision });
    await expect(select).toHaveCount(0);
  };
  await saveLink("visit", visit.id, visit.revision);

  await linkEvidence.click();
  await more.click();
  await more.click();
  await select.selectOption(historicalValue);
  await saveLink("historical_event", historical.id, historical.revision);

  const stored = await request.get(`${root}/garage-ownership/documents`, { headers });
  expect(stored.ok(), await stored.text()).toBeTruthy();
  const index = await stored.json();
  expect(index.documents[0].links).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ kind: "visit", targetId: visit.id, label: "Oldest visit fixture" }),
      expect.objectContaining({
        kind: "historical_event",
        targetId: historical.id,
        label: "Oldest historical fixture",
      }),
    ])
  );
  await page.reload();
  await expect(article.getByRole("listitem").filter({ hasText: "Oldest visit fixture" })).toBeVisible();
  await expect(article.getByRole("listitem").filter({ hasText: "Oldest historical fixture" })).toBeVisible();
  await expect(linkForm).toHaveCount(0);
});

test("pages warranty meters and retains the linked meter, starting reading and dates", async ({ page, request }) => {
  const email = `warranty-meters-${crypto.randomUUID()}@example.com`;
  const password = "Ownership fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Warranty meters fixture", email, password },
  });
  expect(registration.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const settings = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true, remindersPaused: true } },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();
  const create = async (path: string, data: Record<string, unknown>) => {
    const response = await request.post(path, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const item = await create("/api/v1/entities", { name: "Metered warranty inventory", quantity: 1 });
  const root = `/api/v1/entities/${item.id}`;
  const meterPath = `${root}/meters`;
  const meterSettings = { dimension: "duration", mode: "counter", displayUnit: "h" };
  for (let index = 0; index < 34; index++) {
    await create(meterPath, { ...meterSettings, name: `Engine hour meter ${index}`, requestKey: crypto.randomUUID() });
  }
  const firstPage = await (await request.get(meterPath, { headers })).json();
  expect(firstPage.meters).toHaveLength(30);
  const nextPage = await (await request.get(meterPath, { headers, params: { cursor: firstPage.nextCursor } })).json();
  expect(nextPage.meters).toHaveLength(4);
  const linked = nextPage.meters[0];
  const startsOn = "2024-01-01";
  const expiresOn = "2090-12-31";
  const readingPath = `${meterPath}/${linked.id}/readings`;
  const starting = await create(readingPath, {
    at: { date: startsOn, order: 1 },
    rawValue: "100",
    unit: "h",
    requestKey: crypto.randomUUID(),
  });
  for (let index = 1; index <= 30; index++) {
    await create(readingPath, {
      at: { date: new Date(Date.UTC(2024, 0, 1 + index)).toISOString().slice(0, 10), order: 1 },
      rawValue: String(100 + index),
      unit: "h",
      requestKey: crypto.randomUUID(),
    });
  }
  await create(`${root}/garage-ownership/warranties`, {
    kind: "aftermarket",
    name: "Metered warranty",
    startsOn,
    expiresOn,
    usageSource: "meter",
    usageMode: "relative",
    usageLimit: "500",
    usageUnit: "h",
    meterId: linked.id,
    baselineReadingId: starting.id,
    requestKey: crypto.randomUUID(),
  });
  const continued = (url: URL) => url.pathname === meterPath && url.searchParams.has("cursor");
  const requestedCursors: (string | null)[] = [];
  let interruptNextPage = true;
  await page.route(continued, async route => {
    requestedCursors.push(new URL(route.request().url()).searchParams.get("cursor"));
    if (!interruptNextPage) {
      await route.continue();
      return;
    }
    interruptNextPage = false;
    await route.fulfill({ status: 503, contentType: "application/json", body: "{}" });
  });

  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}#garage-ownership`);
  const panel = page.locator("#garage-ownership");
  const article = panel.getByRole("article").filter({ hasText: "Metered warranty" });
  await article.getByRole("button", { name: "Edit", exact: true }).click();
  const meter = panel.getByRole("combobox", { name: "Meter", exact: true });
  const baseline = panel.getByRole("combobox", { name: /^Starting reading/ });
  const linkedOption = meter.locator(`option[value="${linked.id}"]`);
  const startingOption = baseline.locator(`option[value="${starting.id}"]`);
  const moreMeters = panel.getByRole("button", { name: "Load more meters" });
  const moreReadings = panel.getByRole("button", { name: "Load more", exact: true });
  await expect(moreMeters).toBeVisible();
  await expect(moreReadings).toBeVisible();
  expect(requestedCursors).toEqual([]);
  await expect(meter).toHaveValue(linked.id);
  await expect(linkedOption).toHaveText("Current linked meter");
  await expect(baseline).toHaveValue(starting.id);
  await expect(startingOption).toHaveText("Current starting reading");

  await moreMeters.click();
  await expect(panel.getByRole("alert")).toContainText("Could not load warranty meters.");
  await expect(meter).toHaveValue(linked.id);
  await panel.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(linkedOption).toHaveText(linked.name);
  await expect(meter).toHaveValue(linked.id);
  await expect(moreMeters).toHaveCount(0);
  expect(requestedCursors).toEqual([firstPage.nextCursor, firstPage.nextCursor]);
  await moreReadings.click();
  await expect(startingOption).toHaveText(`${startsOn} · 100 h`);
  await expect(baseline).toHaveValue(starting.id);
  await expect(panel.getByLabel("Start date")).toHaveValue(startsOn);
  await expect(panel.getByLabel("Last covered day")).toHaveValue(expiresOn);
  await panel.getByLabel("Warranty provider", { exact: true }).fill("Fixture warranty provider");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(article.getByText("Fixture warranty provider")).toBeVisible();
  const snapshot = await (await request.get(`${root}/garage-ownership`, { headers })).json();
  expect(snapshot.warranties[0]).toMatchObject({
    meterId: linked.id,
    baselineReadingId: starting.id,
    startsOn,
    expiresOn,
  });

  // A page in flight for the edited term must not populate another draft.
  const intercept = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const finished = Promise.withResolvers<void>();
  await page.route(
    continued,
    async route => {
      intercept.resolve();
      await release.promise;
      try {
        await route.fulfill({ json: nextPage });
      } catch {
        // Closing the editor can abort the in-flight request.
      } finally {
        finished.resolve();
      }
    },
    { times: 1 }
  );
  await article.getByRole("button", { name: "Edit", exact: true }).click();
  await moreMeters.click();
  await intercept.promise;
  try {
    await panel.getByRole("button", { name: "Cancel", exact: true }).click();
    await panel.getByRole("button", { name: "Add warranty" }).click();
    await panel.getByLabel("Usage evidence").selectOption("meter");
    await expect(moreMeters).toBeEnabled();
  } finally {
    release.resolve();
  }
  await finished.promise;
  await expect(linkedOption).toHaveCount(0);
  await expect(panel.getByLabel("Start date")).toHaveValue("");
  await expect(baseline).toHaveCount(0);
});

test("refreshes document rows for external mutations and pull to refresh while preserving drafts", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const email = `document-refresh-${crypto.randomUUID()}@example.com`;
  const password = "Ownership fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Document refresh fixture", email, password },
  });
  expect(registration.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const settings = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true, remindersPaused: true } },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();
  const response = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Document refresh vehicle", quantity: 1 },
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const item = await response.json();
  const root = `/api/v1/entities/${item.id}`;
  const profile = await request.put(`${root}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: crypto.randomUUID() },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const coverage = await request.post(`${root}/garage-ownership/warranties`, {
    headers,
    data: { kind: "factory", name: "Fixture warranty", lifetime: true, requestKey: crypto.randomUUID() },
  });
  expect(coverage.ok(), await coverage.text()).toBeTruthy();
  const warranty = await coverage.json();
  const original = await request.post(`${root}/attachments`, {
    headers,
    multipart: {
      name: "service-evidence.txt",
      file: {
        name: "service-evidence.txt",
        mimeType: "text/plain",
        buffer: Buffer.from("An indexed original"),
      },
    },
  });
  expect(original.ok(), await original.text()).toBeTruthy();
  const attachmentId = (await original.json()).attachments[0].id;
  const documents = `${root}/garage-ownership/documents`;
  const doc = await request.post(documents, {
    headers,
    data: { title: "Initial document", category: "invoice", attachmentId, requestKey: crypto.randomUUID() },
  });
  expect(doc.ok(), await doc.text()).toBeTruthy();
  const { id } = await doc.json();
  const rename = async (title: string, expectedRevision: number) => {
    const result = await request.put(`${documents}/${id}`, {
      headers,
      data: { title, category: "invoice", attachmentId, expectedRevision, requestKey: crypto.randomUUID() },
    });
    expect(result.ok(), await result.text()).toBeTruthy();
  };

  let muteEntityMutation = false;
  const muted = Promise.withResolvers<void>();
  await page.routeWebSocket(
    url => url.pathname === "/api/v1/ws/events",
    connection => {
      const server = connection.connectToServer();
      server.onMessage(message => {
        if (muteEntityMutation && typeof message === "string" && JSON.parse(message).event === "entity.mutation") {
          muted.resolve();
        } else {
          connection.send(message);
        }
      });
    }
  );
  await setSessionCookies(page, session);
  const socketConnected = page.waitForEvent("console", {
    predicate: message => message.text() === "connected to server",
  });
  await page.goto(`/garage/${item.id}?tab=${adaptiveDetail ? "files" : "ownership"}`);
  await socketConnected;
  const panel = page.locator(adaptiveDetail ? "#garage-documents" : "#garage-ownership");
  const article = panel.getByRole("article");
  await article.getByRole("button", { name: "Edit", exact: true }).click();
  await panel.getByLabel("Document title").fill("Unsaved local title");
  await rename("Externally updated document", 1);
  await expect(article.getByRole("heading")).toHaveText("Externally updated document");
  await expect(panel.getByLabel("Document title")).toHaveValue("Unsaved local title");
  await panel.getByRole("button", { name: "Cancel", exact: true }).click();

  await article.getByRole("button", { name: "Link evidence" }).click();
  const linkForm = panel.getByRole("form", { name: "Link evidence" });
  const choice = linkForm.getByRole("combobox", { name: "Related record" });
  const warrantyValue = `coverage:${warranty.id}`;
  await choice.selectOption(warrantyValue);
  muteEntityMutation = true;
  await rename("Document updated before pull to refresh", 2);
  await muted.promise;
  await expect(article.getByRole("heading")).toHaveText("Externally updated document");
  await page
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
  await expect(article.getByRole("heading")).toHaveText("Document updated before pull to refresh");
  await expect(choice).toHaveValue(warrantyValue);
  await linkForm.getByRole("button", { name: "Save", exact: true }).click();
  await expect(article.getByRole("listitem")).toContainText("Fixture warranty");
  const secondOriginal = await request.post(`${root}/attachments`, {
    headers,
    multipart: {
      name: "unrelated-original.txt",
      file: {
        name: "unrelated-original.txt",
        mimeType: "text/plain",
        buffer: Buffer.from("An unrelated original"),
      },
    },
  });
  expect(secondOriginal.ok(), await secondOriginal.text()).toBeTruthy();
  const secondAttachmentId = (await secondOriginal.json()).attachments.find(
    (row: { title: string }) => row.title === "unrelated-original.txt"
  ).id;
  const secondDoc = await request.post(documents, {
    headers,
    data: {
      title: "Unrelated document",
      category: "invoice",
      attachmentId: secondAttachmentId,
      requestKey: crypto.randomUUID(),
    },
  });
  expect(secondDoc.ok(), await secondDoc.text()).toBeTruthy();
  muteEntityMutation = false;
  await page.reload();
  const edited = panel.getByRole("article").filter({ has: page.getByRole("heading", { name: "Unrelated document" }) });
  const linked = panel.getByRole("article").filter({
    has: page.getByRole("heading", { name: "Document updated before pull to refresh" }),
  });
  await edited.getByRole("button", { name: "Edit", exact: true }).click();
  await panel.getByLabel("Document title").fill("Unrelated unsaved title");
  await linked.getByRole("button", { name: "Remove link", exact: true }).click();
  await expect(linked.getByText("Fixture warranty")).toHaveCount(0);
  await expect(panel.getByLabel("Document title")).toHaveValue("Unrelated unsaved title");
});
