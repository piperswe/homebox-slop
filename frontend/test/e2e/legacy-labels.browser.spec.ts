import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { expect, test } from "@playwright/test";
import { prepareZXingModule, readBarcodes } from "zxing-wasm/reader";

const require = createRequire(import.meta.url);
const readerWasm = readFileSync(require.resolve("zxing-wasm/reader/zxing_reader.wasm"));
prepareZXingModule({
  overrides: {
    wasmBinary: readerWasm.buffer.slice(readerWasm.byteOffset, readerWasm.byteOffset + readerWasm.byteLength),
  },
});

test("legacy QR generation preserves literal query text and invalid asset IDs are client errors", async ({
  request,
}) => {
  const login = await request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const { token } = (await login.json()) as { token: string };
  const headers = { Authorization: token.startsWith("Bearer") ? token : `Bearer ${token}` };

  for (const payload of ["literal+%20", "50% off + tax"]) {
    const rendered = await request.get("/api/v1/qrcode", { headers, params: { data: payload } });
    expect(rendered.ok()).toBeTruthy();
    const decoded = (
      await readBarcodes(new Uint8Array(await rendered.body()), { formats: ["QRCode"], textMode: "Plain" })
    ).filter(result => result.isValid);
    expect(decoded).toHaveLength(1);
    expect(decoded[0]!.text).toBe(payload);
  }

  for (const id of ["-1", "0", "bad"]) {
    const response = await request.get(`/api/v1/labelmaker/asset/${id}`, { headers });
    expect(response.status()).toBe(400);
  }
});

test("page and asset QR dialog encodes a navigable URL exactly once", async ({ page }) => {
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
  const itemType = ((await types.json()) as { id: string; isLocation: boolean }[]).find(type => !type.isLocation)!;
  const created = await page.request.post("/api/v1/entities", {
    headers,
    data: { name: `QR dialog regression ${Date.now()}`, quantity: 1, entityTypeId: itemType.id },
  });
  expect(created.ok()).toBeTruthy();
  const { id, assetId } = (await created.json()) as { id: string; assetId: string };
  try {
    await page.goto(`/item/${id}?sample=literal%2B%2520&tab=attachments`);
    await page.getByRole("button", { name: "Show QR Code" }).click();
    const dialog = page.getByRole("dialog").filter({ has: page.getByRole("heading", { name: "Page URL" }) });
    const qr = dialog.getByRole("img", { name: "QR code linking to this page" });
    async function check(expected: string) {
      await expect(qr).toBeVisible();
      await expect
        .poll(async () => new URL((await qr.getAttribute("src"))!, page.url()).searchParams.get("data"))
        .toBe(expected);
      const image = await page.request.get(new URL((await qr.getAttribute("src"))!, page.url()).href, { headers });
      expect(image.ok()).toBeTruthy();
      const decoded = (
        await readBarcodes(new Uint8Array(await image.body()), { formats: ["QRCode"], textMode: "Plain" })
      ).filter(result => result.isValid);
      expect(decoded).toHaveLength(1);
      expect(decoded[0]!.text).toBe(expected);
    }
    await check(new URL(`/item/${id}?sample=literal%2B%2520`, page.url()).href);
    await dialog.getByRole("radio", { name: "Asset ID" }).click();
    await check(new URL(`/a/${assetId}`, page.url()).href);
  } finally {
    await page.request.delete(`/api/v1/entities/${id}`, { headers });
  }
});
