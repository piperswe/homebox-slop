import { addService, editServiceDetails, openServiceSetup } from "./garage-fixture";
import { expect, test, type APIRequestContext, type Locator, type Page } from "../playwright";
import { setSessionCookies } from "./session";
import { choose, offered } from "./form-controls";

test.use({ serviceWorkers: "block" });

/** How often a control offers a stored value. */
const times = async (control: Locator, value: string) => (await offered(control)).filter(one => one === value).length;

test("opens the prior service record from an item without a vehicle profile", async ({ page, request }) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request, false);
  const visit = await postServiceFixture(request, root + "/visits", headers, {
    title: "Prior inspection evidence",
    date: "2025-12-01",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Unprofiled item service",
    basis: "preventive",
    enabled: true,
  });
  await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, {
    name: "Periodic inspection",
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    operationRevision: 1,
    mode: "rolling",
    confirmed: true,
    limits: [{ variant: "subsequent", months: 12 }],
  });
  await setSessionCookies(page, session);
  await page.goto(`/item/${itemId}/maintenance`);
  const status = page.getByTestId("service-schedules");
  await expect(status.getByText("Prior service record")).toBeVisible();
  const source = status.getByRole("link", { name: "Prior inspection evidence" });
  await expect(source).toHaveAttribute("href", `/item/${itemId}/maintenance?visit=${visit.id}`);
  await source.click();
  await expect(page.getByRole("dialog", { name: "Prior inspection evidence" })).toBeVisible();
});

test("aborts a pending schedule delete when the collection changes", async ({ page, request }) => {
  const { session, headers, root, itemId, group } = await scheduleVehicle(request);
  const otherName = "Garage write cancellation collection";
  const planName = "Keep interrupted plan";
  await postServiceFixture(request, "/api/v1/groups", headers, { name: otherName });
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: planName,
    basis: "preventive",
    enabled: true,
  });
  const deletePath = `${root}/schedules/${plan.id}`;
  const deleting = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const finished = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === deletePath,
    async route => {
      deleting.resolve();
      await release.promise;
      try {
        await route.fulfill({ json: { id: plan.id } });
      } catch {
        // Some browsers close the intercepted request as soon as it aborts.
      } finally {
        finished.resolve();
      }
    }
  );
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await openServiceSetup(page);
  await panel.getByRole("button", { name: "Delete", exact: true }).click();
  const canceled = page.waitForEvent("requestfailed", {
    predicate: req => req.method() === "DELETE" && new URL(req.url()).pathname === deletePath,
  });
  try {
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete service plan" }).click();
    await deleting.promise;
    const picker = page.getByRole("combobox", { name: "Select collection" });
    await picker.click();
    await page.getByRole("option", { name: otherName }).click();
    await canceled;
    await expect(panel.getByText(planName)).toHaveCount(0);
    await picker.click();
    await page.getByRole("option", { name: group.name }).click();
    await addService(page, "Add plan");
    await panel.getByLabel("Name", { exact: true }).fill("New scope draft");
  } finally {
    release.resolve();
  }
  await finished.promise;
  await expect(panel.getByLabel("Name", { exact: true })).toHaveValue("New scope draft");
  await expect(panel.getByText(planName)).toBeVisible();
});

