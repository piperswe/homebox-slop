import { expect, test, type Page } from "../playwright";
import type { WriteInputBarcodeFormat } from "zxing-wasm/writer";
import { renderBarcode, type RasterBarcode } from "./barcode";
import { expectCameraFrame, expectPlayingCamera } from "./camera-preview";
import { setSessionCookies } from "./session";

// Requests the service worker makes are out of reach of page.route.
test.use({ serviceWorkers: "block" });

/** A canvas stands in for the camera and shows whatever `window.__showBarcode` was given. */
function installCamera() {
  let sprite: HTMLCanvasElement | null = null;
  let angle = 0;
  let redMarker = false;
  (
    window as unknown as {
      __showBarcode: (b: (RasterBarcode & { angle?: number }) | null) => boolean;
    }
  ).__showBarcode = b => {
    redMarker = !redMarker;
    // Reset the existing synthetic source track when a new frame is supplied.
    // Linux WebKit can otherwise keep showing the first captured frame even
    // while the source canvas changes. The native video marker/decoder checks
    // below remain strict; no app video or decoder is patched.
    for (const output of outputs) {
      if (output.track.readyState !== "live") continue;
      output.track.enabled = false;
      requestAnimationFrame(() => {
        if (output.track.readyState === "live") output.track.enabled = true;
      });
    }
    if (!b) {
      sprite = null;
      return redMarker;
    }
    const off = document.createElement("canvas");
    off.width = b.width;
    off.height = b.height;
    const ctx = off.getContext("2d")!;
    const img = ctx.createImageData(b.width, b.height);
    for (let i = 0; i < b.pixels.length; i++) {
      const v = b.pixels[i]!;
      img.data[i * 4] = v;
      img.data[i * 4 + 1] = v;
      img.data[i * 4 + 2] = v;
      img.data[i * 4 + 3] = 255;
    }
    ctx.putImageData(img, 0, 0);
    sprite = off;
    angle = b.angle ?? 0;
    return redMarker;
  };

  const outputs: Array<{ canvas: HTMLCanvasElement; track: MediaStreamTrack }> = [];
  const removeStoppedOutputs = () => {
    for (let i = outputs.length - 1; i >= 0; i--) {
      const output = outputs[i]!;
      if (output.track.readyState === "ended") {
        output.canvas.remove();
        outputs.splice(i, 1);
      }
    }
  };
  (window as unknown as { __hbCameraStub?: { frameDiagnostics: () => unknown } }).__hbCameraStub = {
    frameDiagnostics: () =>
      outputs.map(({ canvas, track }) => {
        const ctx = canvas.getContext("2d")!;
        return {
          readyState: track.readyState,
          marker: Array.from(ctx.getImageData(5, 5, 1, 1).data),
          center: Array.from(ctx.getImageData(canvas.width / 2, canvas.height / 2, 1, 1).data),
        };
      }),
  };
  const getUserMedia = async () => {
    removeStoppedOutputs();
    const canvas = document.createElement("canvas");
    canvas.width = 640;
    canvas.height = 480;
    canvas.setAttribute("aria-hidden", "true");
    canvas.setAttribute("data-hb-camera-source", "");
    canvas.style.cssText = "position:fixed;top:0;left:0;opacity:0.01;pointer-events:none;z-index:-1;";
    document.body.appendChild(canvas);
    const context = canvas.getContext("2d", { alpha: false })!;
    const drawMarker = () => {
      context.fillStyle = redMarker ? "#ff0000" : "#0000ff";
      context.fillRect(0, 0, 16, 16);
    };
    // Paint before opening the stream so its first captured frame is valid.
    context.fillStyle = "#ffffff";
    context.fillRect(0, 0, canvas.width, canvas.height);
    drawMarker();
    const stream = canvas.captureStream(30);
    const [track] = stream.getVideoTracks() as (MediaStreamTrack & { requestFrame?: () => void })[];
    if (track) outputs.push({ canvas, track });
    const timer = setInterval(() => {
      if (track?.readyState !== "live") {
        clearInterval(timer);
        canvas.remove();
        removeStoppedOutputs();
        return;
      }
      context.fillStyle = sprite ? "#ffffff" : Math.floor(performance.now() / 80) % 2 ? "#f3f3f3" : "#ffffff";
      context.fillRect(0, 0, canvas.width, canvas.height);
      if (!sprite) {
        drawMarker();
        track.requestFrame?.();
        return;
      }
      const maxW = canvas.width - 80;
      const maxH = canvas.height - 80;
      const ratio = Math.min(maxW / sprite.width, maxH / sprite.height);
      const scale = ratio >= 1 ? Math.floor(ratio) : ratio;
      const drawW = Math.round(sprite.width * scale);
      const drawH = Math.round(sprite.height * scale);
      const ox = Math.floor((canvas.width - drawW) / 2);
      const oy = Math.floor((canvas.height - drawH) / 2);
      context.imageSmoothingEnabled = false;
      context.save();
      context.translate(canvas.width / 2, canvas.height / 2);
      context.rotate((angle * Math.PI) / 180);
      context.drawImage(sprite, ox - canvas.width / 2, oy - canvas.height / 2, drawW, drawH);
      context.restore();
      // Frame marker changes only when a new barcode is provided; a
      // neighboring changing patch keeps the captured stream producing frames.
      drawMarker();
      context.fillStyle = Math.floor(performance.now() / 80) % 2 ? "#000000" : "#ffffff";
      context.fillRect(16, 0, 16, 16);
      track.requestFrame?.();
    }, 50);
    return stream;
  };

  Object.defineProperty(navigator, "mediaDevices", {
    configurable: true,
    value: { getUserMedia, enumerateDevices: async () => [] },
  });
}

