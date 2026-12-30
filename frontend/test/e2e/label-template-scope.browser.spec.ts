import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { PNG } from "pngjs";
import { expect, test, type APIRequestContext, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function owner(request: APIRequestContext) {
  const email = `label-owner-${randomUUID()}@example.test`;
  const password = "Synthetic label fixture password";
  await expect(async () => {
    const registration = await request.post("/api/v1/users/register", {
      data: { name: "Label owner fixture", email, password, token: "" },
    });
    expect(registration.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const session = (await login.json()) as { token: string; attachmentToken: string };
  const headers = { Authorization: session.token };
  const self = await request.get("/api/v1/users/self", { headers });
  expect(self.ok()).toBeTruthy();
  const tenant = (await self.json()).item.defaultGroupId as string;
  return { email, password, session, headers, tenant };
}

async function template(
  request: APIRequestContext,
  headers: Record<string, string>,
  tenant: string,
  name: string,
  preset = ""
) {
  const result = await request.post("/api/v1/label-templates", {
    headers: { ...headers, "X-Tenant": tenant },
    data: {
      name,
      description: "",
      width: preset ? 25.4 : 62,
      height: preset ? 66.7 : 29,
      dpi: 300,
      isShared: false,
      outputFormat: "png",
      preset,
      canvasData: { version: "6.0.0", objects: [] },
    },
  });
  expect(result.ok()).toBeTruthy();
  return (await result.json()).id as string;
}

async function changeTenant(page: Page, tenant: string) {
  // Model a server-synced selection changing while the same app remains
  // mounted, matching the existing collection settings E2E pattern.
  await page.evaluate(collectionId => {
    const key = "homebox/active-collection";
    const oldValue = sessionStorage.getItem(key);
    sessionStorage.setItem(key, collectionId);
    window.dispatchEvent(
      new StorageEvent("storage", { key, oldValue, newValue: collectionId, storageArea: sessionStorage })
    );
  }, tenant);
}

async function navigate(page: Page, path: string) {
  await page.evaluate(async target => {
    const root = document.getElementById("__nuxt") as HTMLElement & {
      __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<unknown> } } } };
    };
    await root.__vue_app__.config.globalProperties.$router.push(target);
  }, path);
}

test("a mounted label list hides the previous tenant before the next tenant's data arrives", async ({
  page,
  request,
}) => {
  test.setTimeout(120_000);
  const account = await owner(request);
  const second = await request.post("/api/v1/groups", {
    headers: account.headers,
    data: { name: "Second synthetic label tenant" },
  });
  expect(second.ok()).toBeTruthy();
  const tenantB = (await second.json()).id as string;
  await template(request, account.headers, account.tenant, "Private first tenant template");
  await template(request, account.headers, tenantB, "Private second tenant template");
  await setSessionCookies(page, account.session);
  await page.goto("/label-templates");
  await expect(page.getByText("Private first tenant template", { exact: true })).toBeVisible();
  await expect
    .poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection")))
    .toBe(account.tenant);

  const release = Promise.withResolvers<void>();
  const requested = Promise.withResolvers<void>();
  await page.route("**/api/v1/label-templates", async route => {
    if (route.request().method() !== "GET" || (await route.request().headerValue("X-Tenant")) !== tenantB) {
      return route.continue();
    }
    requested.resolve();
    const response = await route.fetch();
    await release.promise;
    await route.fulfill({ response }).catch(() => {});
  });
  try {
    await changeTenant(page, tenantB);
    await expect(page.getByText("Private first tenant template", { exact: true })).toHaveCount(0);
    await requested.promise;
    await expect(page.getByText("Private second tenant template", { exact: true })).toHaveCount(0);
    release.resolve();
    await expect(page.getByText("Private second tenant template", { exact: true })).toBeVisible();
    await expect(page.getByText("Private first tenant template", { exact: true })).toHaveCount(0);
  } finally {
    release.resolve();
    await page.unrouteAll({ behavior: "wait" });
  }
});

test("label templates remain private after switching accounts in the same document", async ({ page, request }) => {
  test.setTimeout(150_000);
  const first = await owner(request);
  await template(request, first.headers, first.tenant, "First account private template");
  const second = await owner(request);
  await template(request, second.headers, second.tenant, "Second account private template");
  await setSessionCookies(page, first.session);
  await page.goto("/label-templates");
  await expect(page.getByText("First account private template", { exact: true })).toBeVisible();
  const documentMarker = await page.evaluate(() => {
    const marker = crypto.randomUUID();
    document.documentElement.dataset.labelScopeDocument = marker;
    return marker;
  });
  await page.getByTestId("logout-button").click();
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", second.email);
  await page.fill("input[type='password']", second.password);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
  await navigate(page, "/label-templates");
  await expect(page.getByText("Second account private template", { exact: true })).toBeVisible();
  await expect(page.getByText("First account private template", { exact: true })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.dataset.labelScopeDocument)).toBe(documentMarker);
});