test("previews a service rule and shows a corrected interval in item and global Maintenance", async ({
  page,
  request,
}) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const email = `schedule-${crypto.randomUUID()}@example.com`;
  const password = "Schedule fixture password";
  expect(
    (await request.post("/api/v1/users/register", { data: { name: "Schedule Driver", email, password } })).status()
  ).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: group.name, currency: group.currency, garage: { enabled: true } },
      })
    ).ok()
  ).toBeTruthy();
  const item = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Service range fixture", quantity: 1 } })
  ).json();
  const root = `/api/v1/entities/${item.id}`;
  const profile = await request.put(`${root}/vehicle`, {
    headers,
    data: { kind: "automobile", expectedRevision: 0, requestKey: "schedule-vehicle-profile" },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const meterResponse = await request.post(`${root}/meters`, {
    headers,
    data: {
      name: "Odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      priorKnown: true,
      requestKey: "schedule-odometer",
    },
  });
  expect(meterResponse.ok()).toBeTruthy();
  const meter = await meterResponse.json();
  const visit = await request.post(`${root}/visits`, {
    headers,
    data: {
      requestKey: "schedule-oil-change",
      title: "Oil change",
      date: "2025-12-01",
      payer: "current_owner",
      costKind: "unknown",
      reading: {
        meterId: meter.id,
        observation: { at: { date: "2025-12-01", order: 1 }, rawValue: "8000", unit: "mi" },
      },
      lines: [{ operationKey: "engine_oil.replace", operationRevision: 1 }],
    },
  });
  expect(visit.ok(), await visit.text()).toBeTruthy();
  const readingResponse = await request.post(`${root}/meters/${meter.id}/readings`, {
    headers,
    data: {
      requestKey: "schedule-reading",
      at: { date: "2025-12-20", order: 1 },
      rawValue: "12482",
      unit: "mi",
    },
  });
  expect(readingResponse.ok()).toBeTruthy();
  const reading = await readingResponse.json();

  await setSessionCookies(page, session);
  await page.goto(`/item/${item.id}/maintenance`);
  const panel = page.getByTestId("service-schedules");
  await addService(page, "Add plan");
  await panel.getByLabel("Name", { exact: true }).fill("Factory intervals");
  await choose(panel.getByLabel("Plan type"), "manufacturer");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("Factory intervals", { exact: true })).toBeVisible();
  await addService(page, "Add rule");
  await panel.getByLabel("Name", { exact: true }).fill("Oil service interval");
  await choose(panel.getByLabel("Service operation"), "engine_oil.replace");
  const interval = panel.getByRole("group", { name: "Recurring interval" });
  await interval.getByRole("spinbutton", { name: "Months", exact: true }).fill("12");
  await choose(interval.getByLabel("Usage meter"), meter.id);
  await interval.getByRole("textbox", { name: "Threshold", exact: true }).fill("5000");
  await panel.getByLabel("Confirm this rule and its thresholds").check();
  await panel.getByRole("button", { name: "Preview rule" }).click();
  await expect(panel.getByText("518 mi", { exact: true })).toBeVisible();
  const storedRule = page.waitForResponse(response => {
    const path = new URL(response.url()).pathname;
    return path.startsWith(`${root}/schedules/`) && path.endsWith("/rules") && response.request().method() === "POST";
  });
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  const savedRule = await storedRule;
  expect(savedRule.ok(), await savedRule.text()).toBeTruthy();
  await expect(panel.getByText("Oil service interval", { exact: true }).first()).toBeVisible();
  await expect(panel.getByText("518 mi", { exact: true })).toBeVisible();

  const correction = await request.put(`${root}/meters/${meter.id}/readings/${reading.id}`, {
    headers,
    data: {
      requestKey: "schedule-reading-correction",
      expectedRevision: reading.revision,
      reason: "Checked the recorded reading",
      at: { date: "2025-12-20", order: 1 },
      rawValue: "12500",
      unit: "mi",
    },
  });
  expect(correction.ok(), await correction.text()).toBeTruthy();
  await page.reload();
  await expect(panel.getByText("500 mi", { exact: true })).toBeVisible();
  await page.goto(`/garage/${item.id}?tab=service`);
  await expect(panel.getByText("500 mi", { exact: true })).toBeVisible();
  await page.goto("/maintenance");
  await expect(page.getByRole("heading", { name: "Upcoming service" })).toBeVisible();
  await page.getByRole("listitem").filter({ hasText: "Oil service interval" }).locator("summary").click();
  await expect(page.getByText("500 mi", { exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Service range fixture" })).toHaveAttribute(
    "href",
    `/item/${item.id}/maintenance`
  );
});

test("previews the exact new or edited rule despite duplicate names and discards cancelled previews", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  await postServiceFixture(request, root + "/visits", headers, {
    title: "Preview inspection evidence",
    date: "2025-12-01",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Preview plan",
    basis: "preventive",
    enabled: true,
  });
  const existing = await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, {
    name: "Duplicate inspection",
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    operationRevision: 1,
    mode: "rolling",
    confirmed: true,
    limits: [{ variant: "subsequent", months: 12 }],
  });
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  const preview = panel.locator('section[aria-live="polite"]');
  await addService(page, "Add rule");
  await panel.getByLabel("Name", { exact: true }).fill(" Duplicate inspection ");
  await choose(panel.getByLabel("Service operation"), "vehicle.inspect");
  await panel
    .getByRole("group", { name: "Recurring interval" })
    .getByRole("spinbutton", { name: "Months", exact: true })
    .fill("6");
  await panel.getByLabel("Confirm this rule and its thresholds").check();
  const response = page.waitForResponse(res => res.url().endsWith("/rules/preview"));
  await panel.getByRole("button", { name: "Preview rule" }).click();
  const snapshot = await (await response).json();
  expect(snapshot.previewRuleId).toBeTruthy();
  expect(snapshot.previewRuleId).not.toBe(existing.id);
  expect(
    snapshot.plans
      .find((p: { id: string }) => p.id === plan.id)
      .rules.filter((r: { name: string }) => r.name === "Duplicate inspection")
  ).toHaveLength(2);
  await expect(preview.getByText("Duplicate inspection", { exact: true })).toBeVisible();
  await panel.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(preview).toHaveCount(0);
  const storedRuleRow = panel
    .locator("li")
    .filter({ hasText: "Duplicate inspection" })
    .filter({ has: page.getByRole("button", { name: "Earlier versions of this rule", exact: true }) });
  await storedRuleRow.getByRole("button", { name: "Edit", exact: true }).click();
  await panel.getByLabel("Name", { exact: true }).fill("Renamed inspection");
  await panel.getByRole("button", { name: "Preview rule" }).click();
  await expect(preview.getByText("Renamed inspection", { exact: true })).toBeVisible();
  await expect(preview.getByText("Duplicate inspection", { exact: true })).toHaveCount(0);

  const pending = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const finished = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname.endsWith("/preview"),
    async route => {
      const result = await route.fetch();
      pending.resolve();
      await release.promise;
      try {
        await route.fulfill({ response: result });
      } catch {
        // A cancelled preview can close the interception.
      } finally {
        finished.resolve();
      }
    },
    { times: 1 }
  );
  await panel.getByLabel("Name", { exact: true }).fill("Cancelled inspection");
  await panel.getByRole("button", { name: "Preview rule" }).click();
  await pending.promise;
  try {
    await panel.getByRole("button", { name: "Cancel", exact: true }).click();
  } finally {
    release.resolve();
  }
  await finished.promise;
  await expect(preview).toHaveCount(0);
  const unchanged = await (await request.get(root + "/schedules", { headers })).json();
  expect(unchanged.plans[0].rules).toHaveLength(1);
  expect(unchanged.plans[0].rules[0].name).toBe("Duplicate inspection");
  expect(unchanged.previewRuleId).toBeUndefined();
});

