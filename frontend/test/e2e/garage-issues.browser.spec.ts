import { expect, test, type APIRequestContext, type Page } from "../playwright";
import { setSessionCookies } from "./session";
import { choose } from "./form-controls";

test.use({ serviceWorkers: "block" });

async function issueCollection(request: APIRequestContext, currency?: string) {
  const email = `issues-${crypto.randomUUID()}@example.com`;
  const password = "Garage issue fixture password";
  expect(
    (await request.post("/api/v1/users/register", { data: { name: "Garage Issue Owner", email, password } })).status()
  ).toBe(204);
  const signedIn = await request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(signedIn.ok()).toBeTruthy();
  const session = await signedIn.json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const settings = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: currency ?? group.currency, garage: { enabled: true } },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();
  return { session, headers, group };
}

async function createIssueItem(request: APIRequestContext, headers: Record<string, string>, name: string) {
  const response = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
  expect(response.ok(), await response.text()).toBeTruthy();
  return response.json();
}

async function recordGarage(
  request: APIRequestContext,
  headers: Record<string, string>,
  path: string,
  data: Record<string, unknown>
) {
  const response = await request.post(path, { headers, data });
  expect(response.ok(), await response.text()).toBeTruthy();
  return response.json();
}

async function issueVehicle(request: APIRequestContext, profileEnabled = true) {
  const { session, headers, group } = await issueCollection(request);
  const item = await createIssueItem(request, headers, "Restoration test vehicle");
  const root = `/api/v1/entities/${item.id}`;
  if (profileEnabled) {
    const profile = await request.put(root + "/vehicle", {
      headers,
      data: { kind: "automobile", expectedRevision: 0, requestKey: "issue-profile" },
    });
    expect(profile.ok(), await profile.text()).toBeTruthy();
  }
  const repair = await request.post(root + "/visits", {
    headers,
    data: {
      requestKey: "paid-repair",
      title: "Balance wheels",
      date: "2026-03-15",
      payer: "current_owner",
      costKind: "actual",
      currency: group.currency,
      totalMinor: 10000,
      lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
    },
  });
  expect(repair.ok(), await repair.text()).toBeTruthy();
  const visit = await repair.json();
  return { session, headers, root, item, visit };
}

