import { adaptiveDetail, vehicleTab, setupGarage } from "./garage-fixture";
import { allowLocaleFallback, expect, test, type APIRequestContext, type Page } from "../playwright";
import { setSessionCookies } from "./session";
import { GarageLifecycle, type VehicleListEntry } from "../../lib/api/types/data-contracts";

const fixtureVIN = "PRE-STANDARD-7";

function vehicleRow(name: string): VehicleListEntry {
  const entityId = crypto.randomUUID();
  return {
    entityId,
    name,
    kind: "motorcycle",
    lifecycle: GarageLifecycle.Active,
    openIssues: 0,
    manufacturer: "Fixture Motors",
    model: "Touring",
    modelYear: 2020,
    item: {
      id: entityId,
      matchingAttachmentIds: [],
      name,
      description: "Vehicle inventory notes",
      manufacturer: "Fixture Motors",
      modelNumber: "Touring",
      archived: false,
      assetId: "000042",
      createdAt: "2026-12-25T00:00:00Z",
      updatedAt: "2026-12-25T00:00:00Z",
      soldDate: "",
      insured: false,
      itemCount: 0,
      purchasePrice: 0,
      quantity: 1,
      tags: [],
    },
  };
}

async function pullToRefresh(page: Page) {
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
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
}

test("sets up, edits, and finds vehicles on a narrow phone", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 360, height: 740 });
  const { session, headers } = await setupGarage(request);
  const makeTag = async (name: string, parentId?: string) => {
    const response = await request.post("/api/v1/tags", { headers, data: { name, parentId } });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const parent = await makeTag("Vehicle candidates");
  expect(
    (
      await request.put(`/api/v1/tags/${parent}`, { headers, data: { name: "Vehicle candidates", isVehicle: true } })
    ).ok()
  ).toBeTruthy();
  const child = await makeTag("Old cars", parent);
  const carResponse = await request.post("/api/v1/entities", {
    headers,
    data: { name: "1965 Fixture", quantity: 1, tagIds: [child], manufacturer: "Example", modelNumber: "Touring" },
  });
  expect(carResponse.ok()).toBeTruthy();
  const car = await carResponse.json();
  const bikeResponse = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Untagged bike", quantity: 1, tagIds: [] },
  });
  expect(bikeResponse.ok()).toBeTruthy();
  const bike = await bikeResponse.json();

  await setSessionCookies(page, session);
  await page.goto("/garage");
  await expect(page.getByRole("button", { name: "Add vehicle" })).toBeVisible();
  await page.getByRole("button", { name: "Add vehicle" }).click();
  await expect(page.getByRole("link", { name: /1965 Fixture/ })).toBeVisible();
  await expect(page.getByRole("link", { name: /Untagged bike/ })).toHaveCount(0);
  await page.getByRole("link", { name: /1965 Fixture/ }).click();
  const issuePanel = page.getByRole("region", { name: "Issues and restoration" });
  await expect(page.getByRole("tablist")).toHaveCount(adaptiveDetail ? 1 : 0);
  await issuePanel.getByRole("button", { name: "Add issue", exact: true }).click();
  const issueTitle = issuePanel.getByLabel("Issue title", { exact: true });
  await issueTitle.fill("Unsaved setup inspection");
  await page.getByRole(adaptiveDetail ? "link" : "button", { name: "Set up vehicle" }).click();
  await page.getByLabel("Model year").fill("1965");
  await page.getByLabel("VIN", { exact: true }).fill(fixtureVIN);
  await page.getByRole("button", { name: adaptiveDetail ? "Save changes" : "Save profile" }).click();
  if (adaptiveDetail) {
    await expect(page.getByRole("alertdialog")).toContainText("identifiers need review");
    await page.getByRole("alertdialog").getByRole("button", { name: "Confirm" }).click();
  } else {
    await expect(page.getByRole("alert")).toContainText("nonstandard format");
    await page.getByRole("button", { name: "Save with these warnings" }).click();
  }
  await expect(
    page.getByRole(adaptiveDetail ? "tabpanel" : "heading", { name: "Overview", exact: true })
  ).toBeVisible();
  await expect(page.getByText(fixtureVIN, { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Show identifiers" }).press("Enter");
  await expect(page.getByText(fixtureVIN, { exact: true })).toBeVisible();
  await page
    .getByRole(adaptiveDetail ? "link" : "button", { name: adaptiveDetail ? "Edit" : "Edit profile", exact: true })
    .click();
  await page.getByLabel("Trim", { exact: true }).fill("Original trim");
  await page.getByRole("button", { name: adaptiveDetail ? "Save changes" : "Save profile" }).click();
  await expect(page.getByText("Original trim", { exact: true })).toBeVisible();
  const screenFits = await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
  expect(screenFits).toBeTruthy();
  await page.getByRole("tab", { name: "Issues", exact: true }).click();
  await expect(issueTitle).toHaveValue("Unsaved setup inspection");

  await page.goto("/garage");
  await page.getByRole("button", { name: "Add vehicle" }).click();
  await page.getByRole("button", { name: "All eligible items" }).first().click();
  await page.getByRole("heading", { name: "Untagged bike", exact: true }).click();
  await page.getByRole(adaptiveDetail ? "link" : "button", { name: "Set up vehicle" }).click();
  await page.getByLabel("Vehicle type").selectOption("bicycle");
  await expect(page.getByRole("textbox", { name: "Frame number" })).toBeVisible();
  await expect(page.getByLabel("VIN", { exact: true })).toHaveCount(0);
  await page.getByRole("textbox", { name: "Frame number" }).fill("fixture bicycle frame");
  await page.getByRole("button", { name: adaptiveDetail ? "Save changes" : "Save profile" }).click();
  await expect(
    page.getByRole(adaptiveDetail ? "tabpanel" : "heading", { name: "Overview", exact: true })
  ).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/${adaptiveDetail ? "item" : "garage"}/${bike.id}$`));

  // Rename, remove the vehicle tag and sell the same inventory item.
  const sold = await request.put(`/api/v1/entities/${car.id}`, {
    headers,
    data: { ...car, name: "Former fixture car", tagIds: [], soldDate: "2026-05-01", entityTypeId: car.entityType.id },
  });
  expect(sold.ok()).toBeTruthy();
  await page.goto("/garage");
  await page.getByRole("button", { name: "Former vehicles" }).click();
  const card = page.getByRole("button", { name: "Card", exact: true });
  const table = page.getByRole("button", { name: "Table", exact: true });
  await expect(card).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("heading", { name: "Former fixture car" })).toBeVisible();
  await table.click();
  await expect(table).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("table").getByText("1965 · Example · Touring · Automobile")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();
  await page.reload();
  await expect(page.getByRole("button", { name: "Table", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Former vehicles" }).click();
  await expect(table).toHaveAttribute("aria-pressed", "true");
  await page
    .getByRole("table")
    .getByRole("link", { name: /Former fixture car/ })
    .click();
  await expect(page.getByRole("heading", { name: "Former fixture car" })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/${adaptiveDetail ? "item" : "garage"}/${car.id}$`));
  await page.getByRole("tab", { name: vehicleTab("Activity"), exact: true }).click();
  await expect(page.getByText("Vehicle sold")).toBeVisible();
});

