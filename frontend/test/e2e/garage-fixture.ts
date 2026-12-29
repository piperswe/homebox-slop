import { expect, type APIRequestContext, type Locator, type Page } from "../playwright";

export async function setupGarage(request: APIRequestContext, timeZone?: string) {
  const email = `garage-vehicle-${crypto.randomUUID()}@example.com`;
  const password = "Garage fixture password";
  await expect(async () => {
    const response = await request.post("/api/v1/users/register", { data: { name: "Garage Driver", email, password } });
    expect(response.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  const session = await login.json();
  const headers = { Authorization: session.token };
  const group = await (await request.get("/api/v1/groups", { headers })).json();
  expect(
    (
      await request.put("/api/v1/groups", {
        headers,
        data: { name: group.name, currency: group.currency, garage: { enabled: true, timeZone } },
      })
    ).ok()
  ).toBeTruthy();
  return { session, headers, group };
}

export async function editServiceDetails(page: Page) {
  await page.getByRole("dialog").getByRole("button", { name: "Edit", exact: true }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
}

export async function expandEditorSection(summary: Locator) {
  if (await summary.evaluate(node => !(node.parentElement as HTMLDetailsElement).open)) await summary.click();
}

/** Starts a record or a rule from the menu on a vehicle's Service tab. */
export async function addService(page: Page, choice: string) {
  await page.getByRole("button", { name: "Add to service", exact: true }).click();
  await page.getByRole("menuitem", { name: choice, exact: true }).click();
}

/** Opens the Service tab's Setup section, which is closed at first. */
export async function openServiceSetup(page: Page) {
  const setup = page.getByTestId("service-setup");
  await expandEditorSection(setup.locator("summary").first());
  return setup;
}

/** Opens "Set up this item as…" on an item page and picks what it becomes. */
export async function setUpItemAs(page: Page, choice: string) {
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Set up this item as" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: new RegExp("^" + choice) })
    .click();
}