async function login(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: {
      username: "demo@example.com",
      password: "demodemo",
      stayLoggedIn: false,
    },
  });
  expect(response.ok()).toBe(true);
  const session = await response.json();
  await setSessionCookies(page, session);
  return {
    Authorization: `Bearer ${String(session.token).replace(/^Bearer /, "")}`,
  };
}

async function inventory(page: Page, headers: Record<string, string>) {
  const run = Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
  const types: { id: string; isLocation: boolean }[] = await (
    await page.request.get("/api/v1/entity-types", { headers })
  ).json();
  const create = async (data: Record<string, unknown>): Promise<string> => {
    const response = await page.request.post("/api/v1/entities", {
      headers,
      data,
    });
    expect(response.ok()).toBe(true);
    return (await response.json()).id;
  };
  const locationName = `Finder shelf ${run}`;
  const itemName = `Finder drill ${run}`;
  const locationId = await create({
    name: locationName,
    description: "",
    quantity: 1,
    entityTypeId: types.find(t => t.isLocation)!.id,
  });
  const itemId = await create({
    name: itemName,
    description: "",
    quantity: 1,
    parentId: locationId,
  });
  return { locationId, locationName, itemId, itemName };
}

async function showRaster(page: Page, raster: RasterBarcode & { angle?: number }) {
  const video = page.locator("video:visible");
  await expectPlayingCamera(video);
  const marker = await page.evaluate(
    b => (window as unknown as { __showBarcode: (m: RasterBarcode & { angle?: number }) => boolean }).__showBarcode(b),
    raster
  );
  // A live, unpaused video can still be showing a stale white canvas in
  // WebKit. Prove this particular barcode frame reached the actual video
  // before asserting decoder or location behavior.
  await expectCameraFrame(video, marker);
}

async function show(page: Page, text: string, format: WriteInputBarcodeFormat = "QRCode") {
  await showRaster(page, await renderBarcode(text, format));
}

