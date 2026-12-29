import { expect, test, type Page } from "../playwright";
import { adaptiveDetail } from "./garage-fixture";
import { setSessionCookies } from "./session";

type Field = { name: string; type: string; textValue: string };

async function login(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  const session = await response.json();
  await setSessionCookies(page, session);
  return { Authorization: String(session.token) };
}

type Headers = Record<string, string>;

async function createItem(page: Page, headers: Headers, name: string, fields: Partial<Field>[]) {
  const locations = await (await page.request.get("/api/v1/entities?isLocation=true", { headers })).json();
  const types = await (await page.request.get("/api/v1/entity-types", { headers })).json();
  const response = await page.request.post("/api/v1/entities", {
    headers,
    data: {
      name,
      quantity: 1,
      parentId: locations.items[0].id,
      entityTypeId: types.find((t: { isLocation: boolean }) => !t.isLocation).id,
      tagIds: [],
      fields,
    },
  });
  expect(response.ok()).toBe(true);
  return (await response.json()).id as string;
}

async function stateOf(page: Page, headers: Headers, id: string) {
  const item = await (await page.request.get(`/api/v1/entities/${id}`, { headers })).json();
  return {
    sync: item.syncChildEntityLocations,
    fields: Object.fromEntries((item.fields as Field[]).map(f => [f.name, f.textValue])),
  };
}

test("legacy Box Code fields remain ordinary custom data through edit and location sync", async ({ page }) => {
  const headers = await login(page);
  const code = Math.random().toString(36).slice(2, 8);
  const id = await createItem(page, headers, `edit ${code}`, [
    { name: "Colour", type: "text", textValue: "red" },
    { name: "Box Code", type: "text", textValue: code },
    { name: "Box Code Raw Value", type: "text", textValue: `WH|${code}` },
  ]);
  const fields = { Colour: "red", "Box Code": code, "Box Code Raw Value": `WH|${code}` };
  await page.goto(`/item/${id}/edit`);
  const initial = await stateOf(page, headers, id);
  const toggle = page.getByRole("switch", { name: /sync/i });
  const writes: string[] = [];
  page.on("request", req => {
    if (req.method() === "PUT" && req.url().includes(id)) writes.push(new URL(req.url()).pathname);
  });
  // Legacy writes the toggle immediately. Adaptive keeps it in the draft until Save changes.
  const synced = adaptiveDetail
    ? undefined
    : page.waitForResponse(r => r.request().method() === "PUT" && r.url().endsWith("/entities/" + id));
  await toggle.click();
  await expect(toggle).toBeChecked({ checked: !initial.sync });
  if (synced) expect((await synced).ok()).toBeTruthy();
  expect(await stateOf(page, headers, id)).toEqual({ fields, sync: adaptiveDetail ? initial.sync : !initial.sync });
  await page.getByRole("button", { name: adaptiveDetail ? "Save changes" : "Save", exact: true }).click();
  await expect(page).toHaveURL(`/item/${id}`);
  expect(await stateOf(page, headers, id)).toEqual({ fields, sync: !initial.sync });
  if (adaptiveDetail) expect(writes).toEqual([`/api/v1/entities/${id}/detail-edit`]);
});