test("renaming a template invalidates the list without a document reload", async ({ page, request }) => {
  const account = await owner(request);
  const id = await template(request, account.headers, account.tenant, "Original fixture template name");
  await setSessionCookies(page, account.session);
  await page.goto("/label-templates");
  await expect(page.getByText("Original fixture template name", { exact: true })).toBeVisible();
  const documentMarker = await page.evaluate(() => {
    const marker = crypto.randomUUID();
    document.documentElement.dataset.labelScopeDocument = marker;
    return marker;
  });
  await navigate(page, `/label-templates/${id}/edit`);
  const name = page.getByRole("textbox", { name: "Template name" });
  await expect(name).toHaveValue("Original fixture template name");
  await name.fill("Updated fixture template name");
  const updated = page.waitForResponse(
    response => response.url().endsWith(`/label-templates/${id}`) && response.request().method() === "PUT"
  );
  await page.getByRole("button", { name: "Save", exact: true }).click();
  expect((await updated).ok()).toBeTruthy();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
  await navigate(page, "/label-templates");
  await expect(page.getByText("Updated fixture template name", { exact: true })).toBeVisible();
  await expect(page.getByText("Original fixture template name", { exact: true })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.dataset.labelScopeDocument)).toBe(documentMarker);
});

test("item and location label downloads handle a removed default and a pending render", async ({ page, request }) => {
  const account = await owner(request);
  const headers = { ...account.headers, "X-Tenant": account.tenant };
  const name = "Printable label fixture";
  const labelTemplate = await template(request, account.headers, account.tenant, name);
  const types = (await (await request.get("/api/v1/entity-types", { headers })).json()) as {
    id: string;
    isLocation: boolean;
  }[];
  async function create(name: string, entityTypeId: string) {
    const response = await request.post("/api/v1/entities", { headers, data: { name, quantity: 1, entityTypeId } });
    expect(response.ok(), await response.text()).toBeTruthy();
    return (await response.json()).id as string;
  }
  const locationId = await create("Label download shelf", types.find(type => type.isLocation)!.id);
  const itemId = await create("Label download item", types.find(type => !type.isLocation)!.id);
  const saveDefault = async (defaultTemplateId: string) => {
    const result = await request.put("/api/v1/users/self/settings", { headers, data: { defaultTemplateId } });
    expect(result.ok(), await result.text()).toBeTruthy();
  };
  const deletedTemplate = await template(request, account.headers, account.tenant, "Stale selected label");
  await saveDefault(deletedTemplate);
  await expect((await request.delete(`/api/v1/label-templates/${deletedTemplate}`, { headers })).ok()).toBeTruthy();
  await setSessionCookies(page, account.session);

  const more = page.getByRole("button", { name: "More print options" });
  const download = page.getByRole("menuitem", { name: "Download label as PNG" });
  let count = 0;
  let downloading = false;
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route("**/api/v1/label-templates/*/render*", async route => {
    expect(route.request().url()).not.toContain(deletedTemplate);
    if (!downloading) return route.continue();
    count++;
    expect(route.request().url()).toContain(`/label-templates/${labelTemplate}/render`);
    if (route.request().url().endsWith("/render-locations")) {
      await route.fulfill({ status: 500 });
      return;
    }
    started.resolve();
    await release.promise;
    await route.fulfill({
      contentType: "image/png",
      body: Buffer.from(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLttAAAAABJRU5ErkJggg==",
        "base64"
      ),
    });
  });
  await page.goto(`/item/${itemId}`);
  await more.click();
  await download.click();
  await expect(page.getByRole("dialog", { name: "Print label" })).toBeVisible();
  expect(count).toBe(0);

  await saveDefault(labelTemplate);
  await page.goto(`/item/${itemId}`);
  await expect(more).toBeVisible();
  await page.waitForLoadState("networkidle");
  downloading = true;
  await more.click();
  await download.click();
  try {
    await started.promise;
    await expect(more).toBeDisabled();
    await expect(page.getByRole("button", { name: "Print label", exact: true })).toBeDisabled();
    const downloaded = page.waitForEvent("download");
    release.resolve();
    expect((await downloaded).suggestedFilename()).toBe(`label-${itemId}.png`);
  } finally {
    release.resolve();
  }

  await page.goto(`/location/${locationId}`);
  await expect(more).toBeVisible();
  await page.waitForLoadState("networkidle");
  await more.click();
  await download.click();
  await expect(page.getByText("Failed to render label", { exact: true })).toBeVisible();
  await expect(more).toBeEnabled();
  expect(count).toBe(2);
});