test("finds a location's label and lists what is inside", async ({ page, baseURL }) => {
  await page.addInitScript(installCamera);
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { locationId, locationName, itemId, itemName } = await inventory(page, headers);

  await page.goto(`/location/${locationId}`);
  await page.getByRole("link", { name: "Find box" }).click();
  await expect(page.getByTestId("box-finder-target")).toContainText(locationName);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera");

  // Another label is read but is not a match.
  await show(page, "SOMETHING-ELSE");
  await expect(page.getByTestId("box-finder-status")).toContainText("Checked 1 other label", { timeout: 15_000 });

  await show(page, `${new URL(baseURL!).origin}/location/${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 15_000,
  });
  const item = page.getByRole("link", { name: itemName });
  await expect(item).toBeVisible();

  await item.click();
  await expect(page).toHaveURL(`/item/${itemId}`);
  expect(errors).toEqual([]);
});

test("finds a box labeled with Code 128 and DataMatrix barcodes", async ({ page }) => {
  await page.addInitScript(installCamera);
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { locationId, itemId: id, itemName: name } = await inventory(page, headers);
  const response = await page.request.get(`/api/v1/entities/${locationId}`, {
    headers,
  });
  expect(response.ok()).toBe(true);
  const { assetId: code } = await response.json();

  await page.goto(`/box-finder?item=${id}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });

  // A different Code 128 label counts as a checked non-match.
  await show(page, "OTHER-128", "Code128");
  await expect(page.getByTestId("box-finder-status")).toContainText("Checked 1 other label", { timeout: 15_000 });

  // Target Code 128 label matches.
  await show(page, code, "Code128");
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 15_000,
  });
  await expect(page.getByRole("link", { name })).toBeVisible();

  // Also works with DataMatrix on a fresh visit.
  await page.goto(`/box-finder?asset=${code}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });
  await show(page, code, "DataMatrix");
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 15_000,
  });
  expect(errors).toEqual([]);
});

test("finds a short Code 128 tape label held at an angle", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId } = await inventory(page, headers);
  const response = await page.request.get(`/api/v1/entities/${locationId}`, {
    headers,
  });
  expect(response.ok()).toBe(true);
  const { assetId: code } = await response.json();
  await page.goto(`/box-finder?location=${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera");
  const symbol = await renderBarcode(code, "Code128");
  const width = 448;
  const height = 34;
  const pixels = Array.from(
    { length: width * height },
    (_, i) =>
      symbol.pixels[Math.floor(symbol.height / 2) * symbol.width + Math.floor(((i % width) * symbol.width) / width)]!
  );
  await showRaster(page, { width, height, pixels, angle: 11 });
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 20_000,
  });
});

// Self-hosted WASM must make zero CDN requests and work without vibration or torch.
test("works without vibration, torch or external CDN access", async ({ page }) => {
  await page.addInitScript(installCamera);
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "vibrate", {
      configurable: true,
      value: undefined,
    });
    Object.defineProperty(MediaStreamTrack.prototype, "getCapabilities", {
      configurable: true,
      value: undefined,
    });
  });
  const cdnRequests: string[] = [];
  await page.context().route(/jsdelivr\.net/, route => {
    cdnRequests.push(route.request().url());
    return route.abort();
  });
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { itemId, locationId, itemName } = await inventory(page, headers);

  await page.goto(`/box-finder?item=${itemId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });

  await page.getByRole("button", { name: "Feedback settings" }).click();
  await expect(page.getByText("This browser does not support vibration.")).toBeVisible();
  await expect(page.getByText(/does not let a web app control the flashlight/)).toBeVisible();
  await page.getByRole("button", { name: "Test" }).first().click();
  await page.getByRole("button", { name: "Close" }).click();

  await show(page, locationId);
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 20_000,
  });
  await expect(page.getByRole("link", { name: itemName })).toBeVisible();
  expect(cdnRequests).toEqual([]);
  expect(errors).toEqual([]);
});

test("falls back to ImageData frame capture when createImageBitmap is unavailable", async ({ page }) => {
  await page.addInitScript(installCamera);
  await page.addInitScript(() => {
    Object.defineProperty(window, "createImageBitmap", {
      configurable: true,
      value: undefined,
    });
  });
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { locationId, itemName } = await inventory(page, headers);
  const location = await page.request.get(`/api/v1/entities/${locationId}`, { headers });
  expect(location.ok()).toBe(true);
  const { assetId } = await location.json();

  await page.goto(`/box-finder?location=${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });
  await show(page, assetId, "Code128");
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 15_000,
  });
  await expect(page.getByRole("link", { name: itemName })).toBeVisible();
  expect(errors).toEqual([]);
});