test("navigates vehicle tabs by keyboard and restores them with browser history", async ({ page, request }) => {
  await page.setViewportSize({ width: 360, height: 740 });
  const { session, headers } = await setupGarage(request);
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Tabbed vehicle", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const root = `/api/v1/entities/${id}`;
  const setup = await request.put(`${root}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: crypto.randomUUID() },
  });
  expect(setup.ok()).toBeTruthy();

  await setSessionCookies(page, session);
  const paths = adaptiveDetail
    ? [`${root}/detail-context`]
    : [`${root}/vehicle`, `${root}/service-history`, `${root}/garage-ownership`];
  const ready = Promise.all(
    paths.map(path => page.waitForResponse(response => new URL(response.url()).pathname === path))
  );
  await page.goto(`/garage/${id}?tab=invalid&source=test`);
  await ready;
  const tablist = page.getByRole("tablist", { name: adaptiveDetail ? "Item sections" : "Vehicle sections" });
  const overview = tablist.getByRole("tab", { name: "Overview", exact: true });
  const service = tablist.getByRole("tab", { name: "Service", exact: true });
  const usage = tablist.getByRole("tab", { name: vehicleTab("Usage & Energy"), exact: true });
  await expect(overview).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tabpanel")).toHaveCount(1);
  await expect(page.getByRole("heading", { name: "Service history" })).toBeHidden();
  await expect(page.getByRole("tabpanel", { name: "Overview" })).toBeVisible();

  const requests: string[] = [];
  page.on("request", request => {
    const path = new URL(request.url()).pathname;
    if (paths.includes(path)) requests.push(path);
  });
  await overview.focus();
  await overview.press("ArrowRight");
  await expect(service).toBeFocused();
  await expect(overview).toHaveAttribute("aria-selected", "true");
  await expect(page).toHaveURL(url => url.searchParams.get("tab") === (adaptiveDetail ? null : "invalid"));
  await service.press("Enter");
  await expect(service).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tabpanel", { name: "Service" })).toBeVisible();
  await expect(page).toHaveURL(
    url => url.searchParams.get("tab") === "service" && url.searchParams.get("source") === "test"
  );
  await usage.click();
  await expect(usage).toHaveAttribute("aria-selected", "true");
  await page.goBack();
  await expect(service).toHaveAttribute("aria-selected", "true");
  await page.goBack();
  await expect(overview).toHaveAttribute("aria-selected", "true");
  await page.goForward();
  await expect(service).toHaveAttribute("aria-selected", "true");

  for (const label of adaptiveDetail
    ? ["Issues", "Equipment", "Usage", "Ownership", "Files", "More", "Overview"]
    : ["Issues", "Wheels & Parts", "Usage & Energy", "Ownership", "Imports", "Activity", "Overview"]) {
    await tablist.getByRole("tab", { name: label, exact: true }).click();
    await expect(page.getByRole("tabpanel", { name: label, exact: true })).toBeVisible();
    await expect(page.getByRole("tabpanel")).toHaveCount(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  }
  await expect(page).toHaveURL(url => url.search === "?source=test");
  expect(requests).toEqual([]);

  await page.goto(`/garage/${id}?tab=service&tab=activity`);
  await expect(overview).toHaveAttribute("aria-selected", "true");
  await page.goto(`/garage/${id}#garage-ownership`);
  await expect(page.getByRole("tabpanel", { name: "Ownership" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Warranties", exact: true })).toHaveAttribute("aria-pressed", "true");
  if (adaptiveDetail) await tablist.getByRole("tab", { name: "Files", exact: true }).click();
  else await page.getByRole("button", { name: "Documents", exact: true }).click();
  await page.getByRole("button", { name: "Index an attachment", exact: true }).click();
  const documentTitle = page.getByLabel("Document title", { exact: true });
  await documentTitle.fill("Unsaved ownership document");
  await overview.click();
  await expect(page).toHaveURL(url => !url.hash && !url.search);
  await page.goBack();
  await expect(page).toHaveURL(url => url.search === (adaptiveDetail ? "?tab=files" : "?tab=ownership") && !url.hash);
  await expect(documentTitle).toBeVisible();
  await expect(documentTitle).toHaveValue("Unsaved ownership document");
});

test("switches collections without exposing a vehicle from the previous collection", async ({ page, request }) => {
  test.setTimeout(90_000);
  const { session, headers, group } = await setupGarage(request);
  const newGroup = await request.post("/api/v1/groups", { headers, data: { name: "Other Garage collection" } });
  expect(newGroup.ok()).toBeTruthy();
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Vehicle in first collection", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const enabled = await request.put(`/api/v1/entities/${id}/vehicle`, {
    headers,
    data: { kind: "motorcycle", requestKey: "collection-check" },
  });
  expect(enabled.ok()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=imports`);
  await expect(page.getByRole("heading", { name: "Vehicle in first collection" })).toBeVisible();
  const connectors = page.getByRole("region", { name: "Data connections" });
  await expect(connectors).toBeVisible();
  const collectionPicker = page.getByRole("combobox", { name: "Select Collection" });
  await collectionPicker.click();
  await page.getByRole("option", { name: "Other Garage collection" }).click();
  await expect(page.getByRole("alert")).toContainText(adaptiveDetail ? "Failed to load item" : "Could not load Garage");
  await expect(page.getByRole("heading", { name: "Vehicle in first collection" })).toHaveCount(0);
  await expect(connectors).toHaveCount(0);
  await collectionPicker.click();
  await page.getByRole("option", { name: group.name }).click();
  await expect(page.getByRole("heading", { name: "Vehicle in first collection" })).toBeVisible();
  await expect(connectors).toBeVisible();
});

test("reviews BMW access, keeps the grant secret transient, and revokes it", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 360, height: 760 });
  const { session, headers } = await setupGarage(request);
  const vehicle = await request.post("/api/v1/entities", { headers, data: { name: "Connector fixture", quantity: 1 } });
  expect(vehicle.ok()).toBeTruthy();
  const { id } = await vehicle.json();
  const path = `/api/v1/entities/${id}`;
  const profile = await request.put(`${path}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: "connector-profile" },
  });
  expect(profile.ok()).toBeTruthy();
  const meter = await request.post(`${path}/meters`, {
    headers,
    data: {
      name: "Fixture odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "km",
      primary: true,
      requestKey: "connector-meter",
    },
  });
  expect(meter.ok()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=imports`);
  const panel = page.getByRole("region", { name: "Data connections" });
  await panel.getByRole("button", { name: "Connect BMW CarData" }).click();
  await expect(panel.getByText(/compatible EU-market BMW/)).toBeVisible();
  await expect(panel.getByText(/Fixture odometer/)).toBeVisible();
  await expect(panel.getByRole("button", { name: "Generate secret" })).toBeDisabled();
  await panel.getByLabel("Allow reading the latest meter value and freshness").check();
  await panel.getByLabel(/I authorize the selected access/).check();
  await panel.getByRole("button", { name: "Generate secret" }).press("Enter");
  const field = panel.getByRole("textbox", { name: /Copy this secret/ });
  await expect(field).toBeVisible();
  const secret = await field.inputValue();
  expect(secret).toMatch(/^hbg_/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();

  const apiSecret = { Authorization: `Bearer ${secret}` };
  const readings = "/api/v1/garage/integration/readings";
  const sample = { value: "4000", unit: "km", observedAt: new Date(Date.now() - 5000).toISOString() };
  const result = await request.post(readings, { headers: apiSecret, data: sample });
  expect(await result.json()).toEqual({ status: "accepted" });
  await page.reload();
  await expect(field).toHaveCount(0);
  await expect(panel.getByText("Grant active")).toBeVisible();
  await panel.getByRole("button", { name: "Disconnect and revoke" }).click();
  await expect(panel.getByText("Disconnected", { exact: true })).toBeVisible();
  expect((await request.post(readings, { headers: apiSecret, data: sample })).status()).toBe(401);
  await page.getByRole("tab", { name: vehicleTab("Usage & Energy"), exact: true }).click();
  await expect(
    page
      .getByRole("region", { name: "Usage" })
      .getByRole("definition")
      .filter({ hasText: /BMW CarData$/ })
  ).toBeVisible();
});

test("reviews stored OBD-II codes on an existing issue", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 360, height: 760 });
  const { session, headers } = await setupGarage(request, "UTC");
  const vehicle = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Diagnostic fixture", quantity: 1 },
  });
  expect(vehicle.ok()).toBeTruthy();
  const { id } = await vehicle.json();
  const path = `/api/v1/entities/${id}`;
  const profile = await request.put(`${path}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: "diagnostic-profile" },
  });
  expect(profile.ok()).toBeTruthy();
  const observedAt = new Date(Date.now() - 5000).toISOString();
  const firstDate = observedAt.slice(0, 10);
  const created = await request.post(`${path}/issues`, {
    headers,
    data: { title: "Investigate engine light", firstDate, severity: "moderate", requestKey: "diagnostic-issue" },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id: issueId } = await created.json();
  const issuePath = `${path}/issues/${issueId}`;
  const existing = await request.post(`${issuePath}/observations`, {
    headers,
    data: {
      date: firstDate,
      source: "Manual check",
      finding: "Existing same-day finding",
      requestKey: "existing-diagnostic-history",
    },
  });
  expect(existing.ok(), await existing.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=imports`);
  const panel = page.getByRole("region", { name: "Data connections" });
  await panel.getByRole("button", { name: "Connect OBD-II" }).click();
  await expect(panel.getByText(/USB serial ELM327/)).toBeVisible();
  await expect(panel.getByLabel("Allow odometer submissions")).toHaveCount(0);
  await panel.getByLabel(/I authorize the selected access/).check();
  await panel.getByRole("button", { name: "Generate secret" }).click();
  const field = panel.getByRole("textbox", { name: /Copy this secret/ });
  await expect(field).toBeVisible();
  const secret = await field.inputValue();
  await panel.getByRole("button", { name: "Hide secret" }).click();
  await expect(field).toHaveCount(0);
  await page.getByRole("tab", { name: "Issues", exact: true }).click();
  const issues = page.getByRole("region", { name: "Issues and restoration" });
  await issues.getByRole("button", { name: "Investigate engine light" }).click();
  await expect(issues.getByRole("heading", { name: "Issue timeline" })).toBeVisible();
  await issues.getByRole("button", { name: "Add observation" }).click();
  const finding = issues.getByLabel("Technician finding");
  await finding.fill("Unsaved manual finding");
  await page.getByRole("tab", { name: vehicleTab("Imports"), exact: true }).click();
  await expect(panel.getByText("Never", { exact: true })).toBeVisible();

  const sample = { observedAt, codes: ["P0133"] };
  const diagnostics = "/api/v1/garage/integration/diagnostic-drafts";
  const adapterHeaders = { Authorization: `Bearer ${secret}` };
  const submitted = await request.post(diagnostics, { headers: adapterHeaders, data: sample });
  expect(await submitted.json()).toEqual({ status: "quarantined" });
  const replayed = await request.post(diagnostics, { headers: adapterHeaders, data: sample });
  expect(await replayed.json()).toEqual({ status: "duplicate" });
  const before = await (await request.get(issuePath, { headers })).json();
  expect(before.timeline.filter((event: { kind: string }) => event.kind === "observation")).toEqual([
    expect.objectContaining({ finding: "Existing same-day finding" }),
  ]);

  await expect(panel.getByText("P0133", { exact: true })).toHaveCount(0);
  await pullToRefresh(page);
  await page.getByRole("tab", { name: "Issues", exact: true }).click();
  await expect(issues.getByText("P0133", { exact: true })).toHaveCount(0);
  await page.getByRole("tab", { name: vehicleTab("Imports"), exact: true }).click();
  await expect(panel.getByText("P0133", { exact: true })).toBeVisible();
  await expect(panel.getByText("Never", { exact: true })).toHaveCount(0);
  await page.getByRole("tab", { name: "Issues", exact: true }).click();
  await expect(finding).toHaveValue("Unsaved manual finding");
  await page.getByRole("tab", { name: vehicleTab("Imports"), exact: true }).click();
  await panel.getByRole("button", { name: "Review stored codes" }).click();
  const targetIssue = panel.getByLabel("Existing issue");
  const approval = panel.getByLabel(/I reviewed these codes/);
  await targetIssue.selectOption(issueId);
  await expect(panel.getByRole("button", { name: "Confirm observation" })).toBeDisabled();
  await approval.check();
  const another = await request.post(diagnostics, { headers: adapterHeaders, data: { observedAt, codes: ["P0420"] } });
  expect(await another.json()).toEqual({ status: "quarantined" });
  await expect(panel.getByText("P0420", { exact: true })).toHaveCount(0);
  await pullToRefresh(page);
  await expect(panel.getByText("P0420", { exact: true })).toBeVisible();
  await expect(targetIssue).toHaveValue(issueId);
  await expect(approval).toBeChecked();
  await page.getByRole("tab", { name: "Issues", exact: true }).click();
  await expect(finding).toHaveValue("Unsaved manual finding");
  await page.getByRole("tab", { name: vehicleTab("Imports"), exact: true }).click();
  const refreshedTimeline = page.waitForResponse(response => {
    const url = new URL(response.url());
    return (
      response.request().method() === "GET" &&
      url.pathname === issuePath &&
      !["cursor", "beforeDate", "followupCursor"].some(key => url.searchParams.has(key))
    );
  });
  await panel.getByRole("button", { name: "Confirm observation" }).press("Enter");
  expect((await refreshedTimeline).ok()).toBeTruthy();
  await expect(panel.getByRole("status")).toContainText("Stored codes added to the issue history.");
  await expect(panel.getByText("P0133", { exact: true })).toHaveCount(0);
  await expect(panel.getByText("P0420", { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Issues", exact: true }).click();
  await expect(issues.getByText("P0133", { exact: true })).toBeVisible();
  await expect(issues.getByText("Existing same-day finding", { exact: true })).toBeVisible();
  await expect(finding).toHaveValue("Unsaved manual finding");
  const newest = await request.get(issuePath, { headers, params: { limit: 1 } });
  expect(newest.ok(), await newest.text()).toBeTruthy();
  const firstPage = await newest.json();
  expect(firstPage.state).toBe(before.state);
  expect(firstPage.timeline).toEqual([
    expect.objectContaining({ date: firstDate, source: "OBD-II (ELM327)", codes: ["P0133"] }),
  ]);
  expect(firstPage.nextTimeline).toEqual({ id: firstPage.timeline[0].id, date: firstDate });
  const older = await request.get(issuePath, {
    headers,
    params: { limit: 1, cursor: firstPage.nextTimeline.id, beforeDate: firstPage.nextTimeline.date },
  });
  expect(older.ok(), await older.text()).toBeTruthy();
  expect((await older.json()).timeline).toEqual([
    expect.objectContaining({ date: firstDate, finding: "Existing same-day finding" }),
  ]);
});

test.describe("collection recovery on a mounted Garage page", () => {
  test.use({ serviceWorkers: "block" });

  test("retries the first connector load after a temporary outage", async ({ page, request }) => {
    const { session, headers } = await setupGarage(request);
    const vehicle = await request.post("/api/v1/entities", { headers, data: { name: "Retry vehicle", quantity: 1 } });
    expect(vehicle.ok()).toBeTruthy();
    const { id } = await vehicle.json();
    const path = `/api/v1/entities/${id}`;
    const profile = await request.put(`${path}/vehicle`, {
      headers,
      data: { kind: "automobile", requestKey: "retry-connector-profile" },
    });
    expect(profile.ok()).toBeTruthy();
    await setSessionCookies(page, session);
    await page.route(`**${path}/connectors`, route => route.fulfill({ status: 503 }), { times: 1 });
    await page.goto(`/garage/${id}?tab=imports`);
    const panel = page.getByRole("region", { name: "Data connections" });
    await expect(panel.getByRole("alert")).toBeVisible();
    await panel.getByRole("button", { name: "Try again" }).click();
    await expect(panel.getByRole("button", { name: "Connect OBD-II" })).toBeVisible();
    await expect(panel.getByRole("alert")).toHaveCount(0);
  });

  test("shows why imports are unavailable when the vehicle is read-only and connections are restricted", async ({
    page,
    request,
  }) => {
    const { session, headers } = await setupGarage(request);
    const created = await request.post("/api/v1/entities", {
      headers,
      data: { name: "Read-only imports vehicle", quantity: 1 },
    });
    expect(created.ok()).toBeTruthy();
    const { id } = await created.json();
    const root = `/api/v1/entities/${id}`;
    const setup = await request.put(`${root}/vehicle`, {
      headers,
      data: { kind: "automobile", requestKey: crypto.randomUUID() },
    });
    expect(setup.ok()).toBeTruthy();
    await page.route(
      url => url.pathname === `${root}/${adaptiveDetail ? "detail-context" : "vehicle"}`,
      async route => {
        const response = await route.fetch();
        const json = await response.json();
        (adaptiveDetail ? json.garage : json).canWrite = false;
        await route.fulfill({ response, json });
      }
    );
    await page.route(
      url => url.pathname === `${root}/connectors`,
      route => route.fulfill({ status: 403 })
    );
    await setSessionCookies(page, session);
    const denied = page.waitForResponse(response => new URL(response.url()).pathname === `${root}/connectors`);
    await page.goto(`/garage/${id}?tab=imports`);
    expect((await denied).status()).toBe(403);
    const imports = page.getByRole("tabpanel", { name: vehicleTab("Imports") });
    await expect(imports.getByText("Document and mileage imports are unavailable for this vehicle.")).toBeVisible();
    await expect(imports.getByRole("region", { name: "Data connections" })).toHaveCount(0);
  });

  test("loads the validated collection and discards the previous list response", async ({ page, request }) => {
    const { session, headers, group } = await setupGarage(request);
    const created = await request.post("/api/v1/groups", { headers, data: { name: "Validated Garage collection" } });
    expect(created.ok()).toBeTruthy();
    const other = await created.json();

    const firstRequested = Promise.withResolvers<void>();
    const releasePrevious = Promise.withResolvers<void>();
    const previousFinished = Promise.withResolvers<void>();
    const vehiclesFor = (groupId: string, suffix: string) => ({
      groupId,
      enabled: true,
      canWrite: true,
      vehicles: [vehicleRow(`${suffix} vehicle`)],
    });

    const self = await request.get("/api/v1/users/self", { headers });
    expect(self.ok()).toBeTruthy();
    const user = (await self.json()).item as { id: string };
    // The previous selection belongs to this same account. A settings refresh
    // must not treat it as an unowned selection left over from another user.
    await page.addInitScript(
      ({ tenant, owner }) => {
        localStorage.setItem("homebox/preferences/owner", owner);
        localStorage.setItem("homebox/preferences/location", JSON.stringify({ collectionId: tenant }));
        sessionStorage.setItem("homebox/active-collection", tenant);
      },
      { tenant: group.id, owner: user.id }
    );
    await page.route(/\/api\/v1\/groups\/all$/, async route => {
      await firstRequested.promise;
      await route.fulfill({ json: [other] });
    });
    await page.route(/\/api\/v1\/garage\?/, async route => {
      const tenant = await route.request().headerValue("x-tenant");
      if (tenant === group.id) {
        firstRequested.resolve();
        await releasePrevious.promise;
        try {
          await route.fulfill({ json: vehiclesFor(group.id, "Previous collection") });
        } catch {
          // Switching collections can abort the in-flight request.
        } finally {
          previousFinished.resolve();
        }
        return;
      }
      expect(tenant).toBe(other.id);
      await route.fulfill({ json: vehiclesFor(other.id, "Validated collection") });
    });

    await setSessionCookies(page, session);
    await page.goto("/garage");
    try {
      await expect(page.getByRole("link", { name: /Validated collection vehicle/ })).toBeVisible();
    } finally {
      releasePrevious.resolve();
    }
    await previousFinished.promise;
    await expect(page.getByRole("link", { name: /Previous collection vehicle/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /Validated collection vehicle/ })).toBeVisible();
  });
  test("shows all loaded vehicles in cards and tables and retries a failed cursor", async ({ page, request }) => {
    const { session, group } = await setupGarage(request);
    const first = Array.from({ length: 12 }, (_, index) => vehicleRow(`Fixture motorcycle ${index + 1}`));
    const extra = vehicleRow("Next vehicle");
    const thumbnailId = crypto.randomUUID();
    const thumbnailRow = first[0]!;
    thumbnailRow.openIssues = 2;
    const photoRow = first[1]!;
    const photoId = crypto.randomUUID();
    Object.assign(thumbnailRow.item!, { imageId: crypto.randomUUID(), thumbnailId });
    Object.assign(photoRow.item!, { imageId: photoId });
    let failAppend = true;

    await page.route(/\/api\/v1\/entities\/[^/]+\/attachments\//, route =>
      route.fulfill({ path: "public/no-image.jpg" })
    );
    await page.route(
      url => url.pathname === "/api/v1/garage",
      async route => {
        const params = new URL(route.request().url()).searchParams;
        expect(params.get("includeItem")).toBe("true");
        expect(await route.request().headerValue("x-tenant")).toBe(group.id);
        const cursor = params.get("cursor");
        if (cursor) {
          expect(cursor).toBe(first[11]!.entityId);
          if (failAppend) {
            failAppend = false;
            await route.fulfill({ status: 500, json: { error: "Fixture request failed" } });
            return;
          }
        }
        await route.fulfill({
          json: {
            groupId: group.id,
            enabled: true,
            canWrite: true,
            vehicles: cursor ? [extra] : first,
            nextCursor: cursor ? null : first[11]!.entityId,
          },
        });
      }
    );

    await setSessionCookies(page, session);
    await page.goto("/garage");
    const rows = page.locator("main [data-list-row]");
    const more = page.getByRole("button", { name: "Load more" });
    await expect(rows).toHaveCount(12);
    await expect(rows.first().getByText("Vehicle inventory notes")).toBeVisible();
    await expect(rows.first().getByText(/2 open issues/)).toBeVisible();
    for (const [index, vehicle, attachmentId] of [
      [0, thumbnailRow, thumbnailId],
      [1, photoRow, photoId],
    ] as const) {
      const image = rows.nth(index).getByRole("img", { name: vehicle.name });
      const src = new URL((await image.getAttribute("src"))!, page.url());
      expect(src.pathname).toContain(`/entities/${vehicle.entityId}/attachments/${attachmentId}`);
      expect(src.searchParams.get("garagePhoto")).toBe("true");
    }
    await expect(rows.first().getByRole("link")).toHaveAttribute(
      "href",
      `/${adaptiveDetail ? "item" : "garage"}/${first[0]!.entityId}`
    );
    await more.click();
    await expect(page.getByRole("alert")).toContainText("Could not load Garage");
    await expect(rows).toHaveCount(12);
    await page.getByRole("button", { name: "Try again", exact: true }).click();
    await expect(rows).toHaveCount(13);
    await expect(rows.last().getByRole("heading", { name: "Next vehicle" })).toBeVisible();
    await expect(more).toBeHidden();
    await expect(page.getByRole("main").getByRole("checkbox")).toHaveCount(0);

    await page.getByRole("button", { name: "Table", exact: true }).click();
    await expect(page.getByRole("table").locator("[data-list-row]")).toHaveCount(13);
    await expect(rows.first().getByText(/2 open issues/)).toBeVisible();
    await expect(rows.last().getByRole("link", { name: /Next vehicle/ })).toHaveAttribute(
      "href",
      `/${adaptiveDetail ? "item" : "garage"}/${extra.entityId}`
    );
    await expect(page.getByRole("main").getByRole("checkbox")).toHaveCount(0);
    await expect(page.getByRole("main").getByRole("button", { name: "Table settings" })).toHaveCount(1);
  });
});

test.describe("usage forecasts", () => {
  test.use({ serviceWorkers: "block" });

  test("records a classic rollover and corrects it from the item on a narrow phone", async ({ page, request }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width: 360, height: 740 });
    const { session, headers } = await setupGarage(request);
    const car = await request.post("/api/v1/entities", {
      headers,
      data: { name: "Five-digit odometer fixture", quantity: 1 },
    });
    expect(car.ok()).toBeTruthy();
    const { id } = await car.json();
    const enabled = await request.put(`/api/v1/entities/${id}/vehicle`, {
      headers,
      data: { kind: "automobile", requestKey: "usage-profile" },
    });
    expect(enabled.ok()).toBeTruthy();
    await setSessionCookies(page, session);
    await page.goto(`/garage/${id}?tab=usage`);
    const usage = page.getByRole("region", { name: "Usage", exact: true });
    await usage.getByRole("button", { name: "Add meter" }).press("Enter");
    await usage.getByLabel("Meter name").fill("Odometer");
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await usage.getByRole("button", { name: "Record reading" }).click();
    await usage.getByLabel("Value shown on the counter").fill("99980");
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await expect(usage.getByText("99,980 mi").first()).toBeVisible();

    await usage.getByRole("button", { name: "Record reading" }).click();
    await usage.getByLabel("Value shown on the counter").fill("00025");
    await usage.getByLabel("What happened to the counter?").selectOption("rollover");
    await usage.getByLabel("Rollover capacity", { exact: true }).fill("100000");
    await usage.getByRole("button", { name: "Review change" }).click();
    await expect(usage.getByText("Known accumulated usage at this reading would be 45 mi.")).toBeVisible();
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await expect(usage.getByText("00025 mi", { exact: true })).toBeVisible();
    await expect(usage.getByText("45 mi", { exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();

    await page.goto(`/item/${id}?tab=equipment`);
    if (adaptiveDetail) await page.getByRole("tab", { name: "Usage", exact: true }).click();
    const latest = usage.getByRole("listitem").filter({ hasText: "Counter rolled over" });
    await latest.getByRole("button", { name: "Correct reading" }).click();
    await usage.getByLabel("Value shown on the counter").fill("00027");
    await usage.getByLabel("Reason for correction").fill("Checked the original note");
    await usage.getByRole("button", { name: "Review change" }).click();
    await expect(usage.getByText("Known accumulated usage at this reading would be 47 mi.")).toBeVisible();
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await latest.getByRole("button", { name: "Correction history" }).click();
    await expect(latest.getByText("Checked the original note")).toBeVisible();
    await usage.getByRole("button", { name: "Edit meter" }).click();
    await usage.getByLabel("Display unit").selectOption("km");
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await expect(usage.getByText("75.639168 km", { exact: true })).toBeVisible();
    await expect(usage.getByText("Estimated accumulated usage", { exact: true })).toBeVisible();

    await page.route(`**/api/v1/entities/${id}/meters/*`, async route => {
      const response = await route.fetch();
      const history = await response.json();
      history.forecast = {
        basis: "annual_override",
        estimatedKnown: "12345.8888888889",
        annualUse: "6789.2222222222",
        unit: "km",
        baselineDate: "2026-01-01",
        asOf: "2026-12-26",
      };
      await route.fulfill({ response, json: history });
    });
    await page.reload();
    await expect(usage.getByText(/^12,346 km ·/)).toBeVisible();
    await expect(usage.getByText("6,789 km per year from your estimate")).toBeVisible();
    await expect(usage.getByText("75.639168 km", { exact: true })).toBeVisible();
    await page.unrouteAll({ behavior: "wait" });

    const archived = await request.patch(`/api/v1/entities/${id}`, { headers, data: { archived: true } });
    expect(archived.ok()).toBeTruthy();
    await page.reload();
    await expect(usage.getByText("75.639168 km", { exact: true })).toBeVisible();
    await expect(usage.getByText("Estimated accumulated usage", { exact: true })).toHaveCount(0);
    await expect(usage.getByRole("button", { name: "Record reading", exact: true })).toHaveCount(0);
    await expect(usage.getByRole("button", { name: "Record historical reading" })).toBeVisible();

    const active = await request.patch(`/api/v1/entities/${id}`, {
      headers,
      data: { archived: false, confirmGarageResume: true },
    });
    expect(active.ok()).toBeTruthy();
    await page.reload();
    await expect(usage.getByText("Estimated accumulated usage", { exact: true })).toBeVisible();
  });
});

test("bulk deletion warns and confirms for an ordinary item with meter history", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { session, headers } = await setupGarage(request);
  const metered = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Fixture generator with meter", quantity: 1 },
  });
  const ordinary = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Fixture generator without meter", quantity: 1 },
  });
  expect(metered.ok()).toBeTruthy();
  expect(ordinary.ok()).toBeTruthy();
  const { id: meteredId } = await metered.json();
  const { id: ordinaryId } = await ordinary.json();
  const meter = await request.post(`/api/v1/entities/${meteredId}/meters`, {
    headers,
    data: {
      name: "Engine hours",
      mode: "counter",
      dimension: "duration",
      displayUnit: "h",
      requestKey: "meter for delete test",
    },
  });
  expect(meter.ok()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto("/search?q=Fixture+generator");
  const cards = page.getByRole("checkbox", { name: "Select Card" });
  await expect(cards).toHaveCount(2);
  await cards.nth(0).click();
  await cards.nth(1).click();
  const bar = page.getByRole("region", { name: "Selected items" });
  await expect(bar).toContainText("2 selected");
  await bar.getByRole("button", { name: "Delete" }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("Items with Garage history in this selection: 1.");
  await dialog.getByRole("button", { name: "Confirm" }).click();
  for (const id of [meteredId, ordinaryId]) {
    await expect.poll(async () => (await request.get(`/api/v1/entities/${id}`, { headers })).status()).toBe(404);
  }
});

// Connector lifecycle regressions use only the disposable Homebox API. No BMW
// account, vehicle, adapter service or real connector credential is required.
async function openConnectorLifecycleFixture(page: Page, request: APIRequestContext) {
  await page.setViewportSize({ width: 360, height: 760 });
  const { session, headers } = await setupGarage(request, "UTC");
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Connector lifecycle fixture", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const path = `/api/v1/entities/${id}`;
  expect(
    (
      await request.put(`${path}/vehicle`, {
        headers,
        data: { kind: "automobile", requestKey: "lifecycle-profile" },
      })
    ).ok()
  ).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${id}?tab=imports`);
  const panel = page.getByRole("region", { name: "Data connections" });
  await expect(panel).toBeVisible();
  return { path, panel, headers };
}

// Clicking a lower connector button can scroll the shell's main element,
// not the window. Start a genuine pull from its top, as the gesture requires.
async function pullConnectorRefresh(page: Page) {
  await page
    .locator("main")
    .first()
    .evaluate(async main => {
      window.scrollTo({ top: 0, behavior: "instant" });
      for (let el: Element | null = main; el && el !== document.body; el = el.parentElement) el.scrollTop = 0;
      await new Promise<void>(resolve => requestAnimationFrame(() => resolve()));
    });
  await pullToRefresh(page);
}

test.describe("connector lifecycle", () => {
  // Network failures here are explicit route fixtures. A registered PWA
  // worker can otherwise intercept a request before Playwright sees it.
  test.use({ serviceWorkers: "block" });

  test("connector meter failure does not claim a meter is missing and cancel clears the alert", async ({
    page,
    request,
  }) => {
    test.setTimeout(90_000);
    const { path, panel } = await openConnectorLifecycleFixture(page, request);
    const meters = `**${path}/meters*`;
    await page.route(meters, async route => {
      await route.fulfill({ status: 500, json: { error: "Synthetic failure" } });
    });
    await panel.getByRole("button", { name: "Connect BMW CarData" }).click();
    await expect(panel.getByRole("alert")).toBeVisible();
    await expect.soft(panel.getByText("Set up a primary distance meter before connecting BMW CarData.")).toHaveCount(0);
    await panel.getByRole("button", { name: "Cancel" }).click();
    await expect.soft(panel.getByRole("alert")).toHaveCount(0);
    await page.unroute(meters);
    await panel.getByRole("button", { name: "Connect BMW CarData" }).click();
    await expect(panel.getByText("Set up a primary distance meter before connecting BMW CarData.")).toBeVisible();
    await expect(panel.getByRole("alert")).toHaveCount(0);
  });

  test("connector one-time secret survives unrelated draft dismissal and failed revoke but not successful revoke", async ({
    page,
    request,
  }) => {
    test.setTimeout(90_000);
    const { path, panel, headers } = await openConnectorLifecycleFixture(page, request);
    await panel.getByRole("button", { name: "Connect OBD-II" }).click();
    await panel.getByLabel(/I authorize the selected access/).check();
    await panel.getByRole("button", { name: "Generate secret" }).click();
    const field = panel.getByRole("textbox", { name: /Copy this secret/ });
    await expect(field).toBeVisible();
    const syntheticSecret = await field.inputValue();
    await expect(panel.getByRole("button", { name: "Disconnect and revoke" })).toBeEnabled();
    // A separate permitted binding can be created/revoked locally without
    // changing the one-time secret for the OBD grant currently on screen.
    const meter = await request.post(`${path}/meters`, {
      headers,
      data: {
        name: "Synthetic distance meter",
        dimension: "distance",
        mode: "counter",
        displayUnit: "km",
        primary: true,
        requestKey: "other-grant-meter",
      },
    });
    expect(meter.ok()).toBeTruthy();
    const { id: meterId } = await meter.json();
    expect(
      (
        await request.post(`${path}/connectors`, {
          headers,
          data: {
            source: "bmw-cardata",
            meterId,
            allowReadings: true,
            allowSummary: false,
            consent: true,
            expiresAt: new Date(Date.now() + 86400_000).toISOString(),
          },
        })
      ).ok()
    ).toBeTruthy();
    await pullConnectorRefresh(page);
    const otherGrant = panel
      .getByRole("listitem")
      .filter({ has: page.getByRole("heading", { name: "BMW CarData (experimental)", exact: true }) });
    await otherGrant.getByRole("button", { name: "Disconnect and revoke" }).click();
    await expect(otherGrant.getByText("Disconnected", { exact: true })).toBeVisible();
    await expect(field).toHaveValue(syntheticSecret);
    const sample = {
      observedAt: new Date(Date.now() - 5000).toISOString(),
      codes: ["P0133"],
    };
    const submitted = await request.post("/api/v1/garage/integration/diagnostic-drafts", {
      headers: { Authorization: `Bearer ${syntheticSecret}` },
      data: sample,
    });
    expect(await submitted.json()).toEqual({ status: "quarantined" });
    await pullConnectorRefresh(page);
    await expect(panel.getByText("P0133", { exact: true })).toBeVisible();

    const drafts = `**${path}/connector-drafts/*`;
    await page.route(drafts, async route => {
      if (route.request().method() === "DELETE")
        await route.fulfill({
          status: 500,
          json: { error: "Synthetic failure" },
        });
      else await route.continue();
    });
    await panel.getByRole("button", { name: "Dismiss" }).click();
    await expect(panel.getByRole("alert")).toBeVisible();
    await expect.soft(field).toHaveValue(syntheticSecret, { timeout: 3000 });
    await pullConnectorRefresh(page);
    await expect.soft(panel.getByRole("alert")).toHaveCount(0);
    await expect(field).toHaveValue(syntheticSecret);
    await page.unroute(drafts);
    await panel.getByRole("button", { name: "Dismiss" }).click();
    await expect(panel.getByText("P0133", { exact: true })).toHaveCount(0);
    await expect(field).toHaveValue(syntheticSecret);

    const revokes = `**${path}/connectors/*`;
    await page.route(revokes, async route => {
      if (route.request().method() === "DELETE")
        await route.fulfill({
          status: 500,
          json: { error: "Synthetic failure" },
        });
      else await route.continue();
    });
    await panel.getByRole("button", { name: "Disconnect and revoke" }).click();
    await expect(panel.getByRole("alert")).toBeVisible();
    await expect(field).toHaveValue(syntheticSecret);
    await page.unroute(revokes);
    await panel.getByRole("button", { name: "Disconnect and revoke" }).click();
    await expect(
      panel
        .getByRole("listitem")
        .filter({ has: page.getByRole("heading", { name: "ELM327 OBD-II (experimental)", exact: true }) })
        .getByText("Disconnected", { exact: true })
    ).toBeVisible();
    await expect(field).toHaveCount(0);
  });

  test("connector forbidden refresh is hidden success and never restores a previously issued secret", async ({
    page,
    request,
  }) => {
    test.setTimeout(90_000);
    const { path, panel } = await openConnectorLifecycleFixture(page, request);
    await panel.getByRole("button", { name: "Connect OBD-II" }).click();
    await panel.getByLabel(/I authorize the selected access/).check();
    await panel.getByRole("button", { name: "Generate secret" }).click();
    const field = panel.getByRole("textbox", { name: /Copy this secret/ });
    await expect(field).toBeVisible();
    await expect(panel.getByRole("button", { name: "Disconnect and revoke" })).toBeEnabled();
    let refreshStatus = 403;
    await page.route(`**${path}/connectors*`, async route => {
      if (refreshStatus !== 200 && route.request().method() === "GET") {
        await route.fulfill({
          status: refreshStatus,
          json: { error: "Synthetic permission change" },
        });
      } else await route.continue();
    });
    const denied = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === `${path}/connectors` &&
        response.request().method() === "GET" &&
        response.status() === 403
    );
    await pullConnectorRefresh(page);
    expect((await denied).status()).toBe(403);
    await expect(panel).toHaveCount(0);
    await expect(page.getByText("Could not refresh. Showing what was loaded before.")).toHaveCount(0);
    refreshStatus = 200;
    const restored = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === `${path}/connectors` &&
        response.request().method() === "GET" &&
        response.status() === 200
    );
    await pullConnectorRefresh(page);
    expect((await restored).ok()).toBeTruthy();
    await expect(panel.getByText("Grant active")).toBeVisible();
    await expect(field).toHaveCount(0);
    // Hold a rotation response while permissions are lost. Even a late success
    // from the old scope must not resurrect a secret or configure form.
    let release!: () => void;
    const held = new Promise<void>(resolve => {
      release = resolve;
    });
    let responseStarted!: () => void;
    const started = new Promise<void>(resolve => {
      responseStarted = resolve;
    });
    await page.route(`**${path}/connectors/*/rotate`, async route => {
      const response = await route.fetch();
      responseStarted();
      await held;
      await route.fulfill({ response }).catch(() => undefined);
    });
    try {
      await panel.getByRole("button", { name: "Replace secret" }).click();
      await panel.getByLabel(/I authorize the selected access/).check();
      await panel.getByRole("button", { name: "Generate secret" }).click();
      await started;
      refreshStatus = 403;
      await pullConnectorRefresh(page);
      await expect(panel).toHaveCount(0);
      refreshStatus = 200;
    } finally {
      release();
    }
    await pullConnectorRefresh(page);
    await expect(panel.getByText("Grant active")).toBeVisible();
    await expect(field).toHaveCount(0);
    await expect(panel.getByRole("button", { name: "Generate secret" })).toHaveCount(0);

    // A genuine load error is still reported, rather than being treated as a
    // successfully hidden panel; a subsequent successful refresh clears it.
    refreshStatus = 500;
    await pullConnectorRefresh(page);
    await expect(panel.getByRole("alert")).toBeVisible();
    await expect(page.getByText("Could not refresh. Showing what was loaded before.")).toBeVisible();
    refreshStatus = 200;
    await pullConnectorRefresh(page);
    await expect(panel.getByRole("alert")).toHaveCount(0);
  });
});

test("component prior usage accepts French decimals and preserves the stored unit", async ({ page, request }) => {
  allowLocaleFallback("fr");
  const { session, headers } = await setupGarage(request);
  const identity = await request.get("/api/v1/users/self", { headers });
  expect(identity.ok()).toBeTruthy();
  const { item: user } = await identity.json();
  const settings = await request.put("/api/v1/users/self/settings", { headers, data: { language: "fr" } });
  expect(settings.ok()).toBeTruthy();
  const created = await request.post("/api/v1/entities", {
    headers,
    data: { name: "Fixture brake component", quantity: 1, tagIds: [] },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  const componentPath = `/api/v1/entities/${id}/components`;
  await setSessionCookies(page, session);
  await page.addInitScript(owner => {
    localStorage.setItem("homebox/preferences/location", JSON.stringify({ language: "fr" }));
    localStorage.setItem("homebox/preferences/owner", owner);
  }, user.id);
  await page.goto(`/item/${id}`);
  await page.getByRole("tab", { name: "Equipment" }).click();
  await page.getByRole("button", { name: "Register this item as a component" }).click();
  await page.getByRole("button", { name: "Record prior usage" }).click();
  await page.getByLabel("Meter name", { exact: true }).fill("Distance before fitting");
  const prior = page.getByRole("textbox", { name: "Prior usage", exact: true });
  await prior.fill(" 1,500 ");
  const form = prior.locator("xpath=ancestor::form");
  const save = form.locator("button[type=submit]");
  const nextSave = () =>
    page.waitForResponse(response => response.url().endsWith(componentPath) && response.request().method() === "PUT");
  const first = nextSave();
  await save.click();
  const saved = await first;
  expect(saved.ok()).toBeTruthy();
  const expected = [expect.objectContaining({ value: "1.500", unit: "mi" })];
  expect(saved.request().postDataJSON().priorUsage).toEqual(expected);
  const read = async () => {
    const response = await request.get(componentPath, { headers });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).components[0].priorUsage;
  };
  expect(await read()).toEqual(expected);
  await page.getByRole("button", { name: "Edit component details" }).click();
  await expect(prior).toHaveValue("1.500");
  const second = nextSave();
  await save.click();
  expect((await second).ok()).toBeTruthy();
  expect(await read()).toEqual(expected);
  await page.getByRole("button", { name: "Edit component details" }).click();
  await prior.fill("1,50,0");
  const rejected = nextSave();
  await save.click();
  expect((await rejected).ok()).toBeFalsy();
  await expect(page.getByRole("alert").filter({ hasText: "Could not record the installation change." })).toBeVisible();
  expect(await read()).toEqual(expected);
});
