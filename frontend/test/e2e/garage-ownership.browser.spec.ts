import { expect, test } from "@playwright/test";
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
    await page.goto(`/garage/${item.id}`);
    const panel = page.locator("#garage-ownership");
    await expect(panel.getByRole("heading", { name: "Ownership records" })).toBeVisible();
    await panel.getByRole("button", { name: "Index an attachment" }).click();
    await panel.getByLabel("Original attachment").selectOption(attached);
    await panel.getByLabel("Document title").fill("First registration evidence");
    await panel.getByRole("combobox", { name: "Category", exact: true }).last().selectOption("registration");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByRole("heading", { name: "First registration evidence" })).toBeVisible();
    const originalURL = await panel.getByRole("link", { name: "Open original" }).getAttribute("href");
    expect(originalURL).toContain("garageEvidence=true");
    const original = await request.get(originalURL!, { headers });
    expect(await original.text()).toBe("Registration evidence");
    expect(original.headers()["cache-control"]).toBe("private, no-store");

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
    await panel.getByRole("button", { name: "Documents", exact: true }).click();
    await expect(panel.getByText("First registration evidence")).toBeVisible();

    await panel.getByRole("button", { name: "Warranties", exact: true }).click();
    await expect(panel.getByText("Frame lifetime")).toBeVisible();
    await panel.getByRole("button", { name: "Add warranty" }).click();
    await panel.getByLabel("Warranty name").fill("Powertrain promise");
    await panel.getByLabel("Warranty type").selectOption("powertrain");
    await panel.getByLabel("Last covered day").fill("2090-12-31");
    await panel.getByRole("button", { name: "Save", exact: true }).press("Enter");
    await expect(panel.getByText("Powertrain promise")).toBeVisible();
    await expect(panel.getByText("Frame lifetime")).toBeVisible();
    await page.goto("/warranties");
    await page.getByRole("button", { name: /Active/ }).click();
    await expect(page.getByText("Powertrain promise")).toBeVisible();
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
  await page.goto(`/item/${item.id}`);
  const article = page.locator("#garage-ownership").getByRole("article").filter({ hasText: "Older service evidence" });
  const linkEvidence = article.getByRole("button", { name: "Link evidence" });
  const select = article.getByRole("combobox", { name: "Related record" });
  const more = article.getByRole("button", { name: "Load older service records" });
  const visitValue = `visit:${visit.id}`;
  const historicalValue = `historical_event:${historical.id}`;
  const olderVisit = select.locator(`option[value="${visitValue}"]`);
  const olderHistorical = select.locator(`option[value="${historicalValue}"]`);
  await linkEvidence.click();
  await expect(more).toBeVisible();
  await expect(olderVisit).toHaveCount(0);
  await expect(olderHistorical).toHaveCount(0);

  await more.click();
  await expect(article.getByRole("alert")).toContainText("Could not load service records.");
  await article.getByRole("button", { name: "Retry", exact: true }).click();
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
    await article.getByRole("button", { name: "Save", exact: true }).click();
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
      expect.objectContaining({ kind: "visit", targetId: visit.id }),
      expect.objectContaining({ kind: "historical_event", targetId: historical.id }),
    ])
  );
});