test("shows an error instead of hanging when the local WASM binary cannot load", async ({ page }) => {
  await page.addInitScript(installCamera);
  await page.context().route(/zxing_reader.*\.wasm/, route => route.abort());
  const headers = await login(page);
  const { locationId } = await inventory(page, headers);

  await page.goto(`/box-finder?location=${locationId}`);
  await expect(page.getByRole("alert")).toContainText("The barcode reader stopped working", { timeout: 15_000 });
});

test("an item's actual location wins over legacy Box Code fields", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId, locationName } = await inventory(page, headers);
  const code = `BOX-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`.toUpperCase();
  const name = `Finder saw ${code}`;
  const response = await page.request.post("/api/v1/entities", {
    headers,
    data: {
      name,
      description: "",
      quantity: 1,
      parentId: locationId,
      fields: [
        {
          name: "Box Code",
          type: "text",
          textValue: code,
          numberValue: 0,
          booleanValue: false,
        },
      ],
    },
  });
  expect(response.ok()).toBe(true);
  const { id } = await response.json();

  await page.goto(`/box-finder?item=${id}&pick=0.5`);
  await expect(page.getByRole("button", { name: locationName })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("box-finder-target")).toContainText(locationName);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });
  await show(page, code);
  await expect(page.getByTestId("box-finder-status")).toContainText("Checked 1 other label", { timeout: 15_000 });
  await show(page, `${new URL(page.url()).origin}/location/${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 15_000,
  });
  await expect(page.getByRole("link", { name })).toBeVisible();
});

test("every control can be reached on a phone held sideways", async ({ page }) => {
  await page.setViewportSize({ width: 640, height: 320 });
  await page.addInitScript(installCamera);
  await page.addInitScript(() => {
    navigator.mediaDevices.enumerateDevices = async () =>
      ["a", "b"].map(id => ({ deviceId: id, groupId: id, kind: "videoinput", label: id }) as MediaDeviceInfo);
  });
  const headers = await login(page);
  const { itemId, locationId } = await inventory(page, headers);
  await page.route("**/api/v1/entities?*", async route => {
    // A container as well as a content, so there are two targets to choose from.
    if (!new URL(route.request().url()).searchParams.has("parentItemIds")) return route.fallback();
    const item = await (await page.request.get(`/api/v1/entities/${itemId}`, { headers })).json();
    await route.fulfill({ json: { items: [item], total: 1, page: 1, pageSize: 1 } });
  });
  const main = page.locator("main");
  const reach = async (name: string) => {
    const button = main.getByRole("button", { name, exact: true });
    await button.scrollIntoViewIfNeeded();
    await expect(button, name).toBeInViewport({ ratio: 1 });
    await button.click({ trial: true });
  };
  await page.goto(`/box-finder?item=${itemId}`);
  await expect(main.locator("[aria-pressed]")).toHaveCount(2);
  for (const name of ["Feedback settings", "Switch camera"]) await reach(name);
  for (const option of await main.locator("[aria-pressed]").all()) {
    await option.scrollIntoViewIfNeeded();
    await option.click({ trial: true });
  }
  await main.getByRole("button", { name: "Feedback settings" }).click();
  await reach("Close");
  // The panel stays within the page, and its last control can be scrolled to.
  const panel = main.getByRole("region", { name: "Feedback settings" });
  const [inner, outer] = [(await panel.boundingBox())!, (await main.boundingBox())!];
  expect(inner.y).toBeGreaterThanOrEqual(outer.y - 1);
  const last = panel.getByRole("button").last();
  await last.scrollIntoViewIfNeeded();
  await last.click({ trial: true });
  await main.getByRole("button", { name: "Close" }).click();

  await page.route(`**/api/v1/entities/${locationId}**`, route => route.abort("failed"));
  await page.goto(`/box-finder?location=${locationId}`);
  for (const name of ["Retry", "Switch camera"]) await reach(name);
});

test("the picture and its controls fit below the header, also for those who chose the legacy one", async ({ page }) => {
  await page.addInitScript(installCamera);
  // For this page only: saved settings would reach every other test of this user.
  await page.route("**/api/v1/users/self/settings", async route => {
    if (route.request().method() !== "GET") return route.fulfill({ status: 200, json: {} });
    const response = await route.fetch();
    const { item } = await response.json();
    await route.fulfill({ response, json: { item: { ...item, displayLegacyHeader: true } } });
  });
  await login(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/home");
  // The standard header, with its search box, makes way for the legacy one.
  await expect(page.getByRole("main").locator("header[data-no-pull-refresh]")).toBeHidden();
  await page.getByRole("navigation", { name: "Main navigation" }).getByRole("link", { name: "Box finder" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Box finder" })).toBeVisible();
  for (const width of [1024, 1440, 1920]) {
    await page.setViewportSize({ width, height: 900 });
    const video = (await page.locator("main video").boundingBox())!;
    expect(video.y + video.height, `${width}`).toBeLessThanOrEqual(900.5);
    expect(await page.evaluate(() => document.documentElement.scrollHeight), `${width}`).toBeLessThanOrEqual(900);
  }
});

test("the way back stays where the page was opened from, whatever is looked for", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { itemId, itemName, locationName } = await inventory(page, headers);
  await page.goto(`/item/${itemId}`);
  await page.getByRole("link", { name: "Find box" }).first().click();
  const back = page.getByRole("link", { name: "Back to Item", exact: true });
  await expect(back).toHaveAttribute("href", `/item/${itemId}`);
  const target = page.getByTestId("box-finder-target");
  const look = async (query: string) => {
    await page.getByRole("button", { name: /^(Change|Choose)/ }).click();
    await page.getByLabel("Asset ID or location name").fill(query);
  };
  await look(locationName);
  await page.getByRole("region").getByRole("button", { name: locationName }).click();
  await expect(page).toHaveURL(/\?location=/);
  await expect(target).toContainText(locationName);
  await expect(back).toHaveAttribute("href", `/item/${itemId}`);
  await look("000-012");
  await page.getByRole("button", { name: "Find", exact: true }).click();
  await expect(page).toHaveURL(/\?asset=/);
  await expect(back).toHaveAttribute("href", `/item/${itemId}`);
  await page.reload();
  await back.click();
  await expect(page.getByRole("heading", { name: itemName, level: 1 })).toBeVisible();

  // Opened as a page of its own, it leads nowhere back.
  await page.goto("/box-finder");
  await page.getByLabel("Asset ID or location name").fill(locationName);
  await page.getByRole("region").getByRole("button", { name: locationName }).click();
  await expect(target).toContainText(locationName);
  await expect(page.locator("[data-back-link]")).toHaveCount(0);
});

test("a target is listed by its name, with the path to it below", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId, locationName } = await inventory(page, headers);
  const parent = (await (await page.request.get(`/api/v1/entities/${locationId}`, { headers })).json()) as {
    entityType: { id: string };
  };
  const name = `Drawer ${locationName}`;
  const created = await page.request.post("/api/v1/entities", {
    headers,
    data: { name, quantity: 1, parentId: locationId, entityTypeId: parent.entityType.id },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  await page.goto("/box-finder");
  // The page is one of the app, with its navigation.
  await expect(page.getByRole("navigation").getByRole("link", { name: "Box finder" }).first()).toBeAttached();
  await page.getByLabel("Asset ID or location name").fill(name);
  const row = page.getByRole("region").getByRole("button", { name });
  await expect(row).toHaveText(new RegExp(`^\\s*${name}\\s+${locationName} > ${name}\\s*$`));
});

test("a dismissed target picker can be opened again", async ({ page }) => {
  await page.addInitScript(installCamera);
  await login(page);

  await page.goto("/box-finder");
  await expect(page.getByRole("heading", { name: "What are you looking for?" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("heading", { name: "What are you looking for?" })).toBeHidden();
  await page.getByRole("button", { name: "Choose target" }).click();
  await expect(page.getByRole("heading", { name: "What are you looking for?" })).toBeVisible();
});

test("an item that cannot be loaded does not claim to be scanning for it", async ({ page }) => {
  await page.addInitScript(installCamera);
  await login(page);

  await page.goto("/box-finder?item=00000000-0000-0000-0000-000000000000");
  await expect(page.getByRole("alert")).toContainText("Could not load the target.");
  await expect(page.getByRole("alert")).not.toContainText("still matches");
  await expect(page.getByTestId("box-finder-status")).toHaveText("");
});

test("rejects an invalid URL and accepts a canonical asset submitted by the picker", async ({ page }) => {
  await page.addInitScript(installCamera);
  await login(page);
  await page.route("**/api/v1/assets/123?*", route => route.fulfill({ json: { items: [] } }));
  await page.goto("/box-finder?asset=000-000");
  const heading = page.getByRole("heading", { name: "What are you looking for?" });
  await expect(heading).toBeVisible();
  await expect(page.getByTestId("box-finder-target")).toHaveCount(0);
  await page.getByRole("textbox", { name: /asset/i }).fill("000-123");
  await page.getByRole("button", { name: "Find", exact: true }).click();
  await expect(page).toHaveURL(/asset=123$/);
  await expect(page.getByTestId("box-finder-status")).toContainText("Scanning for the label text");
  await show(page, "000-123");
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 15_000 });
  await expect(page.getByRole("button", { name: /contents/i })).toHaveCount(0);
  await expect(page.getByText("No contents recorded.")).toHaveCount(0);
});

test("preserves exact asset IDs above the JavaScript safe integer range", async ({ page }) => {
  await page.addInitScript(installCamera);
  await login(page);
  await page.route("**/api/v1/assets/9007199254740992?*", route => route.fulfill({ json: { items: [] } }));
  await page.goto("/box-finder");
  await page.getByRole("textbox", { name: /asset/i }).fill("900-7199254740992");
  const lookup = page.waitForRequest("**/api/v1/assets/9007199254740992?*");
  await page.getByRole("button", { name: "Find", exact: true }).click();
  await lookup;
  await expect(page).toHaveURL(/asset=9007199254740992$/);
  await expect(page.getByTestId("box-finder-status")).toContainText("Scanning for the label text");
});

test("matches a failed location lookup by ID and never presents unknown contents", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId } = await inventory(page, headers);
  await page.route(`**/api/v1/entities/${locationId}`, route => route.fulfill({ status: 500 }));
  await page.goto(`/box-finder?location=${locationId}`);
  await expect(page.getByRole("alert")).toContainText("Could not load the target");
  await expect(page.getByTestId("box-finder-target")).toContainText(locationId);
  await show(page, `${new URL(page.url()).origin}/location/${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText(`Found ${locationId}`, { timeout: 15_000 });
  await expect(page.getByRole("alert")).toContainText("Could not load the target");
  await expect(page.getByRole("button", { name: /contents/i })).toHaveCount(0);
  await expect(page.getByText("No contents recorded.")).toHaveCount(0);
});

