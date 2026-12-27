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

test("legacy QR generation preserves literal query text and invalid asset IDs are client errors", async ({ request }) => {
  const login = await request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const { token } = (await login.json()) as { token: string };
  const headers = { Authorization: token.startsWith("Bearer") ? token : `Bearer ${token}` };

  for (const payload of ["literal+%20", "50% off + tax"]) {
    const rendered = await request.get("/api/v1/qrcode", { headers, params: { data: payload } });
    expect(rendered.ok()).toBeTruthy();
    const decoded = (await readBarcodes(new Uint8Array(await rendered.body()), { formats: ["QRCode"], textMode: "Plain" })).filter(
      result => result.isValid
    );
    expect(decoded).toHaveLength(1);
    expect(decoded[0]!.text).toBe(payload);
  }

  for (const id of ["-1", "0", "bad"]) {
    const response = await request.get(`/api/v1/labelmaker/asset/${id}`, { headers });
    expect(response.status()).toBe(400);
  }
});
