import { expect, test, type APIRequestContext } from "@playwright/test";
import { setSessionCookies } from "./session";

async function issueVehicle(request: APIRequestContext) {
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
    data: { name: group.name, currency: group.currency, garage: { enabled: true } },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();
  const item = await (
    await request.post("/api/v1/entities", { headers, data: { name: "Restoration test vehicle", quantity: 1 } })
  ).json();
  const root = `/api/v1/entities/${item.id}`;
  const profile = await request.put(root + "/vehicle", {
    headers,
    data: { kind: "automobile", expectedRevision: 0, requestKey: "issue-profile" },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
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
  await page.goto(`/garage/${item.id}`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await expect(panel.getByText("No open issues", { exact: true })).toBeVisible();
  await panel.getByRole("button", { name: "Inspections", exact: true }).press("Enter");
  await panel.getByRole("button", { name: "New checklist" }).click();
  await panel.getByLabel("Checklist name").fill("Road test");
  await panel.getByLabel("Check name", { exact: true }).fill("Wheel runout");
  await panel.getByLabel("Measurement unit (optional)").fill("mm");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await panel.getByRole("button", { name: "Record inspection" }).click();
  await panel.getByLabel("Inspection date").fill("2026-03-16");
  await panel.getByRole("combobox", { name: "Result", exact: true }).selectOption("fail");
  await panel.getByLabel("Measured value (mm)").fill("1.25");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("1.25 mm")).toBeVisible();
  const before = await (await request.get(root + "/issues", { headers })).json();
  expect(before.openCount).toBe(0);
  await panel.getByRole("button", { name: "Review failed check" }).click();
  await panel.getByRole("button", { name: "Confirm new issue" }).click();
  await expect(panel.getByRole("heading", { name: "Wheel runout" })).toBeVisible();

  await panel.getByRole("button", { name: "Link repair visit" }).click();
  await panel.getByRole("combobox", { name: "Recorded service visit", exact: true }).selectOption(visit.id);
  await panel.getByLabel("Private notes").fill("Private bearing observation");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByText("Balance wheels", { exact: true })).toBeVisible();

  for (const [state, notes] of [
    ["resolved", "Passed road test"],
    ["reopened", "The vibration recurred"],
  ] as const) {
    await panel.getByRole("button", { name: "Change state" }).click();
    await panel.getByRole("combobox", { name: "New state", exact: true }).selectOption(state);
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

test("keeps partial restoration work and its storage label without adding a repair charge", async ({
  page,
  request,
}) => {
  const { session, root, headers, item } = await issueVehicle(request);
  await setSessionCookies(page, session);
  await page.goto(`/garage/${item.id}`);
  const panel = page.getByRole("region", { name: "Issues and restoration" });
  await panel.getByRole("button", { name: "Restoration", exact: true }).click();
  await panel.getByRole("button", { name: "New restoration project" }).click();
  await panel.getByLabel("Project name").fill("Preserve factory trim");
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(panel.getByRole("heading", { name: "Preserve factory trim" })).toBeVisible();
  await panel.getByRole("button", { name: "Add task" }).click();
  await panel.getByLabel("Task name").fill("Store original panels");
  await panel.getByRole("combobox", { name: "Phase", exact: true }).selectOption("storage");
  await panel.getByRole("combobox", { name: "Status", exact: true }).selectOption("blocked");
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