test("shows actual empty contents for an uppercase location ID and closes from header focus", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const types = await (await page.request.get("/api/v1/entity-types", { headers })).json();
  const response = await page.request.post("/api/v1/entities", {
    headers,
    data: {
      name: "Empty Finder shelf",
      description: "",
      quantity: 1,
      entityTypeId: types.find((type: { isLocation: boolean }) => type.isLocation).id,
    },
  });
  expect(response.ok()).toBe(true);
  const { id } = await response.json();
  await page.goto(`/box-finder?location=${id.toUpperCase()}`);
  await expect(page.getByTestId("box-finder-target")).toContainText("Empty Finder shelf");
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera");
  await show(page, `${new URL(page.url()).origin}/location/${id}`);
  const empty = page.getByText("No contents recorded.");
  await expect(empty).toBeVisible({ timeout: 15_000 });
  const back = page.getByRole("link", { name: "Back to Location", exact: true });
  await back.focus();
  await expect(back).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(empty).toBeHidden();
});

test("a stale lookup cannot resolve or clear a newer target lookup", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const first = await inventory(page, headers);
  const second = await inventory(page, headers);
  const firstStarted = Promise.withResolvers<void>();
  const secondStarted = Promise.withResolvers<void>();
  const firstRelease = Promise.withResolvers<void>();
  const secondRelease = Promise.withResolvers<void>();
  await page.route(`**/api/v1/entities/${first.locationId}`, async route => {
    firstStarted.resolve();
    await firstRelease.promise;
    await route.continue();
  });
  await page.route(`**/api/v1/entities/${second.locationId}`, async route => {
    secondStarted.resolve();
    await secondRelease.promise;
    await route.continue();
  });
  try {
    await page.goto(`/box-finder?location=${first.locationId}`);
    await firstStarted.promise;
    await page.getByRole("button", { name: "Change", exact: true }).click();
    await page.getByRole("textbox", { name: /asset/i }).fill(second.locationName);
    await page.getByRole("button", { name: second.locationName }).click();
    await secondStarted.promise;

    const completed = page.waitForResponse(response => response.url().endsWith(`/api/v1/entities/${first.locationId}`));
    firstRelease.resolve();
    await (await completed).finished();
    await expect(page.getByTestId("box-finder-status")).toContainText("Looking up the target");
    await expect(page.getByTestId("box-finder-target")).not.toContainText(first.locationName);

    secondRelease.resolve();
    await expect(page.getByTestId("box-finder-target")).toContainText(second.locationName);
    await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera");
  } finally {
    firstRelease.resolve();
    secondRelease.resolve();
  }
});

