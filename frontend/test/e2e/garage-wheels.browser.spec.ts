import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test("changes a seasonal set and records pressure from the keyboard on a narrow screen", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const email = `wheel-${crypto.randomUUID()}@example.com`;
  const password = "Garage wheel browser fixture";
  expect(
    (await request.post("/api/v1/users/register", { data: { name: "Wheel fixture", email, password } })).status()
  ).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  const collection = await (await request.get("/api/v1/groups", { headers })).json();
  const settings = await request.put("/api/v1/groups", {
    headers,
    data: { name: collection.name, currency: collection.currency, garage: { enabled: true } },
  });
  expect(settings.ok(), await settings.text()).toBeTruthy();

  async function create(name: string) {
    const item = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
    expect(item.ok(), await item.text()).toBeTruthy();
    return (await item.json()).id as string;
  }

  const car = await create("Wheel browser car");
  const winter = await create("Browser winter set");
  const summer = await create("Browser summer set");
  const profile = await request.put(`/api/v1/entities/${car}/vehicle`, {
    headers,
    data: { kind: "automobile", requestKey: crypto.randomUUID() },
  });
  expect(profile.ok(), await profile.text()).toBeTruthy();
  for (const set of [winter, summer]) {
    const wheel = await request.put(`/api/v1/entities/${set}/wheel-item`, {
      headers,
      data: { kind: "tire_set", layout: "four", requestKey: crypto.randomUUID() },
    });
    expect(wheel.ok(), await wheel.text()).toBeTruthy();
  }
  const fit = await request.post("/api/v1/garage/wheel-fitments", {
    headers,
    data: {
      requestKey: crypto.randomUUID(),
      confirmWarnings: true,
      changes: [{ kind: "fit", partId: winter, hostId: car, position: "", at: { date: "2025-01-01", order: 1 } }],
    },
  });
  expect(fit.ok(), await fit.text()).toBeTruthy();

  await setSessionCookies(page, session);
  await page.goto(`/garage/${car}`);
  const panel = page.getByRole("region", { name: "Wheels & tires", exact: true });
  const frontRight = panel.getByRole("button", { name: "Front right", exact: true });
  await frontRight.focus();
  await frontRight.press("Enter");
  await expect(frontRight).toHaveAttribute("aria-pressed", "true");
  await expect(panel.getByRole("table", { name: "Current wheel positions" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Swap front and rear" })).toHaveCount(0);

  await panel.getByRole("button", { name: "Record measurement" }).click();
  await expect(panel.getByRole("combobox", { name: "Position", exact: true })).toHaveValue("front_right");
  await panel.getByLabel("Observed value", { exact: true }).fill("35.25");
  await panel.getByRole("button", { name: "Save", exact: true }).press("Enter");
  await expect(
    panel.getByRole("table", { name: "Pressure and tread observations" }).getByText(/35\.25 psi/)
  ).toBeVisible();

  const nextSet = panel.getByRole("listitem").filter({ has: page.getByRole("link", { name: "Browser summer set" }) });
  await nextSet.getByRole("button", { name: "Mount or swap" }).click();
  await panel.getByLabel("Date", { exact: true }).fill("2025-06-01");
  await panel.getByRole("button", { name: "Preview fitment" }).click();
  await expect(panel.getByRole("heading", { name: "Review wheel fitment" })).toBeVisible();
  await panel.getByRole("checkbox", { name: "I reviewed the fitment and recorded changes." }).check();
  await panel.getByRole("button", { name: "Save", exact: true }).click();
  await expect(nextSet.getByText("Mounted on Wheel browser car")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});
