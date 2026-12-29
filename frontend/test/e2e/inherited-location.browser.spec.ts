import { randomUUID } from "node:crypto";
import { expect, test } from "../playwright";
import { adaptiveDetail } from "./garage-fixture";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test("item editor previews containment location and preserves an explicit child override", async ({ page }) => {
  test.slow();
  const run = randomUUID();
  const password = "LocationPreviewFixturePass123";
  const email = `location-preview-${run}@example.test`;
  const registered = await page.request.post("/api/v1/users/register", {
    data: { email, name: "Location Preview Test", password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());

  const typesResponse = await page.request.get("/api/v1/entity-types");
  expect(typesResponse.ok()).toBe(true);
  const types: { id: string; isLocation: boolean }[] = await typesResponse.json();
  const create = async (name: string, isLocation: boolean, placement: Record<string, string> = {}) => {
    const response = await page.request.post("/api/v1/entities", {
      data: { name, quantity: 1, entityTypeId: types.find(t => t.isLocation === isLocation)!.id, ...placement },
    });
    expect(response.status()).toBe(201);
    return (await response.json()) as { id: string; name: string };
  };
  const attic = await create("Preview Attic", true);
  const basement = await create("Preview Basement", true);
  const kit = await create("Preview Kit", false, { parentId: attic.id });
  const accessory = await create("Preview Accessory", false, { parentId: kit.id, locationId: basement.id });
  const cord = await create("Preview Cord", false, { parentId: basement.id });

  const parent = page.getByRole("combobox", { name: "Parent Item" });
  const location = page.getByRole("combobox", { name: "Parent Location" });
  const edit = `/item/${cord.id}/edit`;
  const details = `/item/${cord.id}`;
  const getCord = async () => {
    const response = await page.request.get(`/api/v1/entities/${cord.id}`);
    expect(response.ok()).toBe(true);
    return response.json();
  };
  const save = async () => {
    await page.getByRole("button", { name: adaptiveDetail ? "Save changes" : "Save", exact: true }).click();
    await expect(page).toHaveURL(details);
  };

  await page.goto(edit);
  await expect(location).toContainText(basement.name);
  await parent.click();
  await page.getByPlaceholder("Type to search…").fill(accessory.name);
  await page.getByRole("option", { name: accessory.name, exact: true }).click();
  await expect(parent).toContainText(accessory.name);
  await expect(location).toContainText(attic.name);
  await expect(page.getByText("Follows the parent item's location.", { exact: false })).toBeVisible();

  await save();
  const inherited = await getCord();
  expect(inherited.parent.id).toBe(accessory.id);
  expect(inherited.location.id).toBe(attic.id);
  expect(inherited.locationId ?? null).toBeNull();

  await page.goto(edit);
  await expect(location).toContainText(attic.name);
  await location.click();
  await page.getByPlaceholder("Search Locations").fill(basement.name);
  await page.getByRole("option", { name: basement.name, exact: true }).click();
  await expect(location).toContainText(basement.name);
  await expect(page.getByText("Own location: stays here when the parent item moves.")).toBeVisible();

  await save();
  const own = await getCord();
  expect(own.parent.id).toBe(accessory.id);
  expect(own.location.id).toBe(basement.id);
  expect(own.locationId).toBe(basement.id);

  await page.goto(edit);
  await expect(parent).toContainText(accessory.name);
  await expect(location).toContainText(basement.name);
  await expect(page.getByText("Own location: stays here when the parent item moves.")).toBeVisible();
});
