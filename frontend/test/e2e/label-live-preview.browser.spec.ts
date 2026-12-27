import { expect, test } from "@playwright/test";

function pngSize(buffer: Buffer) {
  expect(buffer.subarray(0, 8).toString("hex")).toBe("89504e470d0a1a0a");
  return [buffer.readUInt32BE(16), buffer.readUInt32BE(20)];
}

test("unsaved label preview uses current dimensions and omitted layout survives an update", async ({ page }) => {
  test.setTimeout(90_000);
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", "demo@example.com");
  await page.fill("input[type='password']", process.env.E2E_PASSWORD || "demodemo");
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const { token } = (await login.json()) as { token: string };
  const headers = { Authorization: token.startsWith("Bearer") ? token : `Bearer ${token}` };
  const types = await page.request.get("/api/v1/entity-types", { headers });
  const type = ((await types.json()) as { id: string; isLocation: boolean }[]).find(t => !t.isLocation)!;
  const itemName = `Live preview item ${Date.now()}`;
  const created = await page.request.post("/api/v1/entities", {
    headers,
    data: { name: itemName, quantity: 1, entityTypeId: type.id },
  });
  expect(created.ok()).toBeTruthy();
  const itemId = (await created.json()).id as string;
  const templates: string[] = [];
  const emptyCanvas = { version: "6.0.0", objects: [] };
  const templateBody = {
    name: `Live preview regression ${Date.now()}`,
    description: "",
    width: 62,
    height: 29,
    dpi: 300,
    outputFormat: "png",
    isShared: false,
    canvasData: emptyCanvas,
  };
  const layout = {
    pageWidth: 150,
    pageHeight: 70,
    columns: 2,
    rows: 2,
    marginLeft: 2,
    marginTop: 2,
    gutterH: 1,
    gutterV: 1,
  };
  try {
    const sheet = await page.request.post("/api/v1/label-templates", {
      headers,
      data: { ...templateBody, preset: "avery_5160", sheetLayout: layout },
    });
    expect(sheet.ok()).toBeTruthy();
    const sheetId = (await sheet.json()).id as string;
    templates.push(sheetId);
    const render = await page.request.post(`/api/v1/label-templates/${sheetId}/render`, {
      headers,
      data: {
        itemIds: [itemId],
        format: "png",
        canvasData: JSON.stringify(emptyCanvas),
        previewDimensions: { width: 80, height: 30, dpi: 600 },
      },
    });
    expect(render.ok()).toBeTruthy();
    expect(pngSize(await render.body())).toEqual([Math.floor((80 / 25.4) * 600), Math.floor((30 / 25.4) * 600)]);
    const saved = await page.request.get(`/api/v1/label-templates/${sheetId}`, { headers });
    expect((await saved.json()).dpi).toBe(300);
    const omitted = await page.request.put(`/api/v1/label-templates/${sheetId}`, {
      headers,
      data: { ...templateBody, preset: "avery_5160", name: "Keep layout" },
    });
    expect(omitted.ok()).toBeTruthy();
    expect((await omitted.json()).sheetLayout).toEqual(layout);
    const cleared = await page.request.put(`/api/v1/label-templates/${sheetId}`, {
      headers,
      data: { ...templateBody, preset: "avery_5160", sheetLayout: null },
    });
    expect(cleared.ok()).toBeTruthy();
    expect((await cleared.json()).sheetLayout ?? null).toBeNull();

    const editable = await page.request.post("/api/v1/label-templates", { headers, data: templateBody });
    expect(editable.ok()).toBeTruthy();
    const id = (await editable.json()).id as string;
    templates.push(id);
    await page.goto(`/label-templates/${id}/edit`);
    await page.getByRole("combobox", { name: "Preview Item" }).click();
    await page.getByPlaceholder("Type to search…").fill(itemName);
    await page.getByRole("option", { name: itemName, exact: true }).click();
    await expect(page.getByRole("region", { name: "Print preview" }).locator("img")).toBeVisible();
    await page.getByRole("tab", { name: "Label", exact: true }).click();
    const rerendered = page.waitForResponse(
      response =>
        response.url().includes(`/label-templates/${id}/render`) &&
        response.request().method() === "POST" &&
        response.request().postDataJSON()?.previewDimensions?.dpi === 600
    );
    await page.getByRole("combobox", { name: "Print Resolution" }).click();
    await page.getByRole("option", { name: "600 dpi", exact: true }).click();
    const updated = await rerendered;
    expect(updated.ok()).toBeTruthy();
    expect(pngSize(await updated.body())).toEqual([Math.floor((62 / 25.4) * 600), Math.floor((29 / 25.4) * 600)]);
    expect((await (await page.request.get(`/api/v1/label-templates/${id}`, { headers })).json()).dpi).toBe(300);
  } finally {
    for (const id of templates) await page.request.delete(`/api/v1/label-templates/${id}`, { headers });
    await page.request.delete(`/api/v1/entities/${itemId}`, { headers });
  }
});
