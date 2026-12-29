import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { fileURLToPath } from "node:url";
import { createHash, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { gunzipSync } from "node:zlib";
import { PNG } from "pngjs";
import { expect, test, type APIRequestContext, type Page } from "../playwright";
import { setSessionCookies } from "./session";

async function createFixture(request: APIRequestContext) {
  const email = `preview-${randomUUID()}@example.com`;
  const password = "StrongPasswordForPreviewFixtures123!";
  const registration = await request.post("/api/v1/users/register", {
    data: { email, name: "Attachment fixtures", password },
  });
  expect(registration.ok(), await registration.text()).toBeTruthy();
  const login = await request.post("/api/v1/users/login", { data: { username: email, password, stayLoggedIn: false } });
  expect(login.ok(), await login.text()).toBeTruthy();
  const session = (await login.json()) as { token: string; attachmentToken: string };
  const headers = { Authorization: session.token };
  const typesResponse = await request.get("/api/v1/entity-types", { headers });
  const types = await typesResponse.json();
  const available = types.items ?? types;
  const typeId = (location: boolean) =>
    available.find((type: { isLocation: boolean }) => type.isLocation === location).id;
  async function entity(location: boolean, parentId?: string) {
    const created = await request.post("/api/v1/entities", {
      headers,
      data: {
        name: location ? "Preview test location" : "Preview test item",
        description: "",
        quantity: 1,
        tagIds: [],
        entityTypeId: typeId(location),
        parentId,
      },
    });
    expect(created.ok(), await created.text()).toBeTruthy();
    return (await created.json()).id as string;
  }
  const locationId = await entity(true);
  const itemId = await entity(false, locationId);
  async function upload(id: string, name: string, type: string, buffer: Buffer, mimeType: string) {
    const uploaded = await request.post(`/api/v1/entities/${id}/attachments`, {
      headers,
      multipart: { type, name, file: { name, buffer, mimeType } },
    });
    expect(uploaded.ok(), await uploaded.text()).toBeTruthy();
    const { attachments } = (await uploaded.json()) as { attachments: { title: string; id: string }[] };
    const match = attachments.find(attachment => attachment.title === name);
    expect(match).toBeDefined();
    return match!.id;
  }
  return { session, itemId, locationId, headers, upload };
}

const fixtureFile = (name: string) => new URL(`../fixtures/attachment-previews/${name}`, import.meta.url);

async function openRow(page: Page, name: string, action: string) {
  const row = page
    .locator("li")
    .filter({ hasText: name })
    .filter({ has: page.getByRole("button", { name: action, exact: true }) });
  await expect(row).toHaveCount(1);
  await row.getByRole("button", { name: action, exact: true }).click();
  return page.getByRole("dialog");
}

type PreviewWorkerWindow = Window & { __previewWorkerPaths: string[] };

async function trackPreviewWorkers(page: Page) {
  await page.addInitScript(() => {
    const paths: string[] = [];
    (window as unknown as PreviewWorkerWindow).__previewWorkerPaths = paths;
    // Playwright request events can miss worker scripts served from cache.
    window.Worker = new Proxy(window.Worker, {
      construct(Worker, args, newTarget) {
        const worker = Reflect.construct(Worker, args, newTarget);
        const path = new URL(String(args[0]), document.baseURI).pathname;
        if (path.includes("/attachment-decoders/")) paths.push(path);
        return worker;
      },
    });
  });

  return () => page.evaluate(() => (window as unknown as PreviewWorkerWindow).__previewWorkerPaths.splice(0));
}

test.describe.configure({ mode: "serial" });

// Only these fault-injection cases need Playwright to own every attachment
// read. Keep Workbox enabled for the production asset and decoder checks.
const routedTest = test.extend({ serviceWorkers: "block" });

test.describe("image attachment entry points", () => {
  test.describe.configure({ mode: "default" });

  test("landscape image preview fits the bordered dialog at desktop and narrow widths", async ({
    page,
    request,
  }, info) => {
    const fixture = await createFixture(request);
    const png = new PNG({ width: 1000, height: 584 });
    for (let offset = 0; offset < png.data.length; offset += 4) {
      const x = (offset / 4) % png.width;
      const y = Math.floor(offset / 4 / png.width);
      const band = Math.floor(x / 150);
      png.data[offset] = 37 + band * 20;
      png.data[offset + 1] = 118 + band * 12;
      png.data[offset + 2] = 180 - Math.floor(y / 6);
      png.data[offset + 3] = 255;
    }
    const file = "landscape-fit-fixture.png";
    await fixture.upload(fixture.itemId, file, "identification", PNG.sync.write(png), "image/png");
    await setSessionCookies(page, fixture.session);
    await page.goto(`/item/${fixture.itemId}?tab=attachments`);
    for (const width of [1280, 390, 275]) {
      await page.setViewportSize({ width, height: 800 });
      const dialog = await openRow(page, file, "View image");
      const image = dialog.getByRole("img", { name: file });
      await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBe(1000);
      const fits = () => dialog.evaluate(element => element.scrollWidth <= element.clientWidth);
      await expect.poll(fits).toBe(true);
      const infoButton = dialog.getByRole("button", { name: "File information" });
      await expect(infoButton).toBeVisible();
      await infoButton.click();
      await expect(dialog.getByText("SHA-256", { exact: false }).first()).toBeVisible();
      await expect.poll(fits).toBe(true);
      await expect(dialog.getByRole("link", { name: "Download", exact: true })).toBeInViewport();
      await expect(dialog.getByRole("button", { name: "Delete", exact: true })).toBeInViewport();
      if (process.env.E2E_CAPTURE_SCREENSHOTS && width === 1280) {
        await dialog.screenshot({ path: info.outputPath("landscape-attachment-preview.png"), animations: "disabled" });
      }
      await dialog.getByRole("button", { name: "Close", exact: true }).click();
      await expect(dialog).toHaveCount(0);
    }
  });

  for (const kind of ["item", "location"] as const) {
    for (const view of ["detail", "edit"] as const) {
      test(`renders provenance, generic and warranty images on the ${kind} ${view} page`, async ({ page, request }) => {
        const fixture = await createFixture(request);
        const id = kind === "item" ? fixture.itemId : fixture.locationId;
        const png = await readFile(fixtureFile("color-chart.png"));
        const files = [
          { name: "ownership.png", type: "provenance", mime: "image/png" },
          { name: "general.PNG", type: "attachment", mime: "application/octet-stream" },
          { name: "warranty.png", type: "warranty", mime: "image/png" },
        ];
        for (const file of files) await fixture.upload(id, file.name, file.type, png, file.mime);
        if (view === "detail") await fixture.upload(id, "gallery.png", "photo", png, "image/png");
        await setSessionCookies(page, fixture.session);
        await page.route(/\/api\/v1\/entities\/[^/?]+(?:\/detail-(?:context|edit))?(?:\?.*)?$/, async route => {
          if (route.request().method() !== "GET") return route.continue();
          const response = await route.fetch();
          if (!response.ok()) return route.fulfill({ response });
          const data = await response.json();
          for (const attachment of (data.item ?? data).attachments ?? []) {
            if (attachment.title === "general.PNG") attachment.mimeType = "application/octet-stream";
          }
          await route.fulfill({ response, json: data });
        });

        await page.goto(`/${kind}/${id}${view === "edit" ? "/edit" : "?tab=attachments"}`);
        for (const file of files) {
          const dialog = await openRow(page, file.name, "View image");
          const image = dialog.getByRole("img", { name: file.name });
          await expect(image).toBeVisible();
          await expect
            .poll(() => image.evaluate((element: HTMLImageElement) => [element.naturalWidth, element.naturalHeight]))
            .toEqual([96, 64]);
          await expect(dialog.getByRole("link", { name: "Download" })).toBeVisible();
          await dialog.getByRole("button", { name: "Close", exact: true }).click();
          await expect(dialog).toHaveCount(0);
          await expect(page.getByText(file.name, { exact: true })).toBeVisible();
        }
        if (view === "detail") {
          const gallery = page.getByRole("button", { name: "gallery.png", exact: true });
          await expect(gallery).toHaveCount(1);
          await gallery.click();
          const dialog = page.getByRole("dialog");
          await expect(dialog.getByRole("img", { name: "gallery.png" })).toBeVisible();
          await dialog.getByRole("button", { name: "Close", exact: true }).click();
        }
        const entity = await request.get(`/api/v1/entities/${id}`, { headers: fixture.headers });
        const saved = (await entity.json()).attachments as { title: string; type: string }[];
        for (const file of files)
          expect(saved.find(attachment => attachment.title === file.name)?.type).toBe(file.type);
      });
    }
  }
});

test.describe("renamed raster originals", () => {
  test.use({ serviceWorkers: "block" });

  test("decodes a renamed multipage TIFF after falling back to its thumbnail", async ({ page, request }) => {
    const fixture = await createFixture(request);
    const title = "renamed.jpg";
    const tiff = await readFile(fixtureFile("pages.tiff"));
    const png = await readFile(fixtureFile("color-chart.png"));
    const entries = await Promise.all(
      [fixture.itemId, fixture.locationId].map(async id => ({
        id,
        original: await fixture.upload(id, title, "manual", tiff, "image/tiff"),
        thumbnail: await fixture.upload(id, "fallback.png", "manual", png, "image/png"),
      }))
    );
    await setSessionCookies(page, fixture.session);
    await page.route(/\/api\/v1\/entities\/[^/?]+(?:\/detail-(?:context|edit))?(?:\?.*)?$/, async route => {
      if (route.request().method() !== "GET") return route.continue();
      const response = await route.fetch();
      if (!response.ok()) return route.fulfill({ response });
      const data = await response.json();
      for (const attachment of (data.item ?? data).attachments ?? []) {
        const entry = entries.find(({ original }) => original === attachment.id);
        if (entry) {
          Object.assign(attachment, {
            type: entry.id === fixture.locationId ? "photo" : "manual",
            mimeType: "image/jpeg",
            thumbnail: { id: entry.thumbnail },
          });
        }
      }
      await route.fulfill({ response, json: data });
    });

    // Simulate an unsupported native image codec even on platforms whose
    // WebKit can display TIFF. The inspector still fetches the real original.
    const originals = new Set(entries.map(({ original }) => original));
    await page.route("**/attachments/*", route => {
      const id = new URL(route.request().url()).pathname.split("/").at(-1);
      if (id && originals.has(id) && route.request().resourceType() === "image") {
        return route.fulfill({ status: 415, body: "" });
      }
      return route.continue();
    });

    const takeWorkers = await trackPreviewWorkers(page);
    const decoderRequests: string[] = [];
    page.on("request", request => {
      if (new URL(request.url()).pathname.includes("/attachment-decoders/")) decoderRequests.push(request.url());
    });
    for (const { id, original, thumbnail } of entries) {
      const gallery = id === fixture.locationId;
      decoderRequests.length = 0;
      await page.goto(`/${gallery ? "location" : "item"}/${id}?tab=attachments`);
      if (gallery) await page.getByRole("button", { name: title, exact: true }).click();
      else await openRow(page, title, "View image");
      const dialog = page.getByRole("dialog");
      const image = dialog.getByRole("img", { name: title });
      await expect(image).toHaveAttribute("src", new RegExp(`/attachments/${thumbnail}(?:\\?|$)`));
      await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBe(96);
      await expect(dialog.getByRole("link", { name: "Download" })).toHaveAttribute(
        "href",
        new RegExp(`/attachments/${original}(?:\\?|$)`)
      );
      const load = dialog.getByRole("button", { name: "Load preview" });
      await expect(load).toBeVisible();
      expect(decoderRequests).toEqual([]);
      expect(await takeWorkers()).toEqual([]);
      await load.click();
      await expect(dialog.locator("canvas")).toBeVisible();
      const loaded: string[] = [];
      await expect
        .poll(async () => {
          loaded.push(...(await takeWorkers()));
          return loaded;
        })
        .toEqual([expect.stringMatching(/\/tiff\./), expect.stringMatching(/\/photo-metadata\./)]);
      await expect(dialog.locator("img")).toHaveCount(0);
      await expect(dialog.getByText("1 / 2")).toBeVisible();
      await dialog.getByRole("button", { name: "Next" }).click();
      await expect(dialog.getByText("2 / 2")).toBeVisible();
    }
  });
});

test("renders real local worker content, blocks outbound HTML and hashes the original on HTTP", async ({
  page,
  request,
}) => {
  const fixture = await createFixture(request);
  const html = Buffer.from(
    '<h1>Local preview</h1><img src="https://preview-external.invalid/track"><form action="https://preview-external.invalid/form"><input></form><a href="https://preview-external.invalid/">Link text</a><script>document.body.remove()</script>'
  );
  const email = Buffer.from(
    "From: Example <test@example.test>\r\nTo: reader@example.test\r\nSubject: Preview message\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nLocal mail body"
  );
  await fixture.upload(fixture.itemId, "safe.html", "attachment", html, "text/html");
  await fixture.upload(fixture.locationId, "message.eml", "manual", email, "message/rfc822");
  await fixture.upload(
    fixture.itemId,
    "document.pdf",
    "manual",
    await readFile(fixtureFile("document.pdf")),
    "application/pdf"
  );
  await fixture.upload(fixture.itemId, "plain.txt", "manual", Buffer.from("Plain text remains visible"), "text/plain");
  await fixture.upload(fixture.itemId, "pages.tiff", "manual", await readFile(fixtureFile("pages.tiff")), "image/tiff");
  await fixture.upload(fixture.locationId, "clip.mp4", "video", await readFile(fixtureFile("clip.mp4")), "video/mp4");
  await setSessionCookies(page, fixture.session);
  const external: string[] = [];
  page.on("request", request => {
    if (request.url().includes("preview-external.invalid")) external.push(request.url());
  });
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  let dialog = await openRow(page, "safe.html", "View attachment");
  const frame = dialog.frameLocator("iframe[sandbox]");
  await expect(frame.getByRole("heading", { name: "Local preview" })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Load preview" })).toHaveCount(0);
  await expect(frame.locator("a")).not.toHaveAttribute("href", /./);
  await expect(frame.locator("img, form, script")).toHaveCount(0);
  expect(external).toEqual([]);
  await dialog.getByRole("button", { name: "File information" }).click();
  await dialog.getByRole("button", { name: "Compute SHA-256 for the whole file" }).click();
  await expect(dialog.getByText(createHash("sha256").update(html).digest("hex"))).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  dialog = await openRow(page, "plain.txt", "View text file");
  await expect(dialog.getByText("Plain text remains visible")).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  dialog = await openRow(page, "document.pdf", "View PDF");
  await expect(dialog.locator("canvas").first()).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  dialog = await openRow(page, "pages.tiff", "View image");
  await dialog.getByRole("button", { name: "Load preview" }).click();
  await expect(dialog.getByRole("img", { name: "pages.tiff" })).toBeVisible();
  await expect(dialog.getByText("1 / 2")).toBeVisible();
  await dialog.getByRole("button", { name: "Next" }).click();
  await expect(dialog.getByText("2 / 2")).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  await page.goto(`/location/${fixture.locationId}/edit`);
  dialog = await openRow(page, "message.eml", "View attachment");
  await expect(dialog.getByText("Local mail body")).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  dialog = await openRow(page, "clip.mp4", "View video");
  const video = dialog.locator("video");
  await expect(video).toBeVisible();
  if (await video.evaluate((element: HTMLVideoElement) => element.canPlayType("video/mp4"))) {
    await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.videoWidth)).toBe(64);
  }
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
});

