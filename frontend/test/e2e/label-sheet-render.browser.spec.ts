import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { expect, test } from "../playwright";
import { prepareZXingModule, readBarcodes } from "zxing-wasm/reader";

const require = createRequire(import.meta.url);
const readerWasm = readFileSync(require.resolve("zxing-wasm/reader/zxing_reader.wasm"));
prepareZXingModule({
  overrides: {
    wasmBinary: readerWasm.buffer.slice(readerWasm.byteOffset, readerWasm.byteOffset + readerWasm.byteLength),
  },
});

test("PNG sheet endpoints retain all selected labels and honor skipped slots", async ({ request }) => {
  const login = await request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const { token } = (await login.json()) as { token: string };
  const headers = { Authorization: token.startsWith("Bearer") ? token : `Bearer ${token}` };
  const templates: string[] = [];
  const locations: string[] = [];
  async function createTemplate(contentSource: "asset_id" | "name", sheet: boolean, rotatedPreset = false) {
    const response = await request.post("/api/v1/label-templates", {
      headers,
      data: {
        name: `PNG sheet regression ${contentSource} ${sheet} ${Date.now()}`,
        description: "",
        width: rotatedPreset ? 25.4 : 30,
        height: rotatedPreset ? 66.7 : 20,
        ...(rotatedPreset ? { preset: "avery_5160", offsetX: 1, offsetY: 2 } : {}),
        dpi: 180,
        outputFormat: "png",
        isShared: false,
        canvasData: {
          version: "6.0.0",
          objects: [
            {
              type: "Group",
              originX: "left",
              originY: "top",
              left: 20,
              top: 10,
              width: 46,
              height: 46,
              data: { type: "barcode", format: "qr", contentSource },
            },
          ],
        },
        ...(sheet
          ? {
              sheetLayout: {
                pageWidth: 65,
                pageHeight: 45,
                columns: 2,
                rows: 2,
                marginLeft: 1,
                marginTop: 1,
                gutterH: 1,
                gutterV: 1,
              },
            }
          : {}),
      },
    });
    expect(response.ok(), await response.text()).toBeTruthy();
    const { id } = (await response.json()) as { id: string };
    templates.push(id);
    return id;
  }

  async function decode(path: string, data: object) {
    const response = await request.post(path, { headers, data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return (
      await readBarcodes(new Uint8Array(await response.body()), {
        formats: ["QRCode"],
        textMode: "Plain",
        maxNumberOfSymbols: 10,
        tryHarder: true,
      })
    ).filter(result => result.isValid);
  }

  try {
    const asset = await createTemplate("asset_id", true);
    const single = await createTemplate("asset_id", false);
    const names = await createTemplate("name", true);
    const body = { startAssetId: 101, endAssetId: 102, format: "png", skipLabels: 1 };
    const codes = await decode(`/api/v1/label-templates/${asset}/render-assets`, body);
    expect(codes.map(result => result.text).sort()).toEqual(["000-101", "000-102"]);
    // With position 0 already used, the first printed label is in column 2.
    expect(codes.find(result => result.text === "000-101")!.position.topLeft.x).toBeGreaterThan(300);
    expect(codes.find(result => result.text === "000-102")!.position.topLeft.y).toBeGreaterThan(200);
    const noSheet = await request.post(`/api/v1/label-templates/${single}/render-assets`, { headers, data: body });
    expect(noSheet.status()).toBe(400);
    const overflow = await request.post(`/api/v1/label-templates/${asset}/render-assets`, {
      headers,
      data: { ...body, endAssetId: 104 },
    });
    expect(overflow.status()).toBe(400);
    const types = await request.get("/api/v1/entity-types", { headers });
    const type = ((await types.json()) as { id: string; isLocation: boolean }[]).find(t => t.isLocation)!;
    const locationNames = ["Sheet bin A", "Sheet bin B"];
    for (const name of locationNames) {
      const created = await request.post("/api/v1/entities", {
        headers,
        data: { name, quantity: 1, entityTypeId: type.id },
      });
      expect(created.ok()).toBeTruthy();
      locations.push((await created.json()).id);
    }
    const rotated = await createTemplate("asset_id", false, true);
    const rotatedCodes = await decode(`/api/v1/label-templates/${rotated}/render-assets`, {
      ...body,
      endAssetId: 103,
      skipLabels: 2,
    });
    expect(rotatedCodes.map(result => result.text).sort()).toEqual(["000-101", "000-102", "000-103"]);
    expect(rotatedCodes.find(result => result.text === "000-101")!.position.topLeft.x).toBeGreaterThan(1700);
    expect(rotatedCodes.find(result => result.text === "000-102")!.position.topLeft.y).toBeGreaterThan(400);
    const renderPath = `/api/v1/label-templates/${rotated}/render`;
    for (const [previewDimensions, expected] of [
      [undefined, [180, 472]],
      [{ width: 30, height: 80, dpi: 180 }, [212, 566]],
    ] as const) {
      const png = await request.post(renderPath, {
        headers,
        data: {
          format: "png",
          itemIds: [locations[0]],
          ...(previewDimensions ? { previewDimensions, canvasData: JSON.stringify({ objects: [] }) } : {}),
        },
      });
      expect(png.ok(), await png.text()).toBeTruthy();
      const bytes = await png.body();
      expect([bytes.readUInt32BE(16), bytes.readUInt32BE(20)]).toEqual(expected);
    }
    const locationCodes = await decode(`/api/v1/label-templates/${names}/render-locations`, {
      locationIds: locations,
      format: "png",
      skipLabels: 1,
    });
    expect(locationCodes.map(result => result.text).sort()).toEqual(locationNames);
  } finally {
    for (const id of templates) await request.delete(`/api/v1/label-templates/${id}`, { headers });
    for (const id of locations) await request.delete(`/api/v1/entities/${id}`, { headers });
  }
});