test("confirms a failed measured check and retains the linked visit on reopening", async ({ page, request }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const { session, root, headers, item, visit } = await issueVehicle(request);
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=issues`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await expect(panel.getByText("No open issues", { exact: true })).toBeVisible();
  await recordGarage(request, headers, root + "/issues", {
    requestKey: "second-issue-for-inspection-navigation",
    title: "Other open issue",
    severity: "low",
  });
  await panel.getByRole("button", { name: "Inspections", exact: true }).press("Enter");
  await panel.getByRole("button", { name: "Add checklist" }).click();
  await panel.getByLabel("Checklist name").fill("Road test");
  await panel.getByLabel("Check name", { exact: true }).fill("Wheel runout");
  await panel.getByLabel("Measurement unit (optional)").fill("mm");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await panel.getByRole("button", { name: "Record inspection" }).click();
  await panel.getByLabel("Inspection date").fill("2026-03-16");
  await choose(panel.getByRole("combobox", { name: "Result", exact: true }), "fail");
  await panel.getByLabel("Measured value (mm)").fill("1.25");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("1.25 mm")).toBeVisible();
  const before = await (await request.get(root + "/issues", { headers })).json();
  expect(before.openCount).toBe(1);
  await panel.getByRole("button", { name: "Review failed check" }).click();
  await panel.getByRole("button", { name: "Confirm new issue" }).click();
  await expect(panel.getByRole("heading", { name: "Wheel runout" })).toBeVisible();
  await panel.getByRole("button", { name: "Other open issue", exact: true }).click();
  await expect(panel.getByRole("heading", { name: "Other open issue" })).toBeVisible();
  await panel.getByRole("button", { name: "Inspections", exact: true }).click();
  await page.route(
    url => url.pathname.startsWith(root + "/issues/"),
    route => route.fulfill({ status: 503, json: { error: "Issue temporarily unavailable" } }),
    { times: 1 }
  );
  await panel.getByRole("button", { name: "View confirmed issue" }).click();
  await expect(panel.getByRole("alert")).toContainText("Issue temporarily unavailable");
  await panel.getByRole("button", { name: "Inspections", exact: true }).click();
  await panel.getByRole("button", { name: "View confirmed issue" }).click();
  await expect(panel.getByRole("heading", { name: "Wheel runout" })).toBeVisible();

  await panel.getByRole("button", { name: "Link repair visit" }).click();
  await choose(panel.getByRole("combobox", { name: "Recorded service visit", exact: true }), visit.id);
  await panel.getByLabel("Private notes").fill("Private bearing observation");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("Balance wheels", { exact: true })).toBeVisible();

  for (const [state, notes] of [
    ["resolved", "Passed road test"],
    ["reopened", "The vibration recurred"],
  ] as const) {
    await panel.getByRole("button", { name: "Change state" }).click();
    await choose(panel.getByRole("combobox", { name: "New state", exact: true }), state);
    await panel.getByLabel("Private notes").fill(notes);
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByText(notes, { exact: true })).toBeVisible();
  }
  await expect(panel.getByText("Balance wheels", { exact: true })).toBeVisible();
  await panel.getByRole("button", { name: "Customer history preview" }).click();
  const customer = panel.getByRole("heading", { name: "Customer history preview" }).locator("..");
  await expect(customer.getByText(/Repair attempt/)).toBeVisible();
  await expect(customer.getByText("Private bearing observation")).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});

test("refreshes an issue timeline after a linked repair date changes", async ({ page, request }) => {
  test.setTimeout(60_000);
  const { session, root, headers, item, visit } = await issueVehicle(request);
  const issue = await recordGarage(request, headers, root + "/issues", {
    requestKey: "timeline-cursor-issue",
    title: "Track repair chronology",
    severity: "low",
  });
  const issuePath = root + `/issues/${issue.id}`;
  await recordGarage(request, headers, issuePath + "/observations", {
    requestKey: "timeline-cursor-observation",
    date: "2026-03-14",
    source: "Road test",
    symptoms: "Vibration on road test",
  });
  await recordGarage(request, headers, issuePath + "/visits", {
    requestKey: "timeline-cursor-repair",
    visitId: visit.id,
  });
  // The opening event and the 28 newer observations put the visit at the page boundary.
  for (let index = 0; index < 28; index++) {
    await recordGarage(request, headers, issuePath + "/observations", {
      requestKey: `timeline-newer-observation-${index}`,
      date: "2026-03-16",
      source: "Road test",
      symptoms: "Later inspection",
    });
  }
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=issues`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await panel.getByRole("button", { name: "Track repair chronology" }).click();
  await expect(panel.getByText("Balance wheels", { exact: true })).toBeVisible();
  await expect(panel.getByText("Vibration on road test", { exact: true })).toHaveCount(0);

  const corrected = await request.put(root + `/visits/${visit.id}`, {
    headers,
    data: {
      ...visit,
      requestKey: "timeline-cursor-correction",
      expectedRevision: visit.revision,
      title: "Corrected wheel balance",
      date: "2026-03-13",
      lines: visit.lines.map((line: { id: string; operationKey: string; operationRevision: number }) => ({
        lineId: line.id,
        operationKey: line.operationKey,
        operationRevision: line.operationRevision,
      })),
    },
  });
  expect(corrected.ok(), await corrected.text()).toBeTruthy();
  await panel.getByRole("button", { name: "Load more", exact: true }).click();
  await expect(panel.getByRole("alert")).toContainText("repair attempt date changed");
  await panel.getByRole("button", { name: "Refresh timeline" }).click();
  await expect(panel.getByText("Vibration on road test", { exact: true })).toBeVisible();
  await expect(panel.getByText("Balance wheels", { exact: true })).toHaveCount(0);
  await panel.getByRole("button", { name: "Load more", exact: true }).click();
  await expect(panel.getByText("Corrected wheel balance", { exact: true })).toBeVisible();
});