test("label generator retries template loads and preserves a manually selected range", async ({ page, request }) => {
  const account = await owner(request);
  const id = await template(request, account.headers, account.tenant, "Print-ahead fixture", "avery_5160");
  await setSessionCookies(page, account.session);
  const unavailable = new Set(["label-templates", "label-templates/presets"]);
  for (const endpoint of unavailable) {
    await page.route(`**/api/v1/${endpoint}`, route =>
      unavailable.has(endpoint)
        ? route.fulfill({ status: 500, json: { error: "transient fixture" } })
        : route.continue()
    );
  }

  await page.goto("/label-templates/print?tab=assets");
  const alert = page.getByRole("alert");
  await expect(alert.getByText("Could not load label templates.")).toBeVisible();
  unavailable.delete("label-templates");
  await alert.getByRole("button", { name: "Retry" }).click();
  await page.locator("#template").click();
  await page.getByRole("option", { name: /Print-ahead fixture/ }).click();
  await expect(alert.getByText("Could not load the selected template’s preset.")).toBeVisible();
  const download = page.getByRole("button", { name: "Download PDF" });
  await expect(download).toBeDisabled();
  unavailable.delete("label-templates/presets");
  await alert.getByRole("button", { name: "Retry" }).click();

  const start = page.getByLabel("First asset ID");
  const end = page.getByLabel("Last asset ID");
  const position = page.getByLabel("Start at label position");
  await start.fill("5");
  await expect(end).toHaveValue("34");
  await position.fill("1.5");
  await expect(page.getByText(/position of the first label must be a whole number between 1 and 30/)).toBeVisible();
  await expect(end).toHaveValue("34");
  await expect(download).toBeDisabled();
  await position.fill("31");
  await expect(download).toBeDisabled();
  await position.fill("2");
  await expect(end).toHaveValue("33");
  await end.fill("65");
  await position.fill("5");
  await start.fill("6");
  await expect(end).toHaveValue("65");
  await expect(download).toBeEnabled();

  const started = Promise.withResolvers<void>();
  const hold = Promise.withResolvers<void>();
  await page.route(`**/api/v1/label-templates/${id}/render-assets`, async route => {
    expect(route.request().postDataJSON()).toMatchObject({ startAssetId: 6, endAssetId: 65, skipLabels: 4 });
    started.resolve();
    await hold.promise;
    const response = await route.fetch();
    expect(response.status(), await response.text()).toBe(200);
    await route.fulfill({ response });
  });
  try {
    const downloaded = page.waitForEvent("download");
    await download.click();
    await started.promise;
    await start.fill("7");
    await end.fill("77");
    hold.resolve();
    expect((await downloaded).suggestedFilename()).toBe("asset-labels-6-65.pdf");
  } finally {
    hold.resolve();
  }
});

test("label import round-trips an export with several images and validates DPI before create", async ({
  page,
  request,
}) => {
  const account = await owner(request);
  const headers = { ...account.headers, "X-Tenant": account.tenant };
  const name = "Several embedded images fixture";
  const image = new PNG({ width: 400, height: 400 });
  for (let i = 0; i < image.data.length; i += 4) {
    image.data[i] = (i / 4) & 255;
    image.data[i + 1] = (i / 1600) & 255;
    image.data[i + 2] = 220;
    image.data[i + 3] = 255;
  }
  const png = PNG.sync.write(image, { colorType: 2, deflateLevel: 0 });
  expect(png.length).toBeLessThan(512 * 1024);
  const src = `data:image/png;base64,${png.toString("base64")}`;
  const objects = Array.from({ length: 8 }, (_, index) => ({
    type: "Image",
    originX: "left",
    originY: "top",
    left: (index % 4) * 30,
    top: Math.floor(index / 4) * 30,
    width: 400,
    height: 400,
    scaleX: 0.07,
    scaleY: 0.07,
    src,
  }));
  const original = await request.post("/api/v1/label-templates", {
    headers,
    data: { name, width: 62, height: 29, dpi: 300, outputFormat: "png", canvasData: { version: "6.0.0", objects } },
  });
  expect(original.ok()).toBeTruthy();
  await setSessionCookies(page, account.session);
  await page.goto("/label-templates");
  await page.getByRole("button", { name: new RegExp(`More actions.*${name}`, "i") }).click();
  const downloadable = page.waitForEvent("download");
  await page.getByRole("menuitem", { name: "Export JSON" }).click();
  const exported = await downloadable;
  const buffer = await readFile((await exported.path())!);
  expect(buffer.length).toBeGreaterThan(4 * 1024 * 1024);
  const picker = page.locator("input[type=file]");
  let creates = 0;
  page.on("request", r => {
    if (r.method() === "POST" && r.url().endsWith("/api/v1/label-templates")) creates++;
  });
  const setFile = (name: string, buffer: Buffer) =>
    picker.setInputFiles({ name, mimeType: "application/json", buffer });
  const copied = page.waitForResponse(
    r => r.request().method() === "POST" && r.url().endsWith("/api/v1/label-templates")
  );
  await setFile(exported.suggestedFilename(), buffer);
  const saved = await copied;
  expect(saved.status()).toBe(201);
  const copy = await saved.json();
  expect(copy.dpi).toBe(300);
  expect(copy.canvasData.objects).toEqual(objects);
  const { canvasData, ...small } = JSON.parse(buffer.toString());
  await setFile(
    "fractional-dpi.json",
    Buffer.from(JSON.stringify({ ...small, dpi: 300.5, canvasData: { objects: [] } }))
  );
  await expect(page.getByText("This file is not a label template export").first()).toBeVisible();
  await setFile("oversized.json", Buffer.alloc(8 * 1024 * 1024 + 1, 32));
  await expect(page.getByText(/larger than 8 MiB/)).toBeVisible();
  expect(creates).toBe(1);
});