test("AR Scanner shows the total of priced inventory nested inside a location", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId, locationName, itemId } = await inventory(page, headers);
  const parent = await (await page.request.get(`/api/v1/entities/${itemId}`, { headers })).json();
  const childInput = { name: "Priced AR fixture", quantity: 1, parentId: itemId, entityTypeId: parent.entityType.id };
  const created = await page.request.post("/api/v1/entities", {
    headers,
    data: childInput,
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const child = await created.json();
  const priced = await page.request.put(`/api/v1/entities/${child.id}`, {
    headers,
    data: { ...childInput, id: child.id, purchasePrice: 123.45 },
  });
  expect(priced.ok(), await priced.text()).toBeTruthy();
  const detail = await page.request.get(`/api/v1/entities/${locationId}`, { headers });
  expect(detail.ok()).toBeTruthy();
  expect((await detail.json()).totalPrice).toBe(123.45);

  await page.goto("/scanner-ar");
  await show(page, `${new URL(page.url()).origin}/location/${locationId}`);
  await expect(page.getByText(locationName, { exact: true })).toBeVisible({ timeout: 15_000 });
  await expect(page.getByText("$123.45", { exact: true })).toBeVisible();
});

test("AR Scanner maps the card border box to perspective corners and falls back below a collinear scan", async ({
  page,
}) => {
  await page.setViewportSize({ width: 640, height: 480 });
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId, locationName } = await inventory(page, headers);
  const perspective = [
    { x: 185, y: 100 },
    { x: 420, y: 115 },
    { x: 395, y: 275 },
    { x: 200, y: 263 },
  ];
  const crossed = [
    { x: 100, y: 100 },
    { x: 300, y: 100 },
    { x: 100, y: 300 },
    { x: 300, y: 300 },
  ];
  const collinear = [
    { x: 110, y: 100 },
    { x: 410, y: 100 },
    { x: 375, y: 100 },
    { x: 145, y: 100 },
  ];
  await page.addInitScript(
    ({ perspective, collinear, crossed, locationId }) => {
      const NativeWorker = window.Worker;
      window.Worker = class extends NativeWorker {
        constructor(url: string | URL, options?: WorkerOptions) {
          if (!String(url).includes("barcode-detector")) {
            super(url, options);
            return;
          }
          const testQuad = sessionStorage.getItem("ar-test-quad");
          const corners = testQuad === "collinear" ? collinear : testQuad === "crossed" ? crossed : perspective;
          const minX = Math.min(...corners.map(point => point.x));
          const minY = Math.min(...corners.map(point => point.y));
          const frame = {
            width: 640,
            height: 480,
            unreadable: [],
            barcodes: [
              {
                format: "QRCode",
                rawValue: `${location.origin}/location/${locationId}`,
                cornerPoints: corners,
                boundingBox: {
                  x: minX,
                  y: minY,
                  width: Math.max(...corners.map(point => point.x)) - minX,
                  height: Math.max(...corners.map(point => point.y)) - minY,
                },
              },
            ],
          };
          const script = new Blob(
            [
              `
          self.postMessage({ type: "ready", hasOffscreenCanvas: false });
          self.onmessage = ({ data }) => {
            if (data.type === "detect") self.postMessage({ type: "result", id: data.id, frame: ${JSON.stringify(frame)} });
          };
        `,
            ],
            { type: "text/javascript" }
          );
          super(URL.createObjectURL(script), options);
        }
      };
    },
    { perspective, collinear, crossed, locationId }
  );
  const card = page.locator("div[style*='transform-origin']").filter({
    has: page.getByText(locationName, { exact: true }),
  });
  await page.goto("/scanner-ar");
  await expect(card).toBeVisible({ timeout: 15_000 });
  await expect(card).toHaveCSS("transform", /^matrix3d\(/);
  // The card grows when its text arrives, and takes its new shape a moment later.
  await expect(async () => {
    const geometry = await card.evaluate(element => {
      const node = element as HTMLElement;
      const m = new DOMMatrix(getComputedStyle(node).transform);
      const points = [
        [0, 0],
        [node.offsetWidth, 0],
        [node.offsetWidth, node.offsetHeight],
        [0, node.offsetHeight],
      ].map(([x, y]) => {
        const p = m.transformPoint(new DOMPoint(x, y));
        return { x: p.x / p.w, y: p.y / p.w };
      });
      const box = node.getBoundingClientRect();
      return {
        points,
        aspect: node.offsetHeight / node.offsetWidth,
        box: { x: box.x, y: box.y, right: box.right, bottom: box.bottom },
      };
    });
    const edgePoint = (side: number, distance: number) => {
      const top = perspective[side === 0 ? 0 : 1]!;
      const bottom = perspective[side === 0 ? 3 : 2]!;
      const dx = bottom.x - top.x;
      const dy = bottom.y - top.y;
      const factor = 8 / Math.hypot(dx, dy) + distance;
      return { x: bottom.x + dx * factor, y: bottom.y + dy * factor };
    };
    const expected = [edgePoint(0, 0), edgePoint(1, 0), edgePoint(1, geometry.aspect), edgePoint(0, geometry.aspect)];
    for (const [i, point] of expected.entries()) {
      expect(Math.abs(geometry.points[i]!.x - point.x)).toBeLessThan(0.5);
      expect(Math.abs(geometry.points[i]!.y - point.y)).toBeLessThan(0.5);
    }
    expect(geometry.box.x).toBeCloseTo(Math.min(...geometry.points.map(point => point.x)), 1);
    expect(geometry.box.bottom).toBeCloseTo(Math.max(...geometry.points.map(point => point.y)), 1);
  }).toPass({ timeout: 5000 });

  await page.evaluate(() => sessionStorage.setItem("ar-test-quad", "collinear"));
  await page.reload();
  await expect(card).toBeVisible({ timeout: 15_000 });
  await expect(card).toHaveCSS("transform", /^matrix\(/);
  const flat = (await card.boundingBox())!;
  expect(flat.x + flat.width / 2).toBeCloseTo(260, 1);
  expect(flat.y).toBeCloseTo(108, 1);

  await page.evaluate(() => sessionStorage.setItem("ar-test-quad", "crossed"));
  await page.reload();
  await expect(card).toBeVisible({ timeout: 15_000 });
  await expect(card).toHaveCSS("transform", /^matrix\(/);
  const crossedFallback = (await card.boundingBox())!;
  expect(crossedFallback.x + crossedFallback.width / 2).toBeCloseTo(200, 1);
  expect(crossedFallback.y).toBeCloseTo(308, 1);
});