test("keeps partial restoration work and its storage label without adding a repair charge", async ({
  page,
  request,
}) => {
  const { session, root, headers, item } = await issueVehicle(request);
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=issues`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await panel.getByRole("button", { name: "Restoration", exact: true }).click();
  await panel.getByRole("button", { name: "Add restoration project" }).click();
  await panel.getByLabel("Project name").fill("Preserve factory trim");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByRole("heading", { name: "Preserve factory trim" })).toBeVisible();
  await panel.getByRole("button", { name: "Add task" }).click();
  await panel.getByLabel("Task name").fill("Store original panels");
  await choose(panel.getByRole("combobox", { name: "Phase", exact: true }), "storage");
  await choose(panel.getByRole("combobox", { name: "Status", exact: true }), "blocked");
  await panel.getByLabel("Progress (%)").fill("40");
  await panel.getByLabel("Storage label").fill("Shelf A / box 3");
  await panel.getByLabel("How to reverse this change").fill("Reuse the original clips");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByRole("heading", { name: "Store original panels" })).toBeVisible();
  await expect(panel.getByText("Shelf A / box 3")).toBeVisible();
  const history = await (await request.get(root + "/service-history", { headers })).json();
  expect(history.visits).toHaveLength(1);
  expect(history.visits[0].totalMinor).toBe(10000);
});

test("uses registered restoration currency precision and keeps list refresh failures visible", async ({
  page,
  request,
}) => {
  const { session, headers } = await issueCollection(request, "iqd");
  const item = await createIssueItem(request, headers, "IQD restoration item");
  const root = `/api/v1/entities/${item.id}`;
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=issues`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await panel.getByRole("button", { name: "Restoration", exact: true }).click();
  await panel.getByRole("button", { name: "Add restoration project" }).click();

  const name = panel.getByLabel("Project name");
  const save = panel.getByRole("button", { name: "Save", exact: true });
  await name.fill("é".repeat(101));
  await save.click();
  await expect(panel.getByRole("alert").filter({ hasText: "must be at most 200 bytes" })).toBeVisible();
  await name.fill("Factory interior budget");
  await panel.getByRole("textbox", { name: /Budget.*IQD/i }).fill("12.345");
  await page.route(`**${root}/restoration-projects`, route => {
    if (route.request().method() !== "GET") return route.continue();
    return route.fulfill({ status: 503, json: { error: "Project list temporarily unavailable" } });
  });

  const saved = page.waitForResponse(
    response => response.url().endsWith(root + "/restoration-projects") && response.request().method() === "POST"
  );
  await save.click();
  expect((await saved).request().postDataJSON().budgetMinor).toBe(12345);
  await expect(panel.getByRole("heading", { name: "Factory interior budget" })).toBeVisible();
  await expect(panel.getByText(/12[.]345/)).toBeVisible();
  await expect(panel.getByRole("alert").filter({ hasText: "Project list temporarily unavailable" })).toBeVisible();

  await page.unroute(`**${root}/restoration-projects`);
  await panel.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(panel.getByRole("button", { name: "Factory interior budget" })).toBeVisible();
});

