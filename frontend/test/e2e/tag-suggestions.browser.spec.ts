import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test("suggests existing tags on demand in both item forms", async ({ page, request }, testInfo) => {
  test.setTimeout(90000);
  const email = `suggest-${crypto.randomUUID()}@example.com`;
  const password = "Example password for suggestions";
  const registered = await request.post("/api/v1/users/register", { data: { name: "Inventory", email, password } });
  expect(registered.status()).toBe(204);
  const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
  const headers = { Authorization: session.token };
  async function create(path: string, data: unknown) {
    const response = await request.post("/api/v1/" + path, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  }
  const tag = await create("tags", { name: "Photography" });
  const second = await create("tags", { name: "Electronics" });
  const item = await create("entities", { name: "Mirrorless camera", quantity: 1 });
  await create("templates", { name: "Camera kit", defaultName: "Camera body", defaultQuantity: 1 });
  await setSessionCookies(page, session);
  let calls = 0;
  await page.route("**/api/v1/tags/suggestions", async route => {
    const req = route.request();
    if (req.method() === "GET")
      return route.fulfill({ json: { provider: "openrouter", model: "cloudflare/clef-2", vision: true } });
    calls++;
    const body = req.postDataBuffer()!.toString("latin1");
    expect(body).not.toContain("clef-2");
    if (calls === 1) {
      expect(body).toContain('name="photos"');
      expect(body).not.toContain("itemId");
    } else {
      expect(body).toContain(item.id);
      expect(body).not.toContain('name="photos"');
    }
    await route.fulfill({ json: [tag.id, second.id, crypto.randomUUID()] });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Create", exact: true }).first().click();
  await page.getByRole("menuitem", { name: "Item / Asset" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel(/^Item Name/).fill("Digital camera");
  const png = await page.evaluate(() => document.createElement("canvas").toDataURL().split(",")[1]!);
  await page
    .locator("input#photo-uploader")
    .setInputFiles({ name: "camera.png", mimeType: "image/png", buffer: Buffer.from(png, "base64") });
  await expect(dialog.locator("img[src^='data:image']").first()).toBeVisible();
  const suggest = page.getByRole("button", { name: "Suggest tags", exact: true });
  await expect(suggest).toBeVisible();
  expect(calls).toBe(0);
  await suggest.click();
  const add = page.getByRole("button", { name: "Add Photography", exact: true });
  await expect(add).toBeVisible();
  await add.evaluate(el => el.scrollIntoView({ block: "center" }));
  await page.screenshot({ path: testInfo.outputPath("create.png") });
  await add.click();
  await dialog.getByRole("combobox", { name: "Apply a template" }).click();
  await page.getByRole("option", { name: "Camera kit" }).click();
  await expect(dialog.getByText("Using template: Camera kit")).toBeVisible();
  await expect(dialog.getByText("Photography", { exact: true })).toBeVisible();
  await page.goto(`/item/${item.id}/edit`);
  await expect(page.getByLabel("Decision model")).toHaveCount(0);
  await expect(page.getByText(/up to three photos/)).toBeVisible();
  expect(calls).toBe(1);
  await suggest.click();
  await expect(add).toBeVisible();
  await add.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("edit.png") });
  await add.click();
  await expect(page.getByText("Photography", { exact: true })).toBeVisible();
  const saved = await (await request.get("/api/v1/entities/" + item.id, { headers })).json();
  expect(saved.tags ?? []).toHaveLength(0);
});
