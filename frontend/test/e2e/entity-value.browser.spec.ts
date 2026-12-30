import { randomUUID } from "node:crypto";
import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test("location and item pages show recursive values and refresh after archiving", async ({ page }) => {
  test.slow();
  const email = `entity-value-${randomUUID()}@example.test`;
  const password = "ValueFixturePass123";
  const register = await page.request.post("/api/v1/users/register", {
    data: { email, name: "Entity Value Test", password },
  });
  expect(register.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());

  const typesResponse = await page.request.get("/api/v1/entity-types");
  expect(typesResponse.ok()).toBe(true);
  const types: { id: string; isLocation: boolean }[] = await typesResponse.json();
  const create = async (name: string, isLocation: boolean, parentId?: string, purchasePrice?: number) => {
    const entityTypeId = types.find(type => type.isLocation === isLocation)!.id;
    const data = { name, entityTypeId, parentId, quantity: 1 };
    const response = await page.request.post("/api/v1/entities", { data });
    expect(response.status()).toBe(201);
    const { id }: { id: string } = await response.json();
    if (purchasePrice !== undefined) {
      const updated = await page.request.put(`/api/v1/entities/${id}`, { data: { ...data, id, purchasePrice } });
      expect(updated.ok()).toBe(true);
    }
    return id;
  };

  const room = await create("Workshop", true);
  const shelf = await create("Parts shelf", true, room);
  await create("Empty shelf", true, room);
  const kit = await create("Tool kit", false, shelf, 20);
  await create("Spare tool", false, kit, 30);
  await create("Workbench", false, room, 10);
  await create("Stool", false, room, 5);

  // A location's header says that its value includes the places inside.
  const value = (amount: number) =>
    page
      .getByText(`Value $${amount.toFixed(2)}`, { exact: true })
      .or(page.getByText(`Value, including sub-locations: $${amount.toFixed(2)}`, { exact: true }));
  const archive = async (name: string) => {
    await page.getByRole("button", { name: "Table", exact: true }).click();
    const row = page.getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });
    await row.getByRole("checkbox", { name: "Select row" }).click();
    await page.getByRole("region", { name: "Selected items" }).getByRole("button", { name: "Archive" }).click();
    await expect(row).toHaveCount(0);
  };

  await page.goto(`/location/${room}`);
  await expect(page.getByRole("heading", { name: "Workshop", exact: true })).toBeVisible();
  await expect(value(65)).toBeVisible();
  await archive("Workbench");
  await expect(value(55)).toBeVisible();

  const roomAPI = `**/api/v1/entities/${room}`;
  await page.route(roomAPI, route => route.fulfill({ status: 500, json: { error: "Unavailable" } }), { times: 1 });
  const failedRead = page.waitForResponse(
    response => response.url().endsWith(`/api/v1/entities/${room}`) && response.status() === 500
  );
  await archive("Stool");
  await failedRead;
  await expect(page.getByRole("heading", { name: "Workshop", exact: true })).toBeVisible();
  await expect(value(55)).toBeVisible();

  await page.getByRole("link", { name: /^Empty shelf/ }).click();
  // Nothing in it has a price, so there is no value to show.
  await expect(page.getByRole("heading", { name: "Empty shelf", exact: true })).toBeVisible();
  await expect(page.getByText(/^Value\b.*:/)).toHaveCount(0);
  await page.getByRole("link", { name: "Workshop", exact: true }).click();
  await expect(value(50)).toBeVisible();
  await page.getByRole("link", { name: /Parts shelf/ }).click();
  await expect(page).toHaveURL(`/location/${shelf}`);
  await expect(value(50)).toBeVisible();

  await page.getByRole("link", { name: "Tool kit", exact: true }).click();
  await expect(page).toHaveURL(`/item/${kit}`);
  await expect(value(50)).toBeVisible();
  await page.getByRole("tab", { name: "Contents" }).click();
  await archive("Spare tool");
  await expect(page.getByText("No subitems.")).toBeVisible();
  await expect(value(20)).toBeVisible();
});