test("announces attachment audio and preserves the original category", async ({ page, request }) => {
  const fixture = await createFixture(request);
  const audioFiles = [
    ["mp3", "audio/mpeg"],
    ["wav", "audio/wav"],
    ["flac", "audio/flac"],
    ["m4a", "audio/mp4"],
    ["ogg", "audio/ogg"],
  ];
  for (const [extension, mime] of audioFiles) {
    const name = `test-tone.${extension}`;
    await fixture.upload(fixture.itemId, name, "technical_reference", await readFile(fixtureFile(name)), mime!);
  }
  await setSessionCookies(page, fixture.session);
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  for (const [extension, mime] of audioFiles) {
    const dialog = await openRow(page, `test-tone.${extension}`, "View attachment");
    const audio = dialog.locator("audio");
    await expect(audio).toHaveAttribute("src", /^blob:/);
    if (await audio.evaluate((element: HTMLAudioElement, type) => element.canPlayType(type!), mime)) {
      await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.duration)).toBeGreaterThan(0);
    }
    if (extension === "wav") await expect(dialog.locator('svg[viewBox="0 0 128 32"]')).toBeVisible();
    await dialog.getByRole("button", { name: "Close", exact: true }).click();
  }
});

routedTest("cancels the active preview, then deletes only the confirmed attachment", async ({ page, request }) => {
  const fixture = await createFixture(request);
  const slow = await fixture.upload(
    fixture.itemId,
    "slow.json",
    "attachment",
    Buffer.from('{"slow":"stale result"}'),
    "application/json"
  );
  const keep = await fixture.upload(
    fixture.itemId,
    "keep.json",
    "attachment",
    Buffer.from('{"keep":"current result"}'),
    "application/json"
  );
  await setSessionCookies(page, fixture.session);
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  const slowURL = (url: URL) => url.pathname.endsWith(`/attachments/${slow}`);
  let fullReads = 0;
  page.on("request", request => {
    if (slowURL(new URL(request.url())) && request.method() === "GET" && !request.headers().range) fullReads++;
  });
  for (const pauseRange of [true, false]) {
    const pause = Promise.withResolvers<void>();
    const started = Promise.withResolvers<void>();
    await page.route(slowURL, async route => {
      if (route.request().method() === "GET" && Boolean(route.request().headers().range) === pauseRange) {
        started.resolve();
        await pause.promise;
      }
      await route.continue().catch(() => {});
    });
    try {
      const dialog = await openRow(page, "slow.json", "View attachment");
      await started.promise;
      if (!pauseRange) await expect(dialog.getByRole("status").filter({ hasText: "Loading preview" })).toBeVisible();
      await dialog.getByRole("button", { name: "Close", exact: true }).click();
      await expect(dialog).toBeHidden();
      expect(fullReads).toBe(pauseRange ? 0 : 1);
    } finally {
      pause.resolve();
      await page.unrouteAll({ behavior: "wait" });
    }
  }
  const dialog = await openRow(page, "keep.json", "View attachment");
  await expect(dialog.getByText(/current result/)).toBeVisible();
  await expect(dialog.getByText(/stale result/)).toHaveCount(0);
  expect(fullReads).toBe(1);
  await dialog.getByRole("button", { name: "Delete", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Delete", exact: true }).click();
  const deleted = page.waitForResponse(
    response =>
      response.request().method() === "DELETE" && new URL(response.url()).pathname.endsWith(`/attachments/${keep}`)
  );
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete attachment" }).click();
  expect((await deleted).status()).toBe(204);
  await expect(page.getByText("keep.json", { exact: true })).toHaveCount(0);
  await expect(page.getByText("slow.json", { exact: true })).toBeVisible();
});

test("decodes hard format fixtures with the production worker policy", async ({ baseURL, browserName }) => {
  test.skip(browserName !== "chromium", "The decoder gate uses the installed Chromium worker runtime");
  expect(baseURL).toBeDefined();
  const root = baseURL!.endsWith("/") ? baseURL! : baseURL! + "/";
  const { stdout } = await promisify(execFile)(process.execPath, [fileURLToPath(fixtureFile("run-gate.mjs")), root], {
    timeout: 35_000,
  });
  expect(stdout).toContain("PASS small.dng");
  expect(stdout).toContain("PASS circle-2018.dwg");
  expect(stdout).toContain("PASS basic_test_ppt_file.ppt");
});

test("keeps correctly oriented native AVIF and orients the worker fallback", async ({ page, request, browserName }) => {
  test.skip(browserName !== "chromium", "Checks native AVIF orientation and fallback");
  const fixture = await createFixture(request);
  const avif = await readFile(fixtureFile("oriented.avif"));
  await fixture.upload(fixture.itemId, "scan.avif", "photo", avif, "image/avif");
  await fixture.upload(fixture.itemId, "fallback.avif", "photo", avif, "image/avif");
  await fixture.upload(fixture.itemId, "stale.avif", "photo", avif, "image/avif");
  await setSessionCookies(page, fixture.session);
  let wasmRequests = 0;
  let failWorker = false;
  await page.route(/\/attachment-decoders\/avif\.[a-f\d]+\.wasm$/, async route => {
    wasmRequests++;
    if (failWorker) await route.fulfill({ status: 404, contentType: "text/plain", body: "Missing decoder" });
    else await route.continue();
  });
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  const photo = page.getByRole("button", { name: "scan.avif", exact: true });
  await photo.click();
  const dialog = page.getByRole("dialog");
  await expect
    .poll(() => dialog.locator("img").evaluate((image: HTMLImageElement) => [image.naturalWidth, image.naturalHeight]))
    .toEqual([64, 96]);
  const nativeTopLeft = await dialog.locator("img").evaluate((image: HTMLImageElement) => {
    const canvas = document.createElement("canvas");
    canvas.width = image.naturalWidth;
    canvas.height = image.naturalHeight;
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    return context.getImageData(0, 0, 1, 1).data[0]!;
  });
  expect(wasmRequests).toBe(0);
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  await page.getByRole("button", { name: "fallback.avif", exact: true }).click();
  await dialog.locator("img").dispatchEvent("error");
  await expect
    .poll(() => dialog.locator("canvas").evaluate((canvas: HTMLCanvasElement) => [canvas.width, canvas.height]))
    .toEqual([64, 96]);
  const fallbackTopLeft = await dialog
    .locator("canvas")
    .evaluate((canvas: HTMLCanvasElement) => canvas.getContext("2d")!.getImageData(0, 0, 1, 1).data[0]!);
  expect(Math.abs(nativeTopLeft - fallbackTopLeft)).toBeLessThan(12);
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  failWorker = true;
  await page.getByRole("button", { name: "stale.avif", exact: true }).click();
  await dialog.locator("img").dispatchEvent("error");
  await expect(dialog.getByText("The preview decoder could not load. Reload HomeBox and try again.")).toBeVisible();
});

test("preserves literal text and renders a long GPX track without an oversized waypoint", async ({ page, request }) => {
  const fixture = await createFixture(request);
  const literal = "MZ-80 notes <svg>this is plain text</svg>";
  await fixture.upload(fixture.itemId, "notes.txt", "manual", Buffer.from(literal), "text/plain");
  await fixture.upload(
    fixture.itemId,
    "two-hour-track.gpx",
    "attachment",
    gunzipSync(await readFile(fixtureFile("two-hour-track.gpx.gz"))),
    "application/gpx+xml"
  );
  await fixture.upload(
    fixture.itemId,
    "raspberry-pi.jpg",
    "manual",
    await readFile(fixtureFile("raspberry-pi.jpg")),
    "image/jpeg"
  );
  const longKml = `<kml><LineString><coordinates>${"-120,45,200 -120.0001,45.0001,201 ".repeat(5000)}-120,45,200</coordinates></LineString></kml>`;
  await fixture.upload(
    fixture.itemId,
    "over-limit.kml",
    "attachment",
    Buffer.from(longKml),
    "application/vnd.google-earth.kml+xml"
  );
  await setSessionCookies(page, fixture.session);
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  let dialog = await openRow(page, "notes.txt", "View text file");
  await expect(dialog.getByText(literal)).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  dialog = await openRow(page, "two-hour-track.gpx", "View attachment");
  const map = dialog.locator('svg[role="img"]');
  await expect(map.locator("polyline")).toBeVisible();
  await expect(map.locator("path")).toHaveAttribute("vector-effect", "non-scaling-stroke");
  await expect(map.locator("path")).toHaveAttribute("stroke-width", "6");
  await expect(dialog.getByText("This preview shows a subset of the file.")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  dialog = await openRow(page, "over-limit.kml", "View attachment");
  await expect(dialog.locator('svg[role="img"] polyline')).toBeVisible();
  await expect(dialog.getByText("This preview shows a subset of the file.")).toBeVisible();
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  dialog = await openRow(page, "raspberry-pi.jpg", "View image");
  await dialog.getByRole("button", { name: "Load preview" }).click();
  await expect(dialog.getByText("rpi_load_raw8", { exact: true })).toBeVisible();
  const developed = dialog.getByRole("img", { name: "raspberry-pi.jpg" });
  await expect(developed).toHaveCount(1);
  await expect
    .poll(() =>
      developed.evaluate((canvas: HTMLCanvasElement) => {
        const pixels = canvas.getContext("2d");
        return (
          canvas.width === 640 &&
          canvas.height === 480 &&
          pixels?.getImageData(0, 0, 1, 1).data[0] !== pixels?.getImageData(639, 479, 1, 1).data[0]
        );
      })
    )
    .toBe(true);
});

test("loads only the preview assets needed for the active attachment", async ({ page, request, browserName }) => {
  test.skip(browserName !== "chromium", "Checks the production Workbox and Chromium worker requests");
  const fixture = await createFixture(request);
  const inputs = [
    ["simple.txt", "text/plain", Buffer.from("Lightweight text")],
    ["firmware.bin", "application/octet-stream", Buffer.from([0x0e, 0x1c, 0x37])],
    ["data.json", "application/json", Buffer.from('{"isolated":true}')],
    ["notes.md", "text/markdown", Buffer.from("# Deferred markup")],
    [
      "spreadsheet.xlsx",
      "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      await readFile(fixtureFile("cells.xlsx")),
    ],
    ["manual.pdf", "application/pdf", await readFile(fixtureFile("document.pdf"))],
    ["part.obj", "model/obj", await readFile(fixtureFile("triangle.obj"))],
    ["sensor.dng", "image/x-adobe-dng", await readFile(fixtureFile("small.dng"))],
  ] as const;
  for (const [name, mime, data] of inputs) await fixture.upload(fixture.itemId, name, "manual", data, mime);
  await fixture.upload(fixture.locationId, "location.pdf", "manual", inputs[5][2], "application/pdf");
  await setSessionCookies(page, fixture.session);

  const assets: string[] = [];
  page.context().on("request", request => {
    const path = new URL(request.url()).pathname;
    if (/\/attachment-decoders\/|\/_nuxt\/(?:.*\/)?preview-|\/pdfjs\//.test(path)) {
      assets.push(path.split("/").at(-1)!);
    }
  });
  await page.goto(`/location/${fixture.locationId}?tab=attachments`);
  await expect(page.getByText("location.pdf", { exact: true })).toBeVisible();
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  expect(assets).toEqual([]);
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  await expect(page.getByText("simple.txt", { exact: true })).toBeVisible();
  expect(assets).toEqual([]);

  async function close(dialog: ReturnType<Page["getByRole"]>) {
    await dialog.getByRole("button", { name: "Close", exact: true }).click();
  }
  let dialog = await openRow(page, "simple.txt", "View text file");
  await expect(dialog.getByText("Lightweight text")).toBeVisible();
  expect(assets.every(name => name.startsWith("preview-TextViewer-"))).toBe(true);
  await close(dialog);

  assets.length = 0;
  dialog = await openRow(page, "firmware.bin", "View attachment");
  await expect(dialog.getByText("BINARY", { exact: true })).toBeVisible();
  expect(assets).toEqual([]);
  await close(dialog);

  async function preview(name: string) {
    assets.length = 0;
    return openRow(page, name, "View attachment");
  }
  function workers() {
    return assets.filter(name => !name.startsWith("preview-") && name !== "manifest.json");
  }
  dialog = await preview("data.json");
  await expect(dialog.getByText(/"isolated": true/)).toBeVisible();
  expect(workers()).toEqual([expect.stringMatching(/^core\./)]);
  expect(assets).not.toContainEqual(expect.stringMatching(/^preview-(?:AttachmentMarkup|AttachmentMesh|Pdf)/));
  await close(dialog);

  dialog = await preview("notes.md");
  await expect(dialog.frameLocator("iframe[sandbox]").getByRole("heading", { name: "Deferred markup" })).toBeVisible();
  expect(workers()).toEqual([expect.stringMatching(/^markdown\./)]);
  expect(assets).toContainEqual(expect.stringMatching(/^preview-AttachmentMarkup-/));
  await close(dialog);

  dialog = await preview("spreadsheet.xlsx");
  await expect(dialog.getByText("Fixture cell", { exact: true })).toBeVisible();
  expect(workers()).toEqual([expect.stringMatching(/^sheet\./)]);
  await close(dialog);

  assets.length = 0;
  dialog = await openRow(page, "manual.pdf", "View PDF");
  await expect(dialog.locator("canvas").first()).toBeVisible();
  expect(assets).toContainEqual(expect.stringMatching(/^preview-pdf\.worker/));
  expect(assets).not.toContainEqual(expect.stringMatching(/^(?:obj\.|sheet\.|preview-AttachmentMesh-)/));
  await close(dialog);

  dialog = await preview("part.obj");
  await expect.poll(() => workers()).toEqual([expect.stringMatching(/^obj\./)]);
  await expect.poll(() => assets).toContainEqual(expect.stringMatching(/^preview-AttachmentMesh-/));
  await close(dialog);

  assets.length = 0;
  dialog = await openRow(page, "sensor.dng", "View image");
  await dialog.getByRole("button", { name: "Load preview" }).click();
  await expect(dialog.locator("canvas")).toBeVisible();
  await expect.poll(() => workers()).toHaveLength(3);
  expect(workers()).toContainEqual(expect.stringMatching(/^photo-metadata\.[a-f0-9]+\.js$/));
  expect(workers()).toContainEqual(expect.stringMatching(/^libraw-512\.[a-f0-9]+\.js$/));
  expect(workers()).toContainEqual(expect.stringMatching(/^libraw-512\.[a-f0-9]+\.wasm$/));
  await close(dialog);
});

test("keeps unsaved edits and dialog controls when a preview chunk fails", async ({ page, request, browserName }) => {
  test.skip(browserName !== "chromium", "Simulates missing production viewer chunks");
  test.setTimeout(60_000);
  const fixture = await createFixture(request);
  const files = [
    ["notes.txt", "text/plain", Buffer.from("notes"), "View text file", "TextViewer"],
    ["manual.pdf", "application/pdf", await readFile(fixtureFile("document.pdf")), "View PDF", "PdfViewer"],
    ["values.json", "application/json", Buffer.from('{"test":true}'), "View attachment", "DecodedAttachment"],
    ["notes.md", "text/markdown", Buffer.from("# Notes"), "View attachment", "AttachmentMarkup"],
    ["part.obj", "model/obj", await readFile(fixtureFile("triangle.obj")), "View attachment", "AttachmentMesh"],
  ] as const;
  for (const [name, mime, data] of files) await fixture.upload(fixture.itemId, name, "manual", data, mime);

  for (const [name, , , action, chunk] of files) {
    await page.route(new RegExp(`/preview-${chunk}-[^/]+\\.js$`), route =>
      chunk === "PdfViewer"
        ? route.fulfill({ contentType: "text/html", body: "<!doctype html><title>HomeBox</title>" })
        : route.abort()
    );
    await setSessionCookies(page, fixture.session);
    await page.goto(`/item/${fixture.itemId}/edit`);
    const input = page.getByRole("textbox", { name: /^Name\b/ });
    await input.fill("Unsaved attachment edit");
    const dialog = await openRow(page, name, action);
    await expect(dialog.getByRole("status").filter({ hasText: "Reload HomeBox" })).toBeVisible();
    await expect(dialog.getByRole("link", { name: "Download" })).toBeVisible();
    await dialog.getByRole("button", { name: "File information" }).click();
    await expect(dialog.getByText("SHA-256", { exact: false }).first()).toBeVisible();
    await dialog.getByRole("button", { name: "Close", exact: true }).click();
    await expect(input).toHaveValue("Unsaved attachment edit");
    await input.fill("Preview test item");
    await page.unroute(new RegExp(`/preview-${chunk}-[^/]+\\.js$`));
  }
});

routedTest("reports an unavailable automatic preview after attachment reads fail", async ({ page, request }) => {
  const fixture = await createFixture(request);
  const id = await fixture.upload(
    fixture.itemId,
    "unavailable.json",
    "manual",
    Buffer.from('{"preview":true}'),
    "application/json"
  );
  await setSessionCookies(page, fixture.session);
  const ranges: (string | undefined)[] = [];
  await page.route(
    url => url.pathname.endsWith(`/attachments/${id}`),
    route => {
      ranges.push(route.request().headers().range);
      return route.fulfill({ status: 503 });
    }
  );
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  const dialog = await openRow(page, "unavailable.json", "View attachment");
  await expect(dialog.getByRole("status")).toContainText("This preview is unavailable.");
  expect(ranges).toEqual([expect.stringMatching(/^bytes=0-/), undefined]);
});

test("makes compound previews reachable behind mismatched PDF and text hints", async ({ page, request }) => {
  const fixture = await createFixture(request);
  const word = await readFile(fixtureFile("simple-list.doc"));
  await fixture.upload(fixture.itemId, "renamed.pdf", "manual", word, "application/pdf");
  await fixture.upload(fixture.itemId, "renamed.txt", "manual", word, "text/plain");
  await fixture.upload(fixture.itemId, "renamed.bin", "manual", word, "application/octet-stream");
  await fixture.upload(
    fixture.itemId,
    "sheet.pdf",
    "manual",
    await readFile(fixtureFile("Simple.xls")),
    "application/pdf"
  );
  await setSessionCookies(page, fixture.session);
  const takeWorkers = await trackPreviewWorkers(page);
  const assets: string[] = [];
  page.context().on("request", request => {
    const path = new URL(request.url()).pathname;
    if (path.includes("/attachment-decoders/") || /preview-(?:PdfViewer|TextViewer)/.test(path)) assets.push(path);
  });
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  for (const [name, label, content, worker] of [
    ["renamed.pdf", "View PDF", "First item", "office-legacy."],
    ["renamed.txt", "View text file", "First item", "office-legacy."],
    ["renamed.bin", "View attachment", "First item", "office-legacy."],
    ["sheet.pdf", "View PDF", "replaceMe", "sheet."],
  ] as const) {
    assets.length = 0;
    const dialog = await openRow(page, name, label);
    if (label !== "View attachment") {
      const button = dialog.getByRole("button", { name: "Load preview" });
      await expect(button).toBeVisible();
      expect(assets).toEqual([]);
      expect(await takeWorkers()).toEqual([]);
      await button.click();
    }
    await expect(dialog.getByText(content, { exact: false })).toBeVisible();
    expect(await takeWorkers()).toContainEqual(expect.stringContaining(worker));
    expect(assets).not.toContainEqual(expect.stringMatching(/preview-(?:PdfViewer|TextViewer)/));
    await dialog.getByRole("button", { name: "Close", exact: true }).click();
  }
});

test("routes OpenDocument archives by container when filenames suggest PDF or text", async ({ page, request }) => {
  test.setTimeout(60_000);
  const fixture = await createFixture(request);
  const documents = [
    ["office.odt", "Fixture paragraph", "office"],
    ["cells.ods", "Fixture cell", "sheet"],
    ["office.odp", "Page body", "office"],
  ] as const;
  for (const [filename] of documents) {
    const data = await readFile(fixtureFile(filename));
    for (const [suffix, mime] of [
      [".pdf", "application/pdf"],
      [".txt", "text/plain"],
      ["", "application/octet-stream"],
    ])
      await fixture.upload(fixture.itemId, filename + suffix, "manual", data, mime!);
  }
  await setSessionCookies(page, fixture.session);
  const takeWorkers = await trackPreviewWorkers(page);
  const assets: string[] = [];
  page.context().on("request", request => {
    const path = new URL(request.url()).pathname;
    if (path.includes("/attachment-decoders/") || /preview-(?:PdfViewer|TextViewer)/.test(path)) assets.push(path);
  });
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  for (const [filename, content, worker] of documents) {
    for (const [suffix, label] of [
      [".pdf", "View PDF"],
      [".txt", "View text file"],
      ["", "View attachment"],
    ] as const) {
      assets.length = 0;
      const dialog = await openRow(page, filename + suffix, label);
      if (label !== "View attachment") {
        const button = dialog.getByRole("button", { name: "Load preview" });
        await expect(button).toBeVisible();
        expect(assets).toEqual([]);
        expect(await takeWorkers()).toEqual([]);
        await button.click();
      }
      if (filename.endsWith(".odt")) {
        await expect(dialog.frameLocator("iframe").getByText(content)).toBeVisible();
      } else {
        await expect(dialog.getByText(content, { exact: true })).toBeVisible();
      }
      const workers = await takeWorkers();
      expect(workers).toContainEqual(expect.stringContaining(`/${worker}.`));
      expect(workers.some(path => /\/zip\./.test(path))).toBe(Boolean(suffix));
      expect(assets).not.toContainEqual(expect.stringMatching(/preview-(?:PdfViewer|TextViewer)/));
      await dialog.getByRole("button", { name: "Close", exact: true }).click();
    }
  }
});

test("organizes a driver archive without changing the original bytes", async ({ page, request }) => {
  const fixture = await createFixture(request);
  const driver = await readFile(fixtureFile("listing.zip"));
  const filename = "Install_Win11_10075.zip";
  const title = "Network driver for Windows 11";
  const root = `/api/v1/entities/${fixture.itemId}/attachments`;
  const metadata = {
    version: "01.02b",
    date: "2026-12-04",
    dateKind: "released",
    description: "Vendor network adapter driver",
    metadata: { vendor: "Example", sourceUrl: "https://example.org/drivers" },
    targets: [
      { platform: "pc", os: "windows", osVersion: "11", architecture: "x64" },
      { platform: "pc", os: "windows", osVersion: "11", architecture: "arm64" },
    ],
  };
  const upload = () =>
    request.post(root, {
      headers: fixture.headers,
      multipart: {
        type: "driver",
        title,
        name: "legacy-name.dat",
        filename,
        deduplicate: "true",
        details: JSON.stringify(metadata),
        file: { name: "unstable-part.tmp", buffer: driver, mimeType: "application/zip" },
      },
    });
  const first = await upload();
  expect(first.status(), await first.text()).toBe(201);
  const outcome = await first.json();
  const id: string = outcome.attachmentId;
  expect(outcome).toMatchObject({ deduplicated: false, sha256: createHash("sha256").update(driver).digest("hex") });
  const duplicate = await upload();
  expect(duplicate.status(), await duplicate.text()).toBe(200);
  expect(await duplicate.json()).toMatchObject({ attachmentId: id, deduplicated: true });

  const detail = await request.get(`${root}/${id}/metadata`, { headers: fixture.headers });
  const original = await detail.json();
  expect(original).toMatchObject({ filename, title, type: "driver", version: "01.02b", size: driver.length });
  expect(original.targets).toHaveLength(2);
  const searchable = await request.get("/api/v1/attachments/search?category=driver&os=windows&architecture=aarch64", {
    headers: fixture.headers,
  });
  expect((await searchable.json()).items.map((item: { id: string }) => item.id)).toContain(id);
  const noMatch = await request.get("/api/v1/attachments/search?category=driver&os=linux&architecture=arm64", {
    headers: fixture.headers,
  });
  expect((await noMatch.json()).items).toEqual([]);

  const invalidLink = await request.post(`${root}/external`, {
    headers: fixture.headers,
    data: { source_type: "link", external_id: "https://example.org", title: "Invalid", attachment_type: "thumbnail" },
  });
  expect(invalidLink.status()).toBe(422);
  const entitySearch = await request.get("/api/v1/entities?attachmentCategory=driver&attachmentArchitecture=arm64", {
    headers: fixture.headers,
  });
  expect(entitySearch.ok(), await entitySearch.text()).toBeTruthy();
  expect(JSON.stringify(await entitySearch.json())).toContain(id);

  const reference = await request.patch(`${root}/${id}/metadata`, {
    headers: fixture.headers,
    data: { expectedRevision: original.revision, type: "technical_reference" },
  });
  expect(reference.ok(), await reference.text()).toBeTruthy();
  const reclassified = await reference.json();
  const back = await request.patch(`${root}/${id}/metadata`, {
    headers: fixture.headers,
    data: { expectedRevision: reclassified.revision, type: "driver" },
  });
  expect(back.ok(), await back.text()).toBeTruthy();
  const restoredCategory = await back.json();
  const rename = await request.patch(`${root}/${id}/metadata`, {
    headers: fixture.headers,
    data: { expectedRevision: restoredCategory.revision, title: "Renamed adapter package" },
  });
  expect(rename.ok(), await rename.text()).toBeTruthy();
  const downloaded = await request.get(`${root}/${id}`, { headers: fixture.headers });
  expect(downloaded.ok(), await downloaded.text()).toBeTruthy();
  expect(downloaded.headers()["content-disposition"]).toMatch(new RegExp(`^attachment;.*${filename}`));
  expect(await downloaded.body()).toEqual(driver);

  await setSessionCookies(page, fixture.session);
  await page.goto(`/item/${fixture.itemId}?tab=attachments`);
  await expect(page.getByText("Drivers", { exact: true })).toBeVisible();
  await expect(page.getByText(filename, { exact: true })).toBeVisible();
  const dialog = await openRow(page, "Renamed adapter package", "View attachment");
  await expect(dialog.getByText("first.txt", { exact: false }).first()).toBeVisible();

  const other = await createFixture(request);
  const inaccessible = await request.get(`${root}/${id}/metadata`, { headers: other.headers });
  expect(inaccessible.status()).toBe(404);
});

test.describe("in a known time zone", () => {
  test.use({ timezoneId: "America/Chicago" });

  test("shows embedded metadata and file sizes in the attachment list", async ({ page, request }, testInfo) => {
    const fixture = await createFixture(request);
    const pdf = await readFile(fixtureFile("document-xmp.pdf"));
    const deb = await readFile(fixtureFile("fixture-xz.deb"));
    const upload = await fixture.upload(
      fixture.itemId,
      "fixture-xz.deb",
      "driver",
      deb,
      "application/vnd.debian.binary-package"
    );
    await fixture.upload(fixture.itemId, "document.pdf", "manual", pdf, "application/pdf");
    const metadataUrl = `/api/v1/entities/${fixture.itemId}/attachments/${upload}/metadata`;
    const current = await request.get(metadataUrl, { headers: fixture.headers });
    expect(current.ok(), await current.text()).toBeTruthy();
    const { revision } = await current.json();
    const renamed = await request.patch(metadataUrl, {
      headers: fixture.headers,
      data: { expectedRevision: revision, title: "Linux network adapter driver" },
    });
    expect(renamed.ok(), await renamed.text()).toBeTruthy();
    await setSessionCookies(page, fixture.session);
    await page.goto(`/item/${fixture.itemId}?tab=attachments`);
    const row = page.locator(`#attachment-${upload}`);
    await expect(row).toContainText(`${deb.length} B`);
    await expect(row).toContainText("fixture-xz.deb");
    await row.screenshot({ path: testInfo.outputPath("attachment-file-size.png"), animations: "disabled" });

    await row.getByRole("button", { name: "View attachment", exact: true }).click();
    let dialog = page.getByRole("dialog");
    await expect(dialog.getByText("homebox-metadata-fixture", { exact: true })).toBeVisible();
    await expect(dialog.getByText("2.3-1", { exact: true })).toBeVisible();
    await dialog.screenshot({ path: testInfo.outputPath("deb-embedded-metadata.png"), animations: "disabled" });
    await dialog.getByRole("button", { name: "Close", exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(row).toContainText(`${deb.length} B`);
    await row.screenshot({ path: testInfo.outputPath("attachment-file-size-mobile.png"), animations: "disabled" });

    dialog = await openRow(page, "document.pdf", "View PDF");
    await dialog.getByText("Embedded metadata", { exact: true }).click();
    await expect(
      dialog.getByText("Fixture XMP first author, Fixture XMP second author", { exact: true })
    ).toBeVisible();
    // Written in the file as 2025-01-02T03:04:05Z.
    await expect(dialog.getByText("Jan 1, 2025, 9:04 PM", { exact: true }).first()).toBeVisible();
    await expect(dialog.getByText(/2025-01-02T/)).toHaveCount(0);
  });
});
