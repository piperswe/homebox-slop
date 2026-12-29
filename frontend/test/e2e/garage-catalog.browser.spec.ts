import { expect, test, type APIRequestContext, type Page } from "../playwright";
import { addService } from "./garage-fixture";
import { setSessionCookies } from "./session";
import { choose } from "./form-controls";

test("adopts an edited offline catalog interval and retains its published value", async ({ page, request }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const { headers, base, itemId, session } = await catalogVehicle(request, "Velotric", "Fold 1");
  const capabilities = {
    identifierFormat: "frame",
    wheelLayout: "inline",
    propulsion: "electric_assist",
    finalDrive: "chain",
    suspension: "none",
    battery: "none",
    distanceUnit: "none",
    ridingHours: true,
    registration: false,
  };
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "bicycle",
      modelYear: 2024,
      market: "US",
      trim: "Original trim label",
      requestKey: "catalog-profile",
      capabilities,
    },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/item/${itemId}/maintenance`);
  let catalog = page.getByTestId("garage-catalog");
  await addService(page, "Find recommendations");
  await expect(catalog.getByText("Recurring interval · 6 month", { exact: true })).toBeVisible();
  await catalog.getByRole("checkbox", { name: "Inspect bicycle drivetrain" }).check();
  await expect(catalog.getByLabel(/Verified starting lifetime amount/)).toHaveCount(0);
  await catalog.getByLabel("Verified starting date").fill("2026-01-01");
  await catalog.getByRole("checkbox", { name: "Edit this interval" }).check();
  await catalog.getByRole("spinbutton", { name: "Months", exact: true }).fill("8");
  await catalog.getByRole("button", { name: "Preview selected rules" }).click();
  let preview = catalog.getByTestId("catalog-preview");
  await expect(preview.getByText("8 Months", { exact: false })).toBeVisible();
  const before = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(before.plans).toEqual([]);
  await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("status")).toContainText("Selected recommendations were saved");
  const after = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(after.plans).toHaveLength(1);
  expect(after.plans[0].rules).toHaveLength(1);
  expect(after.plans[0].rules[0].limits[0]).toMatchObject({ months: 8, sourceMonths: 6 });
  expect(after.plans[0].rules[0].catalogSource.rule.operation).toBe("drivetrain.inspect");

  const planId = after.plans[0].id;
  const roleIds: string[] = [];
  for (const position of ["front", "rear"]) {
    const role = await request.post(`${base}/equipment-roles`, {
      headers,
      data: {
        name: `${position} drivetrain`,
        component: "drivetrain",
        position,
        requestKey: `role-${position}`,
      },
    });
    expect(role.ok(), await role.text()).toBeTruthy();
    roleIds.push((await role.json()).id);
  }
  const openCatalog = async (page: Page) => {
    const plan = catalog.getByRole("combobox", { name: "Manufacturer plan" });
    await expect(async () => {
      if (!(await plan.isVisible())) await addService(page, "Find recommendations");
      await expect(plan).toBeVisible({ timeout: 1500 });
    }).toPass({ timeout: 12000 });
    return plan;
  };
  await page.reload();
  for (const position of ["front", "rear"]) {
    await choose(await openCatalog(page), planId);
    await catalog.getByRole("checkbox", { name: `Inspect bicycle drivetrain ${position} drivetrain` }).check();
    await catalog.getByRole("button", { name: "Preview selected rules" }).click();
    await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
    await expect(catalog.getByRole("combobox", { name: "Manufacturer plan" })).toHaveCount(0);
    // Read the revised plan before starting the next per-position adoption.
    await page.reload();
  }
  const scoped = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(scoped.plans[0].rules).toHaveLength(3);
  const savedRear = scoped.plans[0].rules.find(
    (rule: { target: { roleId: string } }) => rule.target.roleId === roleIds[1]
  );
  expect(savedRear).toBeDefined();

  const correction = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "bicycle",
      modelYear: 2024,
      market: "US",
      trim: "Corrected trim label",
      requestKey: "catalog-profile-corrected",
      expectedRevision: (await profile.json()).profile.revision,
      capabilities,
    },
  });
  expect(correction.ok(), await correction.text()).toBeTruthy();
  const context = page.context();
  await page.close();
  const reviewPage = await context.newPage();
  await reviewPage.setViewportSize({ width: 390, height: 844 });
  await reviewPage.goto(`/item/${itemId}/maintenance`);
  catalog = reviewPage.getByTestId("garage-catalog");
  preview = catalog.getByTestId("catalog-preview");
  await expect(await openCatalog(reviewPage)).toHaveAttribute("data-value", planId);
  await catalog
    .getByRole("checkbox", { name: /Inspect bicycle drivetrain rear drivetrain Reconfirm applicability/ })
    .check();
  await catalog.getByRole("button", { name: "Preview selected rules" }).click();
  await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("combobox", { name: "Manufacturer plan" })).toHaveCount(0);
  const reconfirmed = await (await request.get(`${base}/schedules`, { headers })).json();
  const revised = reconfirmed.plans[0].rules.find((rule: { id: string }) => rule.id === savedRear.id);
  expect(revised.revision).toBe(savedRear.revision + 1);
  expect(
    reconfirmed.statuses.filter((status: { applicabilityReview: boolean }) => status.applicabilityReview)
  ).toHaveLength(2);
});

test("keeps the rolling first-service draft when meter and service evidence refresh", async ({ page, request }) => {
  const { headers, base, itemId, session } = await catalogVehicle(request, "KTM", "500 EXC-F");
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "motorcycle",
      modelYear: 2024,
      market: "US",
      trim: "Standard",
      propulsion: "combustion",
      requestKey: "ktm-profile",
    },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const meter = await request.post(`${base}/meters`, {
    headers,
    data: {
      name: "Catalog odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      primary: true,
      priorKnown: true,
      requestKey: "ktm-meter",
    },
  });
  expect(meter.ok(), await meter.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const catalog = page.getByTestId("garage-catalog");
  await addService(page, "Find recommendations");
  await choose(catalog.getByRole("combobox", { name: "Model Code" }), "F8575X9");
  await catalog.getByRole("button", { name: "Check applicability" }).click();
  const choice = catalog.getByRole("checkbox", { name: "Change engine oil", exact: true });
  await choice.check();
  const phase = catalog.getByRole("combobox", { name: "Starting interval" });
  await expect(phase).toHaveAttribute("data-value", "");
  await choose(phase, "initial");
  const date = catalog.getByLabel("Verified starting date");
  await date.fill("2025-12-01");
  const first = catalog.getByRole("group", { name: "Initial interval", exact: true });
  const lifetime = first.getByLabel("Verified starting lifetime amount (mi)");
  await lifetime.fill("0");
  const previewButton = catalog.getByRole("button", { name: "Preview selected rules" });
  const response = page.waitForResponse(
    r => r.url().endsWith(`${base}/catalog/preview`) && r.request().method() === "POST"
  );
  await previewButton.click();
  const original = await response;
  const payload = original.request().postDataJSON();
  expect(original.ok(), await original.text()).toBeTruthy();
  const { token } = await original.json();
  const preview = catalog.getByTestId("catalog-preview");
  await expect(preview).toBeVisible();

  await page.getByRole("tab", { name: "Usage", exact: true }).click();
  const usage = page.getByRole("region", { name: "Usage", exact: true });
  await usage.getByRole("button", { name: "Record reading" }).click();
  await usage.getByLabel("Observation date").fill("2025-12-20");
  await usage.getByLabel("Value shown on the counter").fill("60");
  // Each step of a refresh drops the preview, so the next one has to wait for the end of the last step.
  const loading = page.getByTestId("service-upcoming").getByText("Loading…", { exact: true });
  const refreshed = () =>
    Promise.all(
      ["service-operations", "equipment-roles", "meters"].map(resource =>
        page.waitForResponse(response => new URL(response.url()).pathname === `${base}/${resource}`)
      )
    );
  const reading = refreshed();
  await usage.getByRole("button", { name: "Save", exact: true }).click();
  await reading;
  await page.getByRole("tab", { name: "Maintenance", exact: true }).click();
  await expect(loading).toHaveCount(0);
  await expect(preview).toHaveCount(0);
  await expect(choice).toBeChecked();
  await expect(phase).toHaveAttribute("data-value", "initial");
  await expect(date).toHaveValue("2025-12-01");
  await expect(lifetime).toHaveValue("0");
  const stale = await request.post(`${base}/catalog/adopt`, {
    headers,
    data: {
      ...payload,
      previewToken: token,
      requestKey: "stale-catalog-preview",
    },
  });
  expect(stale.status(), await stale.text()).toBe(409);

  await previewButton.click();
  await expect(preview).toBeVisible();
  await addService(page, "Log service visit");
  await page.getByLabel("Title", { exact: true }).fill("Service history changed");
  await page.getByLabel("Completed date", { exact: true }).fill("2025-12-21");
  const record = refreshed();
  await page.getByRole("button", { name: "Save service record" }).click();
  await record;
  await expect(loading).toHaveCount(0);
  await expect(preview).toHaveCount(0);
  await expect(lifetime).toHaveValue("0");
  await previewButton.click();
  await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("status")).toContainText("Selected recommendations were saved");
  const saved = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(saved.plans[0].rules[0].baselinePhase).toBe("initial");
});

test("uses an explicit lifetime reading for a recurring catalog interval", async ({ page, request }) => {
  const { headers, base, itemId, session } = await catalogVehicle(request, "Genesis", "G90");
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "automobile",
      modelYear: 2017,
      market: "US",
      trim: "Original trim",
      propulsion: "combustion",
      powertrain: "gasoline",
      requestKey: "genesis-profile",
    },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  const meterResponse = await request.post(`${base}/meters`, {
    headers,
    data: {
      name: "Lifetime odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "km",
      primary: true,
      priorKnown: true,
      requestKey: "genesis-meter",
    },
  });
  expect(meterResponse.ok(), await meterResponse.text()).toBeTruthy();
  const meter = await meterResponse.json();
  const latest = await request.post(`${base}/meters/${meter.id}/readings`, {
    headers,
    data: {
      requestKey: "genesis-current-reading",
      at: { date: "2025-12-20", order: 1 },
      rawValue: "15000",
      unit: "km",
    },
  });
  expect(latest.ok(), await latest.text()).toBeTruthy();

  const secondaryMeter = await request.post(`${base}/meters`, {
    headers,
    data: {
      name: "Secondary odometer",
      dimension: "distance",
      mode: "counter",
      displayUnit: "mi",
      priorKnown: true,
      requestKey: "genesis-secondary-meter",
    },
  });
  expect(secondaryMeter.ok(), await secondaryMeter.text()).toBeTruthy();
  const secondary = await secondaryMeter.json();
  const secondaryReading = await request.post(`${base}/meters/${secondary.id}/readings`, {
    headers,
    data: {
      requestKey: "genesis-secondary-reading",
      at: { date: "2025-12-20", order: 1 },
      rawValue: "15000",
      unit: "km",
    },
  });
  expect(secondaryReading.ok(), await secondaryReading.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const catalog = page.getByTestId("garage-catalog");
  await addService(page, "Find recommendations");
  await choose(catalog.getByRole("combobox", { name: "Engine", exact: true }), "Lambda 3.3 T-GDI");
  await catalog.getByRole("button", { name: "Check applicability" }).click();
  await catalog.getByRole("checkbox", { name: "Change engine oil", exact: true }).check();
  await expect(catalog.getByRole("combobox", { name: "Starting interval" })).toHaveCount(0);
  await catalog.getByLabel("Verified starting date").fill("2025-12-01");
  const lifetime = catalog.getByLabel("Verified starting lifetime amount (km)");
  await expect(lifetime).toHaveValue("");
  const preview = catalog.getByTestId("catalog-preview");
  const previewButton = catalog.getByRole("button", { name: "Preview selected rules" });
  await previewButton.click();
  await expect(preview.getByText("No confirmed usage reading for this service")).toBeVisible();
  await expect(preview.getByText("Usage remaining", { exact: true })).toHaveCount(0);

  await catalog.getByRole("checkbox", { name: "Edit this interval" }).check();
  await catalog.getByLabel("Usage threshold (km)").fill("9000");
  await choose(catalog.getByRole("combobox", { name: "Usage meter" }), secondary.id);
  await expect(catalog.getByLabel("Usage threshold (km)")).toHaveValue("9000");
  await lifetime.fill("10000");
  const response = page.waitForResponse(
    result => result.url().endsWith(`${base}/catalog/preview`) && result.request().method() === "POST"
  );
  await previewButton.click();
  const projected = await (await response).json();
  expect(projected.changes[0].newStatus[0].usage).toMatchObject({ elapsed: "5000", remaining: "4000", unit: "km" });
  await expect(preview.getByText("Usage remaining", { exact: true })).toBeVisible();
  await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("status")).toContainText("Selected recommendations were saved");
  const saved = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(saved.plans[0].rules[0].limits[0]).toMatchObject({
    baselineLifetime: "10000",
    unit: "km",
    meterId: secondary.id,
    sourceUnit: "mi",
    sourceAmount: "6000",
  });
  expect(saved.statuses[0].usage).toMatchObject({ threshold: "9000", elapsed: "5000", remaining: "4000", unit: "km" });

  const meters = await (await request.get(`${base}/meters`, { headers })).json();
  const primary = meters.meters.find((entry: { id: string }) => entry.id === meter.id);
  const primaryUnit = await request.put(`${base}/meters/${meter.id}`, {
    headers,
    data: { ...primary, displayUnit: "mi", expectedRevision: primary.revision, requestKey: "genesis-meter-unit" },
  });
  expect(primaryUnit.ok(), await primaryUnit.text()).toBeTruthy();
  const original = (await profile.json()).profile;
  const correction = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "automobile",
      modelYear: 2017,
      market: "US",
      trim: "Corrected trim",
      powertrain: "gasoline",
      expectedRevision: original.revision,
      capabilities: original.capabilities,
      requestKey: "genesis-profile-correction",
    },
  });
  expect(correction.ok(), await correction.text()).toBeTruthy();
  await page.reload();
  await addService(page, "Find recommendations");
  await choose(catalog.getByRole("combobox", { name: "Engine", exact: true }), "Lambda 3.3 T-GDI");
  await catalog.getByRole("button", { name: "Check applicability" }).click();
  await catalog.getByRole("checkbox", { name: "Change engine oil Reconfirm applicability" }).check();
  await catalog.getByRole("checkbox", { name: "Edit this interval" }).check();
  await expect(catalog.getByLabel("Usage threshold (km)")).toHaveValue("9000");
  await expect(lifetime).toHaveCount(0);
  await previewButton.click();
  await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("status")).toContainText("Selected recommendations were saved");
  const afterUpdate = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(afterUpdate.plans[0].rules[0].limits[0]).toMatchObject({
    baselineLifetime: "10000",
    unit: "km",
    amount: "9000",
    meterId: secondary.id,
  });
});

test("uses a later meter page for catalog and schedule intervals", async ({ page, request }) => {
  const { headers, base, itemId, session } = await catalogVehicle(request, "Genesis", "G90");
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "automobile",
      modelYear: 2017,
      market: "US",
      propulsion: "combustion",
      powertrain: "gasoline",
      requestKey: "genesis-profile",
    },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  for (let index = 1; index <= 31; index++) {
    const meterResponse = await request.post(`${base}/meters`, {
      headers,
      data: {
        name: `Lifetime odometer ${index}`,
        dimension: "distance",
        mode: "counter",
        displayUnit: "km",
        priorKnown: true,
        requestKey: `genesis-meter-${index}`,
      },
    });
    expect(meterResponse.ok(), await meterResponse.text()).toBeTruthy();
  }
  const first = await (await request.get(`${base}/meters`, { headers })).json();
  expect(first.meters).toHaveLength(30);
  expect(first.nextCursor).toBeTruthy();
  const next = await (await request.get(`${base}/meters`, { headers, params: { cursor: first.nextCursor } })).json();
  expect(next.meters).toHaveLength(1);
  const [meter] = next.meters;
  const latest = await request.post(`${base}/meters/${meter.id}/readings`, {
    headers,
    data: {
      requestKey: "genesis-current-reading",
      at: { date: "2025-12-20", order: 1 },
      rawValue: "15000",
      unit: "km",
    },
  });
  expect(latest.ok(), await latest.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const catalog = page.getByTestId("garage-catalog");
  await addService(page, "Find recommendations");
  await choose(catalog.getByRole("combobox", { name: "Engine", exact: true }), "Lambda 3.3 T-GDI");
  await catalog.getByRole("button", { name: "Check applicability" }).click();
  await catalog.getByRole("checkbox", { name: "Change engine oil", exact: true }).check();
  await expect(catalog.getByRole("combobox", { name: "Starting interval" })).toHaveCount(0);
  await choose(catalog.getByRole("combobox", { name: "Usage meter" }), meter.id);
  await catalog.getByLabel("Verified starting date").fill("2025-12-01");
  const lifetime = catalog.getByLabel("Verified starting lifetime amount (km)");
  await expect(lifetime).toHaveValue("");
  const preview = catalog.getByTestId("catalog-preview");
  const previewButton = catalog.getByRole("button", { name: "Preview selected rules" });
  await previewButton.click();
  await expect(preview.getByText("No confirmed usage reading for this service")).toBeVisible();
  await expect(preview.getByText("Usage remaining", { exact: true })).toHaveCount(0);

  await lifetime.fill("10000");
  const response = page.waitForResponse(
    result => result.url().endsWith(`${base}/catalog/preview`) && result.request().method() === "POST"
  );
  await previewButton.click();
  const projected = await (await response).json();
  expect(projected.changes[0].newStatus[0].usage).toMatchObject({ elapsed: "5000", remaining: "5000", unit: "km" });
  await expect(preview.getByText("Usage remaining", { exact: true })).toBeVisible();
  await preview.getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("status")).toContainText("Selected recommendations were saved");
  const saved = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(saved.plans[0].rules[0].limits[0]).toMatchObject({ baselineLifetime: "10000", unit: "km" });
  expect(saved.statuses[0].usage).toMatchObject({ threshold: "10000", elapsed: "5000", remaining: "5000", unit: "km" });
  const schedules = page.getByTestId("service-schedules");
  await addService(page, "Add rule");
  const choices = schedules.getByRole("group", { name: "Recurring interval" }).getByLabel("Usage meter");
  await choose(choices, meter.id);
  await expect(choices).toHaveAttribute("data-value", meter.id);
});

test("keeps replacement links when confirming the fitted assembly again on the same day", async ({ page, request }) => {
  const { headers, base, itemId, session } = await catalogVehicle(request, "Santa Cruz", "5010");
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "bicycle",
      modelYear: 2024,
      market: "US",
      generation: "5",
      trim: "R",
      requestKey: "fork-profile",
    },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  async function post(path: string, data: Record<string, unknown>) {
    const response = await request.post(`${base}/${path}`, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  }
  const schedules = async () => (await request.get(`${base}/schedules`, { headers })).json();
  const { today } = await schedules();
  const role = await post("equipment-roles", {
    name: "Front fork",
    component: "suspension_fork",
    position: "front",
    requestKey: "fork-role",
  });
  const meter = await post("meters", {
    name: "Lifetime riding hours",
    dimension: "duration",
    mode: "counter",
    displayUnit: "h",
    primary: false,
    priorKnown: true,
    annualUse: "300",
    requestKey: "fork-meter",
  });
  await post(`meters/${meter.id}/readings`, {
    requestKey: "fork-meter-reading",
    at: { date: today, order: 1 },
    rawValue: "50",
    unit: "h",
  });
  function replaceFork(key: string, roleId?: string) {
    return post("visits", {
      requestKey: key,
      title: key,
      date: today,
      payer: "current_owner",
      costKind: "unknown",
      lines: [{ operationKey: "suspension_fork.replace", operationRevision: 1, roleId }],
    });
  }
  const whole = await replaceFork("Replace fork for the whole item");
  const model = "FS-PIKE-BSE-C1";
  await post(`catalog/observations/${role.id}`, {
    observedOn: today,
    make: "RockShox",
    model,
    confidence: "observed",
    evidence: "First marking check",
    accountedLineId: whole.lines[0].id,
    requestKey: "first-fork-observation",
  });
  const matching = {
    duty: "normal",
    answers: { configuration: "29-inch front wheel, 140 mm travel and 15 × 110 mm Boost front hub" },
  };
  const matches = await post("catalog/matches", matching);
  const service = matches.matches.find(
    (match: { rule: { operation: string } }) => match.rule.operation === "suspension_fork.service"
  );
  expect(service).toBeDefined();
  const draft = {
    ...matching,
    catalogHash: matches.catalogHash,
    newPlanName: "Confirmed fork service",
    expectedPlanRevision: 0,
    selections: [
      {
        key: service.rule.key,
        roleId: role.id,
        observationRoleId: role.id,
        expectedRevision: 0,
        baseline: { earliest: today, latest: today },
        limits: [{ variant: "subsequent", meterId: meter.id, baselineLifetime: "0" }],
      },
    ],
  };
  const preview = await post("catalog/preview", draft);
  await post("catalog/adopt", { ...draft, previewToken: preview.token, requestKey: "adopt-fork-service" });
  const original = (await schedules()).statuses[0].usage;
  expect(original).toMatchObject({ remaining: "150", unit: "h" });
  expect(original.projectedDueDate).toBeTruthy();
  const front = await replaceFork("Replace front fork", role.id);
  expect((await schedules()).statuses[0].applicabilityReview).toBe(true);

  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const catalog = page.getByTestId("garage-catalog");
  await addService(page, "Find recommendations");
  await catalog.locator("summary").filter({ hasText: "Confirm installed assembly" }).click();
  for (const evidence of ["Both replacements checked", "Rechecked the same model and marking"]) {
    await choose(catalog.getByRole("combobox", { name: "Fitted assembly" }), role.id);
    await catalog.getByLabel("Evidence or marking").fill(evidence);
    await expect(
      catalog.getByText("This confirmation records the assembly fitted after 2 linked replacements.")
    ).toBeVisible();
    const saved = page.waitForResponse(response => response.url().endsWith(`${base}/catalog/observations/${role.id}`));
    await catalog.getByRole("button", { name: "Confirm installed assembly", exact: true }).click();
    const confirmation = await saved;
    expect(confirmation.ok(), await confirmation.text()).toBeTruthy();
    const body = confirmation.request().postDataJSON();
    expect(body.accountedLineIds.sort()).toEqual([whole.lines[0].id, front.lines[0].id].sort());
    await expect(catalog.getByLabel("Evidence or marking")).toHaveCount(0);
    await expect(catalog.getByRole("button", { name: "Cancel" })).toBeEnabled();
    const status = (await schedules()).statuses[0];
    expect(status.applicabilityReview).toBeFalsy();
    expect(status.usage).toEqual(original);
  }
});

test("adopts a fitted component condition without interval limits", async ({ page, request }) => {
  test.skip(
    !process.env.E2E_GARAGE_CONDITION_CATALOG,
    "Requires the supplemental catalog fixture used by task test:e2e"
  );
  const { headers, base, itemId, session } = await catalogVehicle(request, "Fixture Cycles", "Road");
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: { kind: "bicycle", modelYear: 2024, market: "US", requestKey: "condition-profile" },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  async function role(name: string, component: string) {
    const response = await request.post(`${base}/equipment-roles`, {
      headers,
      data: { name, component, position: "front", requestKey: `role-${component}` },
    });
    expect(response.ok(), await response.text()).toBeTruthy();
    return (await response.json()).id;
  }
  const caliper = await role("Front caliper", "brake_caliper");
  const pads = await role("Front pads", "brake_pad");
  const observation = await request.post(`${base}/catalog/observations/${caliper}`, {
    headers,
    data: {
      observedOn: "2025-12-01",
      make: "Fixture Brake",
      model: "CAL-1",
      confidence: "observed",
      requestKey: "fitted-caliper",
    },
  });
  expect(observation.ok(), await observation.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const catalog = page.getByTestId("garage-catalog");
  const matched = page.waitForResponse(response => response.url().endsWith(`${base}/catalog/matches`));
  await addService(page, "Find recommendations");
  const recommendations = await (await matched).json();
  expect(recommendations.matches[0].rule).toMatchObject({ mode: "condition", limits: null });
  await catalog.getByRole("checkbox", { name: "Replace brake pad Front pads" }).check();
  await choose(catalog.getByRole("combobox", { name: "Fitted assembly" }), caliper);
  await expect(catalog.getByLabel("Verified starting date")).toHaveCount(0);
  await expect(catalog.getByRole("checkbox", { name: "Edit this interval" })).toHaveCount(0);

  const previewResponse = page.waitForResponse(response => response.url().endsWith(`${base}/catalog/preview`));
  await catalog.getByRole("button", { name: "Preview selected rules" }).click();
  const preview = await previewResponse;
  expect(preview.ok(), await preview.text()).toBeTruthy();
  expect(preview.request().postDataJSON().selections[0]).toMatchObject({
    roleId: pads,
    observationRoleId: caliper,
    limits: [],
  });
  expect((await preview.json()).changes[0].new).toMatchObject({
    mode: "condition",
    conditionThreshold: "0.5",
    limits: [],
  });
  await catalog.getByTestId("catalog-preview").getByRole("button", { name: "Apply reviewed rules" }).click();
  await expect(catalog.getByRole("status")).toContainText("Selected recommendations were saved");
  const saved = await (await request.get(`${base}/schedules`, { headers })).json();
  expect(saved.plans[0].rules[0]).toMatchObject({
    mode: "condition",
    conditionThreshold: "0.5",
    limits: [],
    catalogSource: { rule: { key: "local.fixture-pad" } },
  });
});

async function catalogVehicle(request: APIRequestContext, manufacturer: string, modelNumber: string) {
  const email = `catalog-${crypto.randomUUID()}@example.com`;
  const password = "Catalog fixture password";
  const registration = await request.post("/api/v1/users/register", {
    data: { name: "Catalog Rider", email, password },
  });
  expect(registration.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  const enable = await request.put("/api/v1/groups", {
    headers,
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(enable.ok(), await enable.text()).toBeTruthy();
  const item = await (
    await request.post("/api/v1/entities", {
      headers,
      data: {
        name: `Catalog test ${modelNumber}`,
        quantity: 1,
        manufacturer,
        modelNumber,
      },
    })
  ).json();
  return { itemId: item.id, base: `/api/v1/entities/${item.id}`, session, headers };
}

test("tells an unanswered catalog question from one answered with nothing", async ({ page, request }) => {
  const { headers, base, itemId, session } = await catalogVehicle(request, "Volvo", "XC60");
  const profile = await request.put(`${base}/vehicle`, {
    headers,
    data: {
      kind: "automobile",
      modelYear: 2024,
      market: "US",
      propulsion: "combustion",
      powertrain: "internal combustion",
      requestKey: "volvo-profile",
    },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  await setSessionCookies(page, session);
  await page.goto(`/garage/${itemId}?tab=service`);
  const catalog = page.getByTestId("garage-catalog");
  await addService(page, "Find recommendations");
  const question = catalog.getByRole("combobox", { name: "Usage Conditions", exact: true });
  await expect(question).toHaveText("");
  const rule = catalog.locator("li").getByRole("checkbox").and(catalog.locator(":enabled")).first();
  await rule.check();
  await choose(question, "");
  await expect(question).toHaveText("Choose…");
  await expect(rule).not.toBeChecked();
  // The same answer again is no change.
  await rule.check();
  await choose(question, "");
  await expect(rule).toBeChecked();
});