test("shows issue, inspection and restoration history for former vehicles without a profile", async ({
  page,
  request,
}) => {
  const { session, root, headers, item } = await issueVehicle(request, false);
  const record = (path: string, data: Record<string, unknown>) => recordGarage(request, headers, root + path, data);
  const issue = await record("/issues", { requestKey: "old-issue", title: "Retained vibration", severity: "high" });
  await record(`/issues/${issue.id}/transitions`, {
    requestKey: "retired-resolved",
    expectedRevision: 1,
    state: "resolved",
    notes: "Resolved after repair",
  });
  await record(`/issues/${issue.id}/transitions`, {
    requestKey: "retired-reopened",
    expectedRevision: 2,
    state: "reopened",
    notes: "Vibration recurred",
  });
  const checklist = await record("/inspection-checklists", {
    requestKey: "old-checklist",
    name: "Retained measurement",
    checks: [{ name: "Runout", unit: "mm" }],
  });
  await record("/inspections", {
    requestKey: "old-inspection",
    checklistId: checklist.id,
    checklistRevision: 1,
    date: "2026-03-17",
    answers: [{ outcome: "fail", value: "1.25" }],
  });
  await record("/restoration-projects", {
    requestKey: "old-project",
    name: "Retained restoration project",
    status: "active",
  });
  await setSessionCookies(page, session);

  for (const lifecycle of [{ archived: true }, { archived: false, soldDate: "2026-03-18" }]) {
    const saved = await request.put(root, {
      headers,
      data: { ...item, ...lifecycle, entityTypeId: item.entityType.id },
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
    const detail = await (await request.get(root + "/vehicle", { headers })).json();
    expect(detail).toMatchObject({ canEnable: false, hasIssueHistory: true });
    expect(detail.profile).toBeFalsy();
    const write = await request.post(root + `/issues/${issue.id}/transitions`, {
      headers,
      data: {
        requestKey: "retired-write",
        expectedRevision: 3,
        state: "resolved",
        notes: "A retired vehicle cannot record this change",
      },
    });
    expect(write.status()).toBe(409);

    await page.goto(`/garage/${item.id}`);
    const panel = page.getByRole("region", { name: "Issues and restoration" });
    await panel.getByRole("button", { name: /Retained vibration/ }).click();
    await expect(panel.getByText("Vibration recurred", { exact: true })).toBeVisible();
    const privateTimeline = panel.getByRole("heading", { name: "Issue timeline", exact: true }).locator("..");
    await expect(privateTimeline.locator("ol > li").first()).toContainText("Reopened");
    await expect(privateTimeline.locator("ol > li").nth(1)).toContainText("Resolved");
    await expect(privateTimeline.locator("ol > li").nth(2)).toContainText("Open");
    await expect(panel.getByRole("button", { name: "Change state" })).toHaveCount(0);
    await panel.getByRole("button", { name: "Customer history preview" }).click();
    const customer = panel.getByRole("heading", { name: "Customer history preview" }).locator("..");
    await expect(customer.getByRole("listitem").first()).toContainText("Reopened");
    await expect(customer.getByRole("listitem").nth(1)).toContainText("Resolved");
    await expect(customer.getByRole("listitem").nth(2)).toContainText("Open");

    await panel.getByRole("button", { name: "Inspections", exact: true }).click();
    await expect(panel.getByText("1.25 mm")).toBeVisible();
    await expect(panel.getByRole("button", { name: "Record inspection" })).toHaveCount(0);
    await expect(panel.getByRole("button", { name: "Review failed check" })).toHaveCount(0);
    await panel.getByRole("button", { name: "Restoration", exact: true }).click();
    await panel.getByRole("button", { name: /Retained restoration project/ }).click();
    await expect(panel.getByRole("heading", { name: "Retained restoration project" })).toBeVisible();
    await expect(panel.getByRole("button", { name: "Add task" })).toHaveCount(0);
  }
});

test("requires explicit deletion of items with only issue, inspection or restoration history", async ({
  page,
  request,
}) => {
  const { session, headers } = await issueCollection(request);
  await setSessionCookies(page, session);
  for (const recordType of ["issue", "inspection", "restoration"] as const) {
    const item = await createIssueItem(request, headers, `Delete ${recordType} history`);
    const root = `/api/v1/entities/${item.id}`;
    const record = (path: string, data: Record<string, unknown>) => recordGarage(request, headers, root + path, data);
    let expected: RegExp;
    let historyPath: string;
    if (recordType === "issue") {
      await record("/issues", { requestKey: "delete-issue", title: "Confirm issue removal", severity: "high" });
      expected = /1 issues/;
      historyPath = "/issues";
    } else if (recordType === "inspection") {
      const checklist = await record("/inspection-checklists", {
        requestKey: "delete-checklist",
        name: "Confirm inspection removal",
        checks: [{ name: "Lights" }],
      });
      await record("/inspections", {
        requestKey: "delete-inspection",
        checklistId: checklist.id,
        checklistRevision: 1,
        date: "2026-03-17",
        answers: [{ outcome: "pass" }],
      });
      expected = /1 inspection checklists, 1 inspection results/;
      historyPath = "/inspections";
    } else {
      await record("/restoration-projects", {
        requestKey: "delete-project",
        name: "Confirm restoration removal",
        status: "active",
      });
      expected = /1 restoration projects/;
      historyPath = "/restoration-projects";
    }
    const readHistory = () => request.get(root + historyPath, { headers });
    const preview = await request.get(root + "/deletion-preview", { headers });
    expect(preview.ok()).toBeTruthy();
    expect(await preview.json()).toMatchObject({ vehicleProfiles: 0, serviceVisits: 0 });
    const before = await (await readHistory()).json();
    await page.goto(`/item/${item.id}`);
    const openDelete = async () => {
      await page.getByRole("button", { name: "More actions", exact: true }).click();
      await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
      const dialog = page.getByRole("alertdialog");
      await expect(dialog.getByText(expected)).toBeVisible();
      return dialog;
    };
    await openDelete();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("alertdialog")).toHaveCount(0);
    expect(await (await readHistory()).json()).toEqual(before);
    await (await openDelete()).getByRole("button", { name: "Delete item", exact: true }).click();
    await expect(page).toHaveURL(/\/home$/);
    expect((await readHistory()).status()).toBe(404);
  }
});

test("reuses an indexed document across an issue and a restoration project", async ({ page, request }) => {
  const { session, headers } = await issueCollection(request);
  const item = await createIssueItem(request, headers, "Garage document link vehicle");
  const holder = await createIssueItem(request, headers, "Original document holder");
  const root = `/api/v1/entities/${item.id}`;
  const uploaded = await request.post(`/api/v1/entities/${holder.id}/attachments`, {
    headers,
    multipart: {
      name: "original-workshop-note.txt",
      file: { name: "original-workshop-note.txt", mimeType: "text/plain", buffer: Buffer.from("Workshop original") },
    },
  });
  expect(uploaded.ok(), await uploaded.text()).toBeTruthy();
  const attachmentId = (await uploaded.json()).attachments[0].id;
  const doc = await recordGarage(request, headers, root + "/garage-ownership/documents", {
    requestKey: "index-workshop-original",
    title: "Workshop measurements",
    category: "other",
    attachmentId,
  });
  await recordGarage(request, headers, root + "/issues", {
    requestKey: "document-issue",
    title: "Issue with document",
    severity: "high",
  });
  await recordGarage(request, headers, root + "/restoration-projects", {
    requestKey: "document-project",
    name: "Project with same document",
    status: "active",
  });
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}?tab=issues`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  const linkDocument = async () => {
    await panel.getByRole("button", { name: "Link labeled document", exact: true }).click();
    await choose(panel.getByRole("combobox", { name: "Labeled document", exact: true }), doc.id);
    await panel.getByRole("button", { name: "Link labeled document", exact: true }).click();
    const original = panel.getByRole("link", { name: "Workshop measurements", exact: true });
    await expect(original).toBeVisible();
    return original.getAttribute("href");
  };

  await panel.getByRole("button", { name: /Issue with document/ }).click();
  const issueURL = await linkDocument();
  await panel.getByRole("button", { name: "Customer history preview" }).click();
  const customer = panel.getByRole("heading", { name: "Customer history preview" }).locator("..");
  await expect(customer.getByText("Workshop measurements", { exact: true })).toHaveCount(0);
  await panel.getByRole("button", { name: "Restoration", exact: true }).click();
  await panel.getByRole("button", { name: /Project with same document/ }).click();
  const projectURL = await linkDocument();
  expect(projectURL).toBe(issueURL);
  expect(projectURL).toContain(`/entities/${holder.id}/attachments/${attachmentId}`);
  if (!projectURL) throw new Error("The indexed original link was missing");
  const original = await request.get(projectURL, { headers });
  expect(await original.text()).toBe("Workshop original");
  expect(original.headers()["cache-control"]).toBe("private, no-store");
  await panel.getByRole("button", { name: "Add task", exact: true }).click();
  const taskDraft = panel.getByLabel("Task name");
  await taskDraft.fill("Unsaved workshop task");
  const unlinks: string[] = [];
  await page.route(`**${root}/restoration-projects/*/documents/*/unlink`, async route => {
    unlinks.push(route.request().postDataJSON().requestKey);
    if (unlinks.length === 1) return route.fulfill({ status: 503, json: { error: "Fixture failure" } });
    await route.continue();
  });
  const unlinkAction = panel.getByRole("button", { name: "Unlink document", exact: true });
  await unlinkAction.click();
  await expect.poll(() => unlinks.length).toBe(1);
  await expect(unlinkAction).toBeEnabled();
  await panel.getByRole("button", { name: "Unlink document", exact: true }).click();
  await expect(panel.getByRole("link", { name: "Workshop measurements", exact: true })).toHaveCount(0);
  await expect(taskDraft).toHaveValue("Unsaved workshop task");
  expect(unlinks).toHaveLength(2);
  expect(unlinks[0]).toBe(unlinks[1]);
  await panel.getByRole("button", { name: "Issues", exact: true }).click();
  await panel.getByRole("button", { name: /Issue with document/ }).click();
  await expect(panel.getByRole("link", { name: "Workshop measurements", exact: true })).toHaveAttribute(
    "href",
    issueURL ?? ""
  );
});

test("A03 US13 paid winter repair leaves verification to owner", async ({ page, request }) =>
  verifyRepair(page, request, true));
test("A13 US30 appliance inspection and repair without a profile", async ({ page, request }) =>
  verifyRepair(page, request, false));
async function verifyRepair(page: Page, request: APIRequestContext, vehicle: boolean) {
  const { session, headers, group } = await issueCollection(request);
  const item = await createIssueItem(request, headers, vehicle ? "Winter wagon" : "Washing machine");
  const root = "/api/v1/entities/" + item.id;
  if (vehicle)
    expect(
      (await request.put(root + "/vehicle", { headers, data: { kind: "automobile", requestKey: "winter-wagon" } })).ok()
    ).toBeTruthy();
  await setSessionCookies(page, session);
  const check = vehicle ? "Slow leak on tire #314" : "Door seal leak";
  await page.goto("/garage/" + item.id + "?tab=issues");
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  const count = async () => (await (await request.get(root + "/issues", { headers })).json()).openCount;
  await panel.getByRole("button", { name: "Inspections", exact: true }).click();
  await panel.getByRole("button", { name: "Add checklist" }).click();
  await panel.getByLabel("Checklist name").fill("Winter check");
  await panel.getByLabel("Check name", { exact: true }).fill(check);
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await panel.getByRole("button", { name: "Record inspection" }).click();
  await panel.getByLabel("Inspection date").fill("2026-12-18");
  await choose(panel.getByRole("combobox", { name: "Result", exact: true }), "fail");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await panel.getByRole("button", { name: "Review failed check" }).click();
  await panel.getByRole("button", { name: "Confirm new issue" }).click();
  await expect(panel.getByRole("heading", { name: check })).toBeVisible();
  expect(await count()).toBe(1);
  const data = {
    requestKey: "winter-repair",
    title: "Winter repair",
    invoiceNumber: "1842",
    date: "2026-12-19",
    payer: "current_owner",
    costKind: "actual",
    currency: group.currency,
    totalMinor: 18450,
    lines: [
      {
        operationKey: vehicle ? "engine_oil.replace" : "vehicle.service",
        operationRevision: 1,
        notes: "Oil",
        amountMinor: 12650,
      },
      { operationKey: "vehicle.inspect", operationRevision: 1, notes: "Valve", amountMinor: 5800 },
    ],
  };
  const visit = await recordGarage(request, headers, root + "/visits", data);
  expect((await recordGarage(request, headers, root + "/visits", data)).id).toBe(visit.id);
  expect(visit.totalMinor).toBe(18450);
  await panel.getByRole("button", { name: "Link repair visit" }).click();
  await choose(panel.getByRole("combobox", { name: "Recorded service visit", exact: true }), visit.id);
  await panel.getByLabel("Private notes").fill("Private code 1842");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("Winter repair", { exact: true })).toBeVisible();
  expect(await count()).toBe(1);
  for (const [state, notes, n] of [
    ["resolved", "Pressure verified", 0],
    ["reopened", "Leak returned", 1],
  ] as const) {
    await panel.getByRole("button", { name: "Change state" }).click();
    await choose(panel.getByRole("combobox", { name: "New state", exact: true }), state);
    await panel.getByLabel("Private notes").fill(notes);
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByText(notes, { exact: true })).toBeVisible();
    expect(await count()).toBe(n);
  }
  await panel.getByRole("button", { name: "Customer history preview" }).click();
  const preview = panel.getByRole("heading", { name: "Customer history preview" }).locator("..");
  await expect(preview.getByText(/Repair attempt/)).toHaveCount(1);
  await expect(preview).not.toContainText("Private code");
  const ctx = await (await request.get(root + "/detail-context", { headers })).json();
  expect(ctx.profile).toBe(vehicle ? "vehicle" : "ordinary");
  if (vehicle) {
    const report = await (await request.get(root + "/ownership-costs", { headers })).json();
    expect(report.totals.amounts).toHaveLength(1);
    expect(JSON.stringify(report.totals.amounts)).toContain("184.50");
  }
}