test("does not reopen a closed revision history or mix pending rule responses", async ({ page, request }) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Revision fixture",
    basis: "preventive",
    enabled: true,
  });
  for (const name of ["First revision rule", "Second revision rule"]) {
    await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, {
      name,
      target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
      operationRevision: 1,
      mode: "rolling",
      confirmed: true,
      limits: [{ variant: "subsequent", months: 12 }],
    });
  }
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await openServiceSetup(page);
  const first = panel
    .locator("li")
    .filter({ hasText: "First revision rule" })
    .getByRole("button", { name: "Earlier versions of this rule" });
  const second = panel
    .locator("li")
    .filter({ hasText: "Second revision rule" })
    .getByRole("button", { name: "Earlier versions of this rule" });
  const pending = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const finished = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname.endsWith("/revisions"),
    async route => {
      const response = await route.fetch();
      pending.resolve();
      await release.promise;
      try {
        await route.fulfill({ response });
      } catch {
        // An aborted read may close the interception.
      } finally {
        finished.resolve();
      }
    },
    { times: 1 }
  );
  await first.click();
  await pending.promise;
  try {
    await second.click();
    await expect(
      panel.getByRole("heading", { name: "Second revision rule · Earlier versions of this rule" })
    ).toBeVisible();
    await panel.getByRole("button", { name: "Close", exact: true }).click();
  } finally {
    release.resolve();
  }
  await finished.promise;
  // Allow the released HTTP response and its resulting Vue render to settle.
  await page.waitForTimeout(200);
  await expect(panel.getByRole("heading", { name: /Earlier versions of this rule/ })).toHaveCount(0);
});

test("blocks a duplicate revision-page request and preserves the revision sequence", async ({ page, request }) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Paged revisions fixture",
    basis: "preventive",
    enabled: true,
  });
  const ruleFields = {
    name: "Paged inspection",
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    operationRevision: 1,
    mode: "rolling",
    confirmed: true,
    limits: [{ variant: "subsequent", months: 12 }],
  };
  const rule = await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, ruleFields);
  const edited = await request.put(root + `/schedules/${plan.id}/rules/${rule.id}`, {
    headers,
    data: { ...ruleFields, name: "Paged inspection revised", expectedRevision: 1, requestKey: crypto.randomUUID() },
  });
  expect(edited.ok(), await edited.text()).toBeTruthy();
  const pending = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  let pages = 0;
  await page.route(
    url => url.pathname.endsWith("/revisions"),
    async route => {
      const url = new URL(route.request().url());
      url.searchParams.set("limit", "1");
      const response = await route.fetch({ url: url.href });
      if (url.searchParams.has("before")) {
        pages++;
        pending.resolve();
        await release.promise;
      }
      await route.fulfill({ response });
    }
  );
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await openServiceSetup(page);
  await panel.getByRole("button", { name: "Earlier versions of this rule" }).click();
  const more = panel.getByRole("button", { name: "Load more", exact: true });
  await more.click();
  await pending.promise;
  try {
    await expect(more).toBeDisabled();
    // Attempt the same input while the first page request is still pending.
    await more.dispatchEvent("click");
  } finally {
    release.resolve();
  }
  await expect(more).toHaveCount(0);
  const revisionList = panel
    .getByRole("heading", { name: "Paged inspection revised · Earlier versions of this rule" })
    .locator("..")
    .locator("ul > li");
  await expect(revisionList).toHaveCount(2);
  expect(pages).toBe(1);
});

test("excludes verified historical ranges ending after today even for a future preparation window", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  const initial = await (await request.get(root + "/schedules", { headers })).json();
  const today = initial.today as string;
  const after = (days: number) =>
    new Date(Date.parse(today + "T00:00:00Z") + days * 86_400_000).toISOString().slice(0, 10);
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Future checklist",
    basis: "track",
    enabled: true,
  });
  await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, {
    name: "Future preparation",
    mode: "preparation",
    confirmed: true,
    operationRevision: 1,
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    taskDays: 7,
  });
  await postServiceFixture(request, root + "/schedules/events", headers, {
    name: "Future track event",
    kind: "track",
    date: after(3),
    timeZone: "UTC",
  });
  const qualifying = await postServiceFixture(request, root + "/visits", headers, {
    title: "Today's qualifying inspection",
    date: today,
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  const future = await postServiceFixture(request, root + "/historical-services", headers, {
    title: "Range with a future endpoint",
    precision: "day",
    dateFrom: today,
    dateTo: today,
    confidence: "verified",
    provenance: "invoice",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  // The current backend rejects new future-ended historical ranges. Model a
  // legacy restored range on the otherwise real service-history response.
  await page.route(
    url => url.pathname.endsWith("/service-history"),
    async route => {
      const response = await route.fetch();
      const body = await response.json();
      for (const row of body.historical) {
        if (row.id === future.id) {
          row.precision = "range";
          row.dateTo = after(2);
        }
      }
      await route.fulfill({ response, json: body });
    }
  );
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(panel.getByLabel("What to do"), "complete");
  const choices = panel.getByRole("combobox", { name: "Qualifying service line" });
  await expect.poll(() => times(choices, qualifying.lines[0].id)).toBe(1);
  await expect.poll(() => offered(choices)).not.toContain(future.lines[0].id);
});

test("uses the authoritative event-local completion day even when the collection day is earlier", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId, group } = await scheduleVehicle(request);
  const changeZone = async (timeZone: string) => {
    const result = await request.put("/api/v1/groups", {
      headers,
      data: { name: group.name, currency: group.currency, garage: { enabled: true, timeZone } },
    });
    expect(result.ok(), await result.text()).toBeTruthy();
  };
  // Across these two zones the local calendar dates always differ; create a
  // legitimate date-only service at the first timezone then move collection.
  await changeZone("Pacific/Kiritimati");
  const ahead = await (await request.get(root + "/schedules", { headers })).json();
  const visit = await postServiceFixture(request, root + "/visits", headers, {
    title: "Event-local qualifying inspection",
    date: ahead.today,
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  await changeZone("Etc/GMT+12");
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Event-local preparation plan",
    basis: "track",
    enabled: true,
  });
  await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, {
    name: "Event-local preparation",
    mode: "preparation",
    confirmed: true,
    operationRevision: 1,
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    taskDays: 7,
  });
  await postServiceFixture(request, root + "/schedules/events", headers, {
    name: "Event-local track event",
    kind: "track",
    date: ahead.today,
    timeZone: "Pacific/Kiritimati",
  });
  const snapshot = await (await request.get(root + "/schedules", { headers })).json();
  expect(snapshot.today < ahead.today).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(panel.getByLabel("What to do"), "complete");
  const choices = panel.getByRole("combobox", { name: "Qualifying service line" });
  await expect.poll(() => times(choices, visit.lines[0].id)).toBe(1);
  await choose(choices, visit.lines[0].id);
  expect(snapshot.statuses[0].completionToday).toBe(ahead.today);
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByRole("button", { name: "Correct linked work" })).toBeVisible();
});

test("pages visit choices independently of historical work and links an older service once", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  await addPreparationChecklist(request, root, headers);
  const qualifying = await postServiceFixture(request, root + "/visits", headers, {
    title: "Older qualifying inspection",
    date: "2025-11-01",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  const historical = await postServiceFixture(request, root + "/historical-services", headers, {
    title: "Archived inspection",
    precision: "day",
    dateFrom: "2025-11-01",
    dateTo: "2025-11-01",
    confidence: "verified",
    provenance: "invoice",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  for (let index = 1; index <= 31; index++) {
    await postServiceFixture(request, root + "/visits", headers, {
      title: `Newer unrelated visit ${index}`,
      date: "2025-12-01",
    });
  }

  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(panel.getByLabel("What to do"), "complete");
  const choices = panel.getByRole("combobox", { name: "Qualifying service line" });
  await expect.poll(() => times(choices, historical.lines[0].id)).toBe(1);
  await expect.poll(() => offered(choices)).not.toContain(qualifying.lines[0].id);

  const nextPage = page.waitForRequest(request => new URL(request.url()).searchParams.has("historicalCursor"));
  const more = panel.getByRole("button", { name: "Load older service records" });
  await more.click();
  const cursor = new URL((await nextPage).url()).searchParams;
  expect(cursor.get("historicalCursor")).toBe("ffffffff-ffff-ffff-ffff-ffffffffffff");
  expect(cursor.get("cursor")).toBeTruthy();
  await expect.poll(() => times(choices, qualifying.lines[0].id)).toBe(1);
  await expect.poll(() => times(choices, historical.lines[0].id)).toBe(1);
  await expect(more).toHaveCount(0);
  await choose(choices, qualifying.lines[0].id);
  const commands: unknown[] = [];
  const linked: string[] = [];
  await page.route(
    url => url.pathname.endsWith("/schedules/completions"),
    async route => {
      commands.push(route.request().postDataJSON());
      const result = await route.fetch();
      expect(result.ok(), await result.text()).toBeTruthy();
      linked.push((await result.json()).id);
      if (commands.length === 1)
        await route.fulfill({ status: 502, json: { error: "Synthetic lost completion response" } });
      else await route.fulfill({ response: result });
    }
  );
  const save = panel.getByRole("button", { name: "Save", exact: true });
  await save.click();
  await expect(panel.getByRole("alert").filter({ hasText: "Synthetic lost completion response" })).toBeVisible();
  await save.click();
  await expect(panel.getByRole("button", { name: "Correct linked work" })).toHaveCount(1);
  expect(commands).toHaveLength(2);
  expect(commands[1]).toEqual(commands[0]);
  expect(linked[1]).toBe(linked[0]);
});

test("refreshes checklist status and choices when service work changes, keeping open plan drafts", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  await addPreparationChecklist(request, root, headers);
  const first = await postServiceFixture(request, root + "/visits", headers, {
    title: "Inspection to correct",
    date: "2025-11-01",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  const snapshot = await (await request.get(root + "/schedules", { headers })).json();
  await postServiceFixture(request, root + "/schedules/completions", headers, {
    occurrence: snapshot.statuses[0].occurrence,
    serviceLineId: first.lines[0].id,
  });

  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await expect(panel.getByRole("button", { name: "Correct linked work" })).toBeVisible();
  await addService(page, "Add plan");
  const draft = panel.getByLabel("Name", { exact: true });
  await draft.fill("Unsaved preventive plan");
  await page.getByRole("button", { name: "Service details" }).click();
  await editServiceDetails(page);
  await page.getByLabel("Completed date", { exact: true }).fill("2025-10-01");
  await page.route(
    `**${root}/schedules`,
    route => route.fulfill({ status: 500, json: { error: "Temporary fixture error" } }),
    { times: 1 }
  );
  await page.getByRole("button", { name: "Save service record" }).click();
  const loadAlert = panel.getByRole("alert").filter({ hasText: "Could not load Garage for this collection." });
  await expect(loadAlert).toBeVisible();
  await expect(draft).toHaveValue("Unsaved preventive plan");
  await panel.getByRole("button", { name: "Try again" }).click();
  await expect(panel.getByRole("button", { name: "Snooze, skip or link completed work" })).toBeVisible();
  await expect(loadAlert).toHaveCount(0);
  await expect(draft).toHaveValue("Unsaved preventive plan");
  await panel.getByRole("button", { name: "Cancel", exact: true }).click();
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(panel.getByLabel("What to do"), "complete");
  const choices = panel.getByRole("combobox", { name: "Qualifying service line" });
  await expect.poll(() => offered(choices)).not.toContain(first.lines[0].id);

  await addService(page, "Log service visit");
  await page.getByLabel("Title", { exact: true }).fill("Replacement inspection");
  await page.getByLabel("Completed date", { exact: true }).fill("2025-11-02");
  await page.getByRole("button", { name: "Add operation" }).click();
  await choose(page.getByRole("combobox", { name: "Operation", exact: true }), "vehicle.inspect");
  const savedVisit = page.waitForResponse(
    response => response.url().endsWith(root + "/visits") && response.request().method() === "POST"
  );
  await page.getByRole("button", { name: "Save service record" }).click();
  const replacement = await (await savedVisit).json();
  await expect
    .poll(async () => (await offered(choices, "label")).filter(label => label.includes("Replacement inspection")))
    .toHaveLength(1);
  await choose(choices, { label: /Replacement inspection/ });
  await expect(choices).toHaveAttribute("data-value", replacement.lines[0].id);
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByRole("button", { name: "Correct linked work" })).toBeVisible();

  await page.goto(`/item/${itemId}/maintenance?visit=${replacement.id}`);
  await editServiceDetails(page);
  await expect(panel.getByRole("button", { name: "Correct linked work" })).toBeVisible();
  await page.getByRole("button", { name: "Delete service record" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete service record" }).click();
  await expect(panel.getByRole("button", { name: "Snooze, skip or link completed work" })).toBeVisible();
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(panel.getByLabel("What to do"), "complete");
  const labels = await offered(choices, "label");
  expect(labels).toContain("Select completed work");
  expect(labels.filter(label => label.includes("Replacement inspection"))).toEqual([]);
});

for (const view of ["Garage detail", "item Maintenance"] as const) {
  test(`refreshes usage thresholds, forecasts and meter choices from ${view}`, async ({ page, request }) => {
    const { session, headers, root, itemId } = await scheduleVehicle(request);
    const meter = await postServiceFixture(request, root + "/meters", headers, {
      name: "Schedule odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      priorKnown: true,
      annualUse: "3650",
    });
    await postServiceFixture(request, root + "/visits", headers, {
      title: "Oil change with baseline",
      date: "2025-12-01",
      reading: {
        meterId: meter.id,
        observation: { at: { date: "2025-12-01", order: 1 }, rawValue: "8000", unit: "mi" },
      },
      lines: [{ operationKey: "engine_oil.replace", operationRevision: 1 }],
    });
    const plan = await postServiceFixture(request, root + "/schedules", headers, {
      name: "Usage intervals",
      basis: "manufacturer",
      enabled: true,
    });
    await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, {
      name: "Oil change every 5,000 mi",
      mode: "rolling",
      confirmed: true,
      operationRevision: 1,
      target: { operation: "engine_oil.replace", effect: "fluid_exchanged" },
      limits: [{ variant: "subsequent", meterId: meter.id, amount: "5000", unit: "mi" }],
    });

    await setSessionCookies(page, session);
    await page.goto(view === "Garage detail" ? `/garage/${itemId}?tab=service` : `/item/${itemId}/maintenance`);
    const panel = page.getByTestId("service-schedules");
    const usage = page.getByRole("region", { name: "Usage", exact: true });
    await expect(panel.getByText(/^[\d,]+ mi left$/)).toBeVisible();
    await addService(page, "Add rule");
    const draft = panel.getByLabel("Name", { exact: true });
    await draft.fill("Unsaved interval draft");
    const choices = panel.getByRole("group", { name: "Recurring interval" }).getByLabel("Usage meter");
    await choose(choices, meter.id);

    await page.getByRole("tab", { name: "Usage", exact: true }).click();
    await usage.getByRole("button", { name: "Record reading" }).click();
    await usage.getByLabel("Observation date").fill("2025-12-20");
    await usage.getByLabel("Value shown on the counter").fill("13500");
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
    await expect(panel.getByText("Overdue", { exact: true })).toBeVisible();
    await expect(panel.getByText("-500 mi", { exact: true })).toBeVisible();
    await expect(panel.getByText("Projected threshold date", { exact: true })).toHaveCount(0);

    await page.getByRole("tab", { name: "Usage", exact: true }).click();
    await page.getByRole("group", { name: "Usage" }).getByRole("button", { name: "Readings" }).click();
    await usage
      .getByRole("listitem")
      .filter({ hasText: "13,500 mi" })
      .getByRole("button", { name: "Correct reading" })
      .click();
    await usage.getByLabel("Value shown on the counter").fill("12500");
    await usage.getByLabel("Reason for correction").fill("Checked the original reading");
    await usage.getByRole("button", { name: "Review change" }).click();
    await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
    await expect(panel.getByText("Overdue", { exact: true })).toBeVisible();
    await page.getByRole("tab", { name: "Usage", exact: true }).click();
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
    await expect(panel.getByText("500 mi left", { exact: true })).toBeVisible();
    await expect(panel.getByText("500 mi", { exact: true })).toBeVisible();
    await expect(panel.getByText("Feb 8, 2026", { exact: true })).toBeVisible();

    // The history shows a visit's reading as it is corrected on the other tab.
    const oilChange = page.getByTestId("service-history").locator("ol > li").filter({ hasText: "Oil change with" });
    await expect(oilChange).toContainText("8,000 mi");
    await page.getByRole("tab", { name: "Usage", exact: true }).click();
    for (const [value, reason] of [
      ["8100", "Misread"],
      ["8000", "It was right"],
    ] as const) {
      await usage
        .getByRole("listitem")
        .filter({ hasText: value === "8100" ? "8,000 mi" : "8,100 mi" })
        .getByRole("button", { name: "Correct reading" })
        .click();
      await usage.getByLabel("Value shown on the counter").fill(value);
      await usage.getByLabel("Reason for correction").fill(reason);
      await usage.getByRole("button", { name: "Review change" }).click();
      await usage.getByRole("button", { name: "Save", exact: true }).click();
      await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
      await expect(oilChange).toContainText(value === "8100" ? "8,100 mi" : "8,000 mi");
      await page.getByRole("tab", { name: "Usage", exact: true }).click();
    }
    await usage.getByRole("button", { name: "Edit meter", exact: true }).click();
    await usage.getByLabel("Meter name").fill("Renamed schedule odometer");
    await usage.getByLabel("Expected annual use", { exact: false }).fill("7300");
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
    await expect(choices).toHaveText("Renamed schedule odometer");
    await expect(choices).toHaveAttribute("data-value", meter.id);
    await expect(panel.getByText("Jan 14, 2026", { exact: true })).toBeVisible();

    await page.getByRole("tab", { name: "Usage", exact: true }).click();
    await usage.getByRole("button", { name: "Add meter" }).click();
    await usage.getByLabel("Meter name").fill("Additional service meter");
    await usage.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
    await expect.poll(() => offered(choices, "label")).toContain("Additional service meter");
    await expect(choices).toHaveAttribute("data-value", meter.id);
    await expect(draft).toHaveValue("Unsaved interval draft");
  });
}

async function pullScheduleRefresh(page: Page) {
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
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
}

test("reports a failed schedule pull refresh while keeping selected completion history usable", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  await addPreparationChecklist(request, root, headers);
  const qualifying = await postServiceFixture(request, root + "/visits", headers, {
    title: "Qualifying existing inspection",
    date: "2025-11-01",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  const action = panel.getByLabel("What to do");
  await choose(action, "complete");
  const choices = panel.getByRole("combobox", { name: "Qualifying service line" });
  await choose(choices, qualifying.lines[0].id);
  await page.route(
    url => url.pathname === root + "/schedules",
    route =>
      route.fulfill({
        status: 500,
        json: { error: "Synthetic schedule refresh failure" },
      }),
    { times: 1 }
  );
  await pullScheduleRefresh(page);
  await expect(
    panel.getByRole("alert").filter({ hasText: "Could not load Garage for this collection." })
  ).toBeVisible();
  await expect(page.getByText(/Could not refresh\./)).toBeVisible();
  await expect(choices).toHaveAttribute("data-value", qualifying.lines[0].id);
  await expect(panel.getByRole("button", { name: "Save", exact: true })).toBeEnabled();

  // Both invalidation cases are legitimate status flags from the authoritative
  // projection. Simulate a concurrent change to the very same occurrence.
  for (const flag of ["cancelled", "applicabilityReview"] as const) {
    await page.route(
      url => url.pathname === root + "/schedules",
      async route => {
        const response = await route.fetch();
        const body = await response.json();
        if (flag === "cancelled") body.statuses[0].state = "cancelled";
        else body.statuses[0].applicabilityReview = true;
        await route.fulfill({ response, json: body });
      },
      { times: 1 }
    );
    await pullScheduleRefresh(page);
    await expect(action).toHaveCount(0);
    await expect(panel.getByRole("button", { name: "Snooze, skip or link completed work" })).toHaveCount(0);
    await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
    await pullScheduleRefresh(page);
    await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  }
});

test("does not paginate retained stale history while a new schedule snapshot is pending", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  await addPreparationChecklist(request, root, headers);
  const stale = await postServiceFixture(request, root + "/visits", headers, {
    title: "Removed qualifying inspection",
    date: "2025-11-01",
    lines: [{ operationKey: "vehicle.inspect", operationRevision: 1 }],
  });
  for (let n = 0; n < 31; n++) {
    await postServiceFixture(request, root + "/visits", headers, { title: `Earlier visit ${n}`, date: "2025-10-01" });
  }
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  await choose(panel.getByLabel("What to do"), "complete");
  const choices = panel.getByRole("combobox", { name: "Qualifying service line" });
  await expect.poll(() => times(choices, stale.lines[0].id)).toBe(1);
  const more = panel.getByRole("button", { name: "Load older service records" });
  await expect(more).toBeVisible();
  const pending = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const cursors: string[] = [];
  await page.route(
    url => url.pathname === root + "/service-history",
    async route => {
      const query = new URL(route.request().url()).searchParams;
      // Only the history list asks for a limit. It reads every page by itself.
      if (!query.has("limit")) cursors.push(query.get("cursor") ?? "");
      const response = await route.fetch();
      const body = await response.json();
      // Simulate an external deletion on an otherwise real service history read.
      body.visits = body.visits.filter((visit: { id: string }) => visit.id !== stale.id);
      await route.fulfill({ response, json: body });
    }
  );
  await page.route(
    url => url.pathname === root + "/schedules",
    async route => {
      const response = await route.fetch();
      pending.resolve();
      await release.promise;
      await route.fulfill({ response });
    },
    { times: 1 }
  );
  await pullScheduleRefresh(page);
  await pending.promise;
  try {
    await expect(more).toBeDisabled();
    await more.dispatchEvent("click");
    // The mounted ServicePanel also refreshes its first page. Only a nonempty
    // pagination cursor would prove a stale SchedulePanel request escaped.
    expect(cursors.every(cursor => !cursor)).toBeTruthy();
  } finally {
    release.resolve();
  }
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
  await expect.poll(() => offered(choices)).not.toContain(stale.lines[0].id);
  expect(cursors.length).toBeGreaterThan(0);
  expect(cursors.every(cursor => !cursor)).toBeTruthy();
});

for (const unavailable of [404, 409]) {
  test(`clears the old schedule state and editor after a ${unavailable} refresh`, async ({ page, request }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const { session, headers, root, itemId } = await scheduleVehicle(request);
    await addPreparationChecklist(request, root, headers);
    await setSessionCookies(page, session);
    await page.goto(`/garage/${itemId}?tab=service`);
    const panel = page.getByTestId("service-schedules");
    await addService(page, "Add plan");
    await panel.getByLabel("Name", { exact: true }).fill("Unsaved inaccessible draft");
    await page.route(
      url => url.pathname === root + "/schedules",
      route =>
        route.fulfill({
          status: unavailable,
          json: { error: "Fixture unavailable" },
        }),
      { times: 1 }
    );
    await pullScheduleRefresh(page);
    await expect(panel.getByText("Services", { exact: true })).toHaveCount(0);
    await expect(panel.getByText("Track checklist")).toHaveCount(0);
    await expect(panel.getByLabel("Name", { exact: true })).toHaveCount(0);
    await expect(panel.getByRole("heading", { name: "Upcoming", exact: true })).toBeVisible();
    await expect(panel.getByRole("heading", { name: "Service history", exact: true })).toBeVisible();
    await expect(page.getByText(/Could not refresh\./)).toBeVisible();
    await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
    await pullScheduleRefresh(page);
    await expect(panel.getByText("Services", { exact: true })).toBeVisible();
    await openServiceSetup(page);
    await expect(panel.getByRole("heading", { name: "Track checklist", exact: true })).toBeVisible();
    await expect(panel.getByLabel("Name", { exact: true })).toHaveCount(0);
  });
}

test("retains a condition's linked visit outside the first history page and can load its details", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  const historical = await postServiceFixture(request, root + "/visits", headers, {
    title: "Older linked condition visit",
    date: "2025-11-01",
  });
  for (let n = 0; n < 31; n++) {
    await postServiceFixture(request, root + "/visits", headers, {
      title: `Newer service ${n}`,
      date: "2025-12-01",
    });
  }
  await postServiceFixture(request, root + "/schedules/conditions", headers, {
    signal: "linked_condition",
    date: "2025-11-01",
    visitId: historical.id,
    verified: true,
    indicatedDue: true,
    afterService: true,
  });
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await openServiceSetup(page);
  await panel.getByText("Condition reports", { exact: true }).click();
  await panel
    .locator("li")
    .filter({ hasText: "linked_condition" })
    .getByRole("button", { name: "Edit", exact: true })
    .click();
  const choice = panel.getByRole("combobox", { name: "Service visit", exact: true });
  await expect(choice).toHaveAttribute("data-value", historical.id);
  await expect(choice).toContainText("not loaded");
  await panel.getByRole("button", { name: "Load older service records", exact: true }).click();
  await expect(choice).toContainText("Older linked condition visit");
  await expect(choice).toHaveAttribute("data-value", historical.id);
});

async function scheduleVehicle(request: APIRequestContext, withProfile = true) {
  const email = `checklist-${crypto.randomUUID()}@example.com`;
  const password = "Schedule checklist fixture";
  const register = await request.post("/api/v1/users/register", {
    data: { name: "Checklist fixture", email, password },
  });
  expect(register.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const enable = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(enable.ok(), await enable.text()).toBeTruthy();
  const item = await postServiceFixture(request, "/api/v1/entities", headers, {
    name: "Checklist vehicle",
    quantity: 1,
  });
  const root = `/api/v1/entities/${item.id}`;
  if (withProfile) {
    const profile = await request.put(root + "/vehicle", {
      headers,
      data: { kind: "automobile", expectedRevision: 0, requestKey: "checklist-profile" },
    });
    expect(profile.ok(), await profile.text()).toBeTruthy();
  }
  return { session, headers, root, group, itemId: item.id as string };
}

async function postServiceFixture(
  request: APIRequestContext,
  path: string,
  headers: Record<string, string>,
  data: Record<string, unknown>
) {
  const result = await request.post(path, {
    headers,
    data: { requestKey: crypto.randomUUID(), payer: "current_owner", costKind: "unknown", ...data },
  });
  expect(result.ok(), await result.text()).toBeTruthy();
  return result.json();
}

async function addPreparationChecklist(request: APIRequestContext, root: string, headers: Record<string, string>) {
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Track checklist",
    basis: "track",
    enabled: true,
  });
  await postServiceFixture(request, root + `/schedules/${plan.id}/rules`, headers, {
    name: "Preparation inspection",
    mode: "preparation",
    confirmed: true,
    operationRevision: 1,
    target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
    taskDays: 7,
  });
  await postServiceFixture(request, root + "/schedules/events", headers, {
    name: "Track event",
    kind: "track",
    date: "2025-11-02",
    timeZone: "UTC",
  });
}

test("replays an actually committed clone after a lost response without creating a duplicate", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  const plan = await postServiceFixture(request, root + "/schedules", headers, {
    name: "Original plan",
    basis: "preventive",
    enabled: true,
  });
  const path = root + `/schedules/${plan.id}/clone`;
  const commands: unknown[] = [];
  const committedIds: string[] = [];
  await page.route(
    url => url.pathname === path,
    async route => {
      commands.push(route.request().postDataJSON());
      const result = await route.fetch();
      expect(result.ok(), await result.text()).toBeTruthy();
      committedIds.push((await result.json()).id);
      if (commands.length === 1) {
        await route.fulfill({ status: 502, json: { error: "Synthetic lost response" } });
      } else {
        await route.fulfill({ response: result });
      }
    }
  );
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await openServiceSetup(page);
  await panel.getByRole("button", { name: "Clone", exact: true }).click();
  await panel.getByLabel("New plan name").fill("Copied plan");
  const clone = panel.locator("form").getByRole("button", { name: "Clone", exact: true });
  await clone.click();
  await expect(panel.getByRole("alert").filter({ hasText: "Synthetic lost response" })).toBeVisible();
  await clone.click();
  await expect(panel.getByText("Copied plan", { exact: true })).toHaveCount(1);
  expect(commands).toHaveLength(2);
  expect(commands[1]).toEqual(commands[0]);
  expect(committedIds[1]).toBe(committedIds[0]);
  const snapshot = await (await request.get(root + "/schedules", { headers })).json();
  expect(snapshot.plans.filter((p: { name: string }) => p.name === "Copied plan")).toHaveLength(1);

  // Once the first command is acknowledged, a deliberately new identical
  // clone is a new action, not another retry of the old command.
  await panel
    .locator("article")
    .filter({ hasText: "Original plan" })
    .getByRole("button", { name: "Clone", exact: true })
    .click();
  await panel.getByLabel("New plan name").fill("Copied plan");
  await clone.click();
  await expect(panel.getByText("Copied plan", { exact: true })).toHaveCount(2);
  expect(commands).toHaveLength(3);
  expect(commands[2]).not.toEqual(commands[1]);
  expect(committedIds[2]).not.toBe(committedIds[1]);
});

test("drops the hidden skip reason and replays an unchanged snooze decision after a lost response", async ({
  page,
  request,
}) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  await addPreparationChecklist(request, root, headers);
  const initial = await (await request.get(root + "/schedules", { headers })).json();
  // The event is in UTC. Allow for its date to be a day ahead of the collection date.
  const snoozeDay = new Date(Date.parse(initial.today + "T00:00:00Z") + 2 * 86_400_000).toISOString().slice(0, 10);
  const commands: Record<string, unknown>[] = [];
  await page.route(
    url => url.pathname.endsWith("/schedules/decisions"),
    async route => {
      commands.push(route.request().postDataJSON());
      const result = await route.fetch();
      expect(result.ok(), await result.text()).toBeTruthy();
      if (commands.length === 1)
        await route.fulfill({ status: 502, json: { error: "Synthetic lost decision response" } });
      else await route.fulfill({ response: result });
    }
  );
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  await panel.getByRole("button", { name: "Snooze, skip or link completed work" }).click();
  const action = panel.getByLabel("What to do");
  await choose(action, "skip");
  await panel.getByLabel("Reason", { exact: true }).fill("Ignore this hidden fixture reason");
  await choose(action, "snooze");
  await panel.getByLabel("Snooze until", { exact: true }).fill(snoozeDay);
  const save = panel.getByRole("button", { name: "Save", exact: true });
  await save.click();
  await expect(panel.getByRole("alert").filter({ hasText: "Synthetic lost decision response" })).toBeVisible();
  const updated = page.waitForResponse(r => new URL(r.url()).pathname === root + "/detail-context" && r.ok());
  await save.click();
  await expect(action).toHaveCount(0);
  const summary = await (await updated).json();
  await page.getByRole("tab", { name: "Overview", exact: true }).click();
  if (summary.workDeferred) await expect(page.getByText("Scheduled work is deferred")).toBeVisible();
  expect(summary.workUnavailable).toBe(false);
  expect(commands).toHaveLength(2);
  expect(commands[0]?.reason).toBe("");
  expect(commands[1]).toEqual(commands[0]);
});

test("reapplies a superseded snooze date as a new intent after a lost acknowledgement", async ({ page, request }) => {
  const { session, headers, root, itemId } = await scheduleVehicle(request);
  await addPreparationChecklist(request, root, headers);
  const initial = await (await request.get(root + "/schedules", { headers })).json();
  const day = (offset: number) =>
    new Date(Date.parse(initial.today + "T00:00:00Z") + offset * 86_400_000).toISOString().slice(0, 10);
  // Dates must be in the future in both the event zone and the collection zone.
  const a = day(2);
  const b = day(3);
  const commands: Record<string, unknown>[] = [];
  await page.route(
    url => url.pathname.endsWith("/schedules/decisions"),
    async route => {
      commands.push(route.request().postDataJSON());
      const result = await route.fetch();
      expect(result.ok(), await result.text()).toBeTruthy();
      if (commands.length === 1) await route.fulfill({ status: 502, json: { error: "Synthetic lost decision A" } });
      else await route.fulfill({ response: result });
    }
  );
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const panel = page.getByTestId("service-schedules");
  const manage = panel.getByRole("button", { name: "Snooze, skip or link completed work" });
  const save = panel.getByRole("button", { name: "Save", exact: true });
  const until = panel.getByLabel("Snooze until", { exact: true });
  await manage.click();
  await until.fill(a);
  await save.click();
  await expect(panel.getByRole("alert").filter({ hasText: "Synthetic lost decision A" })).toBeVisible();
  await until.fill(b);
  await save.click();
  await expect(until).toHaveCount(0);
  await manage.click();
  await until.fill(a);
  await save.click();
  await expect(until).toHaveCount(0);
  expect(commands).toHaveLength(3);
  expect(commands[2]?.requestKey).not.toBe(commands[0]?.requestKey);
  const snapshot = await (await request.get(root + "/schedules", { headers })).json();
  expect(snapshot.statuses[0].decision.untilDate).toBe(a);
});
