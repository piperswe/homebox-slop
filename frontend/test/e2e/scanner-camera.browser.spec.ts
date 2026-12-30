import type { Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { renderBarcode, type RasterBarcode } from "./barcode";
import { expectCameraFrame, expectPlayingCamera } from "./camera-preview";

const PERMISSION_DENIED = "This page may not use the camera. Allow it in the settings of your browser, then try again.";
const UNSUPPORTED = "The camera only works over a secure (HTTPS) connection, in a browser that supports it.";
const NO_SOURCES = "No camera was found. Connect one, or use a device that has one.";
const LAST_USED_DEVICE_ID_KEY = "homebox:lastUsedDeviceId";
const PREFERENCES_KEY = "homebox/preferences/location";

const CAMERAS = {
  frontId: "camera-front",
  backId: "camera-back",
  frontLabel: "Front Camera",
  backLabel: "Back Camera",
};

type CameraMode = "allow" | "deny" | "no-devices" | "missing-media";

type CameraAcquisition = { deviceId: string | null; liveBefore: number };

type CameraStub = {
  installed: string;
  installError: string;
  mode: CameraMode;
  busyRejections: number;
  maxLiveStreams: number;
  acquisitions: CameraAcquisition[];
  setMode: (mode: CameraMode) => void;
  setBarcode: (barcode: RasterBarcode, offsetX?: number) => boolean;
  clearBarcode: () => void;
  hideMediaDevices: () => void;
  liveStreamCount: () => number;
  liveTrackCount: () => number;
  retainedCanvases: () => number;
  frameDiagnostics: () => unknown;
};

declare global {
  interface Window {
    __hbCameraStub?: CameraStub;
  }
}

type StubState = {
  liveStreams: number;
  liveTracks: number;
  retainedCanvases: number;
  busyRejections: number;
  maxLiveStreams: number;
  acquisitions: CameraAcquisition[];
};

// Page-init stub. A canvas captureStream stands in for the camera, and a second
// getUserMedia is rejected while any earlier track is still live.
function installCameraStub(config: typeof CAMERAS) {
  const outputs: Array<{ ctx: CanvasRenderingContext2D; stream: MediaStream }> = [];
  let hidden = false;
  let mode: CameraMode = "allow";
  let sprite: HTMLCanvasElement | null = null;
  let spriteOffsetX = 0;
  let redMarker = false;
  let maxLiveStreams = 0;
  let busyRejections = 0;
  let loopStarted = false;
  const acquisitions: CameraAcquisition[] = [];
  let installed = "failed";
  let installError = "";

  function paint(ctx: CanvasRenderingContext2D) {
    const width = ctx.canvas.width;
    const height = ctx.canvas.height;
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, width, height);
    if (sprite) {
      const maxW = width - 80;
      const maxH = height - 80;
      const ratio = Math.min(maxW / sprite.width, maxH / sprite.height);
      const scale = ratio >= 1 ? Math.floor(ratio) : ratio;
      const drawW = Math.round(sprite.width * scale);
      const drawH = Math.round(sprite.height * scale);
      const ox = Math.floor((width - drawW) / 2) + spriteOffsetX;
      const oy = Math.floor((height - drawH) / 2);
      ctx.imageSmoothingEnabled = false;
      ctx.drawImage(sprite, ox, oy, drawW, drawH);
      ctx.fillStyle = redMarker ? "#ff0000" : "#0000ff";
      ctx.fillRect(2, 2, 12, 12);
      ctx.fillStyle = Math.floor(performance.now() / 80) % 2 === 0 ? "#000000" : "#ffffff";
      ctx.fillRect(0, 0, 1, 1);
      return;
    }
    ctx.fillStyle = Math.floor(performance.now() / 80) % 2 === 0 ? "#f3f3f3" : "#ffffff";
    ctx.fillRect(0, 0, width, height);
  }

  // Explicit stop() does not dispatch an ended event. Reclaim its canvas
  // on the next paint and before a replacement acquisition, so WebKit never
  // has to keep old canvas-capture sources alive across permission probes.
  function releaseStoppedOutputs() {
    for (let i = outputs.length - 1; i >= 0; i--) {
      const output = outputs[i]!;
      if (output.stream.getTracks().some(track => track.readyState === "live")) continue;
      output.ctx.canvas.remove();
      outputs.splice(i, 1);
    }
  }

  function paintLive() {
    releaseStoppedOutputs();
    for (const output of outputs) {
      const track = output.stream.getVideoTracks()[0] as (MediaStreamTrack & { requestFrame?: () => void }) | undefined;
      if (track?.readyState !== "live") continue;
      paint(output.ctx);
      track.requestFrame?.();
    }
  }

  function tick() {
    paintLive();
    requestAnimationFrame(tick);
  }

  function startLoop() {
    if (loopStarted) return;
    loopStarted = true;
    requestAnimationFrame(tick);
    setInterval(paintLive, 50);
  }

  function mountCanvas(): HTMLCanvasElement {
    const canvas = document.createElement("canvas");
    canvas.width = 640;
    canvas.height = 480;
    canvas.setAttribute("aria-hidden", "true");
    canvas.setAttribute("data-hb-camera-source", "");
    canvas.style.cssText =
      "position:fixed;top:0;left:0;width:640px;height:480px;opacity:0.01;pointer-events:none;z-index:-1;";
    (document.body || document.documentElement).appendChild(canvas);
    return canvas;
  }

  function createStream(): MediaStream {
    releaseStoppedOutputs();
    const canvas = mountCanvas();
    const ctx = canvas.getContext("2d", { alpha: false });
    if (!ctx) throw new Error("canvas 2d context unavailable");
    paint(ctx);
    const stream = canvas.captureStream(30);
    const track = stream.getVideoTracks()[0] as (MediaStreamTrack & { requestFrame?: () => void }) | undefined;
    track?.requestFrame?.();
    outputs.push({ ctx, stream });
    return stream;
  }

  // Real cameras are not instantaneous. Yield until the scanner dialog has
  // mounted its video so ZXing attaches the decode stream to that element.
  // A probe that runs before any dialog (the old header path) gives up quickly.
  async function waitForDialogVideo() {
    const started = performance.now();
    while (performance.now() - started < 1000) {
      if (document.querySelector("[role='dialog'] video")) return;
      // A probe that starts before any dialog (the old header path) must not wait forever.
      if (!document.querySelector("[role='dialog']") && performance.now() - started > 400) return;
      await new Promise(resolve => requestAnimationFrame(resolve));
    }
  }

  function liveStreamCount() {
    return outputs.filter(output => output.stream.getTracks().some(track => track.readyState === "live")).length;
  }

  function liveTrackCount() {
    return outputs.reduce(
      (total, output) => total + output.stream.getTracks().filter(track => track.readyState === "live").length,
      0
    );
  }

  function noteLive() {
    const live = liveStreamCount();
    if (live > maxLiveStreams) maxLiveStreams = live;
    return live;
  }

  function deviceIdFrom(constraints: MediaStreamConstraints | undefined) {
    const video = constraints?.video;
    if (!video || video === true) return null;
    const deviceId = video.deviceId;
    if (typeof deviceId === "string") return deviceId;
    if (deviceId && typeof deviceId === "object" && "exact" in deviceId && typeof deviceId.exact === "string") {
      return deviceId.exact;
    }
    return null;
  }

  function videoDevice(deviceId: string, label: string) {
    return {
      deviceId,
      groupId: `${deviceId}-group`,
      kind: "videoinput" as const,
      label,
      toJSON() {
        return { deviceId: this.deviceId, groupId: this.groupId, kind: this.kind, label: this.label };
      },
    };
  }

  async function getUserMedia(constraints?: MediaStreamConstraints): Promise<MediaStream> {
    if (mode === "deny") throw new DOMException("Permission denied", "NotAllowedError");
    startLoop();
    await waitForDialogVideo();
    const liveBefore = noteLive();
    if (liveBefore > 0) {
      busyRejections += 1;
      throw new DOMException("Could not start video source", "NotReadableError");
    }
    const stream = createStream();
    acquisitions.push({ deviceId: deviceIdFrom(constraints), liveBefore });
    noteLive();
    return stream;
  }

  async function enumerateDevices() {
    if (mode === "no-devices") {
      return [
        {
          deviceId: "microphone",
          groupId: "microphone-group",
          kind: "audioinput" as const,
          label: "Microphone",
          toJSON() {
            return { deviceId: this.deviceId, groupId: this.groupId, kind: this.kind, label: this.label };
          },
        },
      ];
    }
    return [videoDevice(config.frontId, config.frontLabel), videoDevice(config.backId, config.backLabel)];
  }

  const fake = {
    getUserMedia,
    enumerateDevices,
    getSupportedConstraints: () => ({ deviceId: true, facingMode: true, width: true, height: true }),
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    dispatchEvent: () => true,
    ondevicechange: null,
  };

  try {
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      enumerable: true,
      get() {
        return hidden ? undefined : fake;
      },
    });
    installed = "instance";
  } catch (error) {
    installError = String(error);
    const media = navigator.mediaDevices;
    if (media) {
      media.getUserMedia = getUserMedia;
      media.enumerateDevices = enumerateDevices;
      installed = "patch";
    }
  }

  window.__hbCameraStub = {
    installed,
    installError,
    get mode() {
      return mode;
    },
    set mode(next: CameraMode) {
      mode = next;
    },
    get busyRejections() {
      return busyRejections;
    },
    get maxLiveStreams() {
      return maxLiveStreams;
    },
    get acquisitions() {
      return acquisitions;
    },
    setMode(next) {
      mode = next;
    },
    setBarcode(b, offsetX = 0) {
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
      spriteOffsetX = offsetX;
      redMarker = !redMarker;
      // Publish a new synthetic camera frame as a native track transition.
      // Linux WebKit can leave its captured video on the initial canvas frame
      // despite subsequent source paints. Reset the fixture's existing track
      // for one animation frame; the app still has to receive and decode the
      // new real video pixels, and cleanup still stops that very same track.
      for (const output of outputs) {
        for (const track of output.stream.getVideoTracks()) {
          if (track.readyState !== "live") continue;
          track.enabled = false;
          requestAnimationFrame(() => {
            if (track.readyState === "live") track.enabled = true;
          });
        }
      }
      paintLive();
      return redMarker;
    },
    clearBarcode() {
      sprite = null;
    },
    hideMediaDevices() {
      hidden = true;
      if (installed === "patch") {
        Object.defineProperty(navigator, "mediaDevices", {
          configurable: true,
          get() {
            return undefined;
          },
        });
      }
    },
    liveStreamCount,
    liveTrackCount,
    retainedCanvases: () => outputs.length,
    frameDiagnostics() {
      return {
        expectedMarker: sprite ? (redMarker ? "red" : "blue") : "none",
        retainedCanvases: outputs.length,
        sources: outputs.map(({ ctx, stream }) => ({
          marker: Array.from(ctx.getImageData(5, 5, 1, 1).data),
          canvasConnected: ctx.canvas.isConnected,
          tracks: stream.getVideoTracks().map(track => ({
            readyState: track.readyState,
            muted: track.muted,
            enabled: track.enabled,
          })),
        })),
      };
    },
  };

  startLoop();
}

async function login(page: Page) {
  // Log in through the API and write the session straight into the cookie jar. Driving
  // the login form doesn't work on webkit: the backend sets its auth cookies with
  // Domain=localhost, and WebKit rejects a Domain attribute on a single-label host
  // (https://bugs.webkit.org/show_bug.cgi?id=160368), so the app bounces back to the
  // login page. addCookies bypasses Set-Cookie parsing. The login form itself is
  // covered by login.browser.spec.ts.
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  const { token, attachmentToken } = await response.json();
  const origin = new URL(test.info().project.use.baseURL ?? "http://localhost:3000").origin;
  const cookie = (name: string, value: string, httpOnly: boolean) => ({
    name,
    value,
    url: origin,
    httpOnly,
    sameSite: "Lax" as const,
  });
  await page
    .context()
    .addCookies([
      cookie("hb.auth.token", String(token).replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true", false),
      cookie("hb.auth.attachment_token", attachmentToken, false),
    ]);
  await page.goto("/home");
  await expect(page).toHaveURL("/home");

  // WebKit re-renders the layout while the post-login home page loads, which
  // detaches the header buttons. Let it settle before the tests click them.
  await page.waitForLoadState("networkidle");
  await expect(page.getByRole("heading", { name: "Quick statistics" })).toBeVisible();
  return { Authorization: `Bearer ${String(token).replace(/^Bearer /, "")}` };
}

function scannerDialog(page: Page) {
  return page.getByRole("dialog").filter({ has: page.getByRole("heading", { name: "Scanner", exact: true }) });
}

async function stubState(page: Page): Promise<StubState> {
  return page.evaluate(() => {
    const stub = window.__hbCameraStub;
    if (!stub) throw new Error("camera stub missing");
    return {
      liveStreams: stub.liveStreamCount(),
      liveTracks: stub.liveTrackCount(),
      retainedCanvases: stub.retainedCanvases(),
      busyRejections: stub.busyRejections,
      maxLiveStreams: stub.maxLiveStreams,
      acquisitions: stub.acquisitions.map(item => ({ deviceId: item.deviceId, liveBefore: item.liveBefore })),
    };
  });
}

async function openScannerButton(page: Page) {
  // Re-resolve and retry if the header re-renders under the click, and never
  // click again once the dialog is open.
  await expect(async () => {
    if (!(await scannerDialog(page).isVisible())) {
      await page.getByRole("button", { name: "Scanner", exact: true }).click({ timeout: 5_000 });
    }
    await expect(scannerDialog(page)).toBeVisible({ timeout: 5_000 });
  }).toPass({ timeout: 30_000 });
}

async function closeScanner(page: Page) {
  await scannerDialog(page).getByRole("button", { name: "Close", exact: true }).click();
  await expect(scannerDialog(page)).toBeHidden();
}

async function expectSingleLivePreview(page: Page) {
  const video = scannerDialog(page).locator("video");
  await expect
    .poll(
      async () => {
        const attached = (await video.count()) > 0;
        const playing = attached
          ? await video.evaluate((el: HTMLVideoElement) => {
              return (
                el.srcObject instanceof MediaStream &&
                el.readyState >= 2 &&
                !el.paused &&
                !el.ended &&
                el.videoWidth > 0 &&
                el.currentTime > 0
              );
            })
          : false;
        const errorVisible = await scannerDialog(page).getByRole("alert").isVisible();
        const state = await stubState(page);
        return {
          playing,
          errorVisible,
          liveStreams: state.liveStreams,
          busyRejections: state.busyRejections,
          maxLiveStreams: state.maxLiveStreams,
        };
      },
      { timeout: 15_000 }
    )
    .toEqual({
      playing: true,
      errorVisible: false,
      liveStreams: 1,
      busyRejections: 0,
      maxLiveStreams: 1,
    });
}

async function expectMessage(page: Page, message: string) {
  await expect(scannerDialog(page).getByRole("alert")).toContainText(message);
  await expect(page.getByText(message)).toHaveCount(1);
  await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
}

test.describe("scanner camera", () => {
  test.describe.configure({ timeout: 120_000 });
  test.use({ viewport: { width: 1280, height: 800 } });

  let authHeaders: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(installCameraStub, CAMERAS);
    authHeaders = await login(page);
    const installed = await page.evaluate(() => window.__hbCameraStub?.installed ?? "missing");
    expect(installed, "mediaDevices stub did not install").not.toBe("failed");
  });

  test("header scan plays one stream, releases it, and reopens cleanly", async ({ page }) => {
    await openScannerButton(page);
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.backLabel);
    await expectSingleLivePreview(page);

    const opened = await stubState(page);
    expect(opened.acquisitions.map(item => item.deviceId)).toEqual([null, CAMERAS.backId]);
    expect(opened.acquisitions.every(item => item.liveBefore === 0)).toBe(true);
    expect(opened.retainedCanvases).toBe(1);
    await expect(page.locator("[data-hb-camera-source]")).toHaveCount(1);

    await closeScanner(page);
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
    await expect.poll(async () => (await stubState(page)).retainedCanvases).toBe(0);
    await expect(page.locator("[data-hb-camera-source]")).toHaveCount(0);

    await openScannerButton(page);
    await expectSingleLivePreview(page);
    const reopened = await stubState(page);
    expect(reopened.liveStreams).toBe(1);
    expect(reopened.retainedCanvases).toBe(1);
    await expect(page.locator("[data-hb-camera-source]")).toHaveCount(1);
    expect(reopened.maxLiveStreams).toBe(1);
    expect(reopened.acquisitions.at(-1)?.liveBefore).toBe(0);
  });

  test("the scanner over Box Finder borrows its camera and gives it back", async ({ page }) => {
    await page.goto("/box-finder");
    const finder = page.locator("main video").first();
    await expectPlayingCamera(finder);
    await openScannerButton(page);
    await expectSingleLivePreview(page);
    await closeScanner(page);
    await expectPlayingCamera(finder);
    await expect.poll(async () => (await stubState(page)).liveStreams).toBe(1);
    const state = await stubState(page);
    expect(state.maxLiveStreams).toBe(1);
    expect(state.busyRejections).toBe(0);

    await page.getByRole("navigation", { name: "Main navigation" }).getByRole("link", { name: "Home" }).click();
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
  });

  test("Quick Add and Box Finder never ask for the camera at the same time", async ({ page }) => {
    // The browser takes its time, as while it asks for permission.
    await page.addInitScript(() => {
      const devices = navigator.mediaDevices;
      const open = devices.getUserMedia.bind(devices);
      const counts = { asked: 0, open: 0, most: 0, answer: [] as (() => void)[] };
      (window as unknown as { __requests: typeof counts }).__requests = counts;
      devices.getUserMedia = async constraints => {
        counts.asked++;
        counts.most = Math.max(counts.most, ++counts.open);
        try {
          await new Promise<void>(resolve => counts.answer.push(resolve));
          return await open(constraints);
        } finally {
          counts.open--;
        }
      };
    });
    const requests = () =>
      page.evaluate(() => {
        const { asked, open, most } = (window as unknown as { __requests: Record<string, number> }).__requests;
        return { asked, open, most };
      });
    const answer = () =>
      page.evaluate(() =>
        (window as unknown as { __requests: { answer: (() => void)[] } }).__requests.answer
          .splice(0)
          .forEach(go => go())
      );
    await page.goto("/quick-add");
    await page.getByLabel("Base name").fill("Camera handoff");
    await page.getByRole("combobox", { name: "Parent location" }).click();
    await page.getByRole("option").first().click();
    await page.getByRole("button", { name: "Start session" }).click();
    await expect.poll(requests).toEqual({ asked: 1, open: 1, most: 1 });
    const nav = page.getByRole("navigation", { name: "Main navigation" });
    await nav.getByRole("link", { name: "Box finder" }).click();
    await expect(page.getByRole("heading", { name: "Box finder", level: 1 })).toBeVisible();
    await page.waitForTimeout(500);
    expect(await requests()).toEqual({ asked: 1, open: 1, most: 1 });
    await answer();
    await expect.poll(async () => (await requests()).asked).toBe(2);
    await answer();
    await expectPlayingCamera(page.locator("main video").first());
    expect((await requests()).most).toBe(1);
    const state = await stubState(page);
    expect(state.maxLiveStreams).toBe(1);
    expect(state.busyRejections).toBe(0);
  });

  test("switching cameras stops the previous stream before the next acquisition", async ({ page }) => {
    await openScannerButton(page);
    await expectSingleLivePreview(page);

    await scannerDialog(page).getByRole("combobox").click();
    await page.getByRole("option", { name: CAMERAS.frontLabel, exact: true }).click();

    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.frontLabel);
    await expectSingleLivePreview(page);

    const state = await stubState(page);
    expect(state.acquisitions.at(-1)).toEqual({ deviceId: CAMERAS.frontId, liveBefore: 0 });
    expect(state.busyRejections).toBe(0);
    expect(state.liveStreams).toBe(1);
    expect(state.retainedCanvases).toBe(1);
  });

  test("AR camera switch failure stops every acquired track and allows retry", async ({ page }) => {
    await page.goto("/scanner-ar");
    const video = page.locator("video");
    await expectPlayingCamera(video);
    await page.evaluate(() => {
      const original = HTMLMediaElement.prototype.play;
      HTMLMediaElement.prototype.play = function () {
        // Fail only the explicit play() on the replacement stream.
        HTMLMediaElement.prototype.play = original;
        return Promise.reject(new Error("test camera playback failure"));
      };
    });
    await page.getByRole("button", { name: "Switch camera", exact: true }).click();
    await expect(page.getByRole("button", { name: "Retry", exact: true })).toBeVisible();
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
    await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.srcObject === null)).toBe(true);
    await page.getByRole("button", { name: "Retry", exact: true }).click();
    await expectPlayingCamera(video);
    expect((await stubState(page)).maxLiveStreams).toBe(1);
  });

  test("permission denial stays inside the scanner dialog", async ({ page }) => {
    await page.evaluate(() => window.__hbCameraStub?.setMode("deny"));
    await openScannerButton(page);
    await expectMessage(page, PERMISSION_DENIED);
    await expect(page.locator("[data-sonner-toast]")).toHaveCount(0);

    // Once it is allowed, the same camera starts without closing the scanner.
    await page.evaluate(() => window.__hbCameraStub?.setMode("allow"));
    await scannerDialog(page).getByRole("button", { name: "Try again" }).click();
    await expect(scannerDialog(page).getByRole("alert")).toHaveCount(0);
    await expectSingleLivePreview(page);
  });

  test("missing mediaDevices shows the unsupported message", async ({ page }) => {
    await page.evaluate(() => window.__hbCameraStub?.hideMediaDevices());
    await openScannerButton(page);
    await expectMessage(page, UNSUPPORTED);
  });

  test("an empty video device list shows the no-sources message", async ({ page }) => {
    await page.evaluate(() => window.__hbCameraStub?.setMode("no-devices"));
    await openScannerButton(page);
    await expectMessage(page, NO_SOURCES);
  });

  test("sidebar scanner entry uses the same single-owner path", async ({ page }) => {
    await page.evaluate(key => {
      const raw = localStorage.getItem(key);
      const current = raw ? (JSON.parse(raw) as Record<string, unknown>) : {};
      current.displayLegacyHeader = true;
      localStorage.setItem(key, JSON.stringify(current));
    }, PREFERENCES_KEY);
    await page.reload();
    await expect(page).toHaveURL(/\/home$/);
    await expect(page.getByRole("button", { name: "Scanner", exact: true })).toBeVisible();
    await openScannerButton(page);
    await expectSingleLivePreview(page);
    await closeScanner(page);
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
  });

  test("quick menu scanner entry uses the same single-owner path", async ({ page }) => {
    await page.getByRole("heading", { name: "Quick statistics" }).click();
    await page.keyboard.down("Control");
    await page.keyboard.press("Backquote");
    await page.keyboard.up("Control");
    const quickMenu = page.getByRole("dialog", { name: "Quick menu", exact: true });
    const search = quickMenu.getByRole("combobox", { name: "Quick menu", exact: true });
    await expect(search).toBeVisible();
    await expect(search).toHaveAttribute("placeholder", "Search pages and actions");
    await quickMenu.getByRole("option", { name: "Scanner", exact: true }).click();
    await expect(scannerDialog(page)).toBeVisible();
    await expectSingleLivePreview(page);
  });

  test("restores the saved camera and writes the next choice", async ({ page }) => {
    await page.evaluate(({ key, deviceId }) => localStorage.setItem(key, deviceId), {
      key: LAST_USED_DEVICE_ID_KEY,
      deviceId: CAMERAS.frontId,
    });
    await openScannerButton(page);
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.frontLabel);
    await expectSingleLivePreview(page);
    expect((await stubState(page)).acquisitions.at(-1)?.deviceId).toBe(CAMERAS.frontId);

    await scannerDialog(page).getByRole("combobox").click();
    await page.getByRole("option", { name: CAMERAS.backLabel, exact: true }).click();
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.backLabel);
    await expectSingleLivePreview(page);

    await closeScanner(page);
    await openScannerButton(page);
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.backLabel);
    await expectSingleLivePreview(page);
    const state = await stubState(page);
    expect(state.acquisitions.at(-1)).toEqual({ deviceId: CAMERAS.backId, liveBefore: 0 });
    expect(state.maxLiveStreams).toBe(1);
  });

  test("scanning for a new item's barcode never navigates away", async ({ page }) => {
    const start = new URL(page.url()).pathname;
    const target = `${new URL(page.url()).origin}/locations`;
    await page.evaluate(b => window.__hbCameraStub?.setBarcode(b), await renderBarcode(target));
    await page.getByRole("button", { name: "Add", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Scan", exact: true }).click();
    await expect(scannerDialog(page).getByRole("alert")).toContainText("Invalid barcode", { timeout: 20_000 });
    expect(new URL(page.url()).pathname).toBe(start);
  });

  test("a QR payload navigates and releases the camera", async ({ page }) => {
    // Use a route that doesn't redirect: /items forwards to /search, so polling for it only
    // passed when the poll happened to land before the redirect finished.
    const target = `${new URL(page.url()).origin}/locations`;
    await page.evaluate(b => window.__hbCameraStub?.setBarcode(b), await renderBarcode(target));
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect.poll(() => page.evaluate(() => location.pathname), { timeout: 20_000 }).toBe("/locations");
    await expect(scannerDialog(page)).toBeHidden();
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
    await expect.poll(async () => (await stubState(page)).busyRejections).toBe(0);
  });

  for (const redirect of [false, true]) {
    test(`scanner stays paused during a guarded navigation (${redirect ? "redirect" : "success"})`, async ({
      page,
    }) => {
      await page.evaluate(shouldRedirect => {
        const root = document.querySelector("#__nuxt") as HTMLElement & {
          __vue_app__: { config: { globalProperties: { $router: import("vue-router").Router } } };
        };
        const router = root.__vue_app__.config.globalProperties.$router;
        const guard = Promise.withResolvers<void>();
        router.beforeEach(async to => {
          if (to.path !== "/locations") return;
          document.body.dataset.scannerNavigationWaiting = "true";
          await guard.promise;
          if (shouldRedirect) return "/profile";
        });
        document.body.addEventListener("release-scanner-navigation", () => guard.resolve(), { once: true });
      }, redirect);

      const target = `${new URL(page.url()).origin}/locations`;
      await page.evaluate(b => window.__hbCameraStub?.setBarcode(b), await renderBarcode(target));
      const scanner = page.getByRole("button", { name: "Scanner", exact: true });
      await scanner.click();
      await expect(page.locator("body")).toHaveAttribute("data-scanner-navigation-waiting", "true");
      await expect(scannerDialog(page)).toBeHidden();
      await page.evaluate(() => window.__hbCameraStub?.clearBarcode());
      const idle = await stubState(page);
      await scanner.click();
      await expect(scannerDialog(page)).toBeHidden();
      expect((await stubState(page)).acquisitions).toEqual(idle.acquisitions);
      await page.evaluate(() => document.body.dispatchEvent(new Event("release-scanner-navigation")));
      await expect.poll(() => new URL(page.url()).pathname).toBe(redirect ? "/profile" : "/locations");
      await scanner.click();
      await expect(scannerDialog(page)).toBeVisible();
      await expectSingleLivePreview(page);
    });
  }

  test.describe("live barcode feedback", () => {
    const payload = "/item/a6de2c36-b2e3-452f-afa3-5acddd149135";

    async function showDamagedCode(page: Page) {
      const barcode = await renderBarcode(payload, "QRCode", { scale: 1, addQuietZones: false });
      // The camera stub supplies the white margin. Erase only the symbol data modules in the centre while leaving the finder patterns intact.
      const x0 = Math.floor(barcode.width * 0.275);
      const y0 = Math.floor(barcode.height * 0.275);
      for (let y = y0; y < barcode.height - y0; y++) {
        barcode.pixels.fill(255, y * barcode.width + x0, (y + 1) * barcode.width - x0);
      }
      const video = page.locator("video:visible");
      await expectPlayingCamera(video);
      const redMarker = await page.evaluate(b => window.__hbCameraStub!.setBarcode(b, 50), barcode);
      await expectCameraFrame(video, redMarker);
      await expect(page.getByTestId("scan-feedback")).toHaveText("Barcode detected but unreadable");
      await expect(page.getByTestId("scan-outlines").locator("polygon")).toHaveCount(1);
    }

    async function showReadableCode(page: Page) {
      const barcode = await renderBarcode("WAREHOUSE-CAMERA-LABEL");
      await page.evaluate(b => window.__hbCameraStub?.setBarcode(b, 50), barcode);
    }

    test("modal reports misses and reads with a box aligned to both preview fits", async ({ page }) => {
      await openScannerButton(page);
      const status = page.getByTestId("scan-feedback");
      const outline = page.getByTestId("scan-outlines");
      await expect(status).toHaveText("No barcode detected");
      await expect(outline).toHaveCount(0);
      await showDamagedCode(page);
      await expect(outline.locator("polygon")).toHaveClass(/stroke-amber-400/);
      await showReadableCode(page);
      await expect(status).toHaveText("Barcode read");
      await expect(outline.locator("polygon")).toHaveClass(/stroke-emerald-400/);

      async function expectAligned(fit: "meet" | "slice") {
        await expect(outline).toHaveAttribute("preserveAspectRatio", `xMidYMid ${fit}`);
        const offset = await outline.locator("polygon").evaluate((element: SVGPolygonElement) => {
          const video = element.closest("div")!.querySelector("video")!;
          const preview = video.getBoundingClientRect();
          const ratio = getComputedStyle(video).objectFit === "cover" ? Math.max : Math.min;
          const scale = ratio(preview.width / video.videoWidth, preview.height / video.videoHeight);
          const polygon = element.getBoundingClientRect();
          return (polygon.x + polygon.width / 2 - preview.x - preview.width / 2) / scale;
        });
        expect(offset).toBeCloseTo(50, -1);
      }

      await expectAligned("meet");
      await page.setViewportSize({ width: 390, height: 844 });
      await expectAligned("slice");
      await page.evaluate(() => window.__hbCameraStub?.clearBarcode());
      await scannerDialog(page).getByRole("combobox", { name: "Pick a video source" }).click();
      await page.getByRole("option", { name: CAMERAS.frontLabel, exact: true }).click();
      await expect(status).toHaveText("No barcode detected");
      await expect(outline).toHaveCount(0);
    });

    for (const path of ["/scanner-ar", "/box-finder"]) {
      test(`shows the same feedback on ${path}`, async ({ page }) => {
        await page.goto(path);
        const status = page.getByTestId("scan-feedback");
        await expect(status).toHaveText("No barcode detected");
        if (path === "/box-finder") {
          await page.setViewportSize({ width: 844, height: 340 });
          const header = page.locator("[data-box-finder-controls]").first();
          await expect
            .poll(async () => {
              const bounds = await header.boundingBox();
              const pill = await status.boundingBox();
              // Below the header, or beside it on a low screen.
              return Boolean(
                bounds && pill && (pill.y >= bounds.y + bounds.height || pill.x >= bounds.x + bounds.width)
              );
            })
            .toBe(true);
        }
        await showDamagedCode(page);
        await showReadableCode(page);
        await expect(status).toHaveText("Barcode read");
        await expect(page.getByTestId("scan-outlines")).toHaveAttribute("preserveAspectRatio", "xMidYMid slice");
        if (path === "/scanner-ar") {
          await page.evaluate(() => {
            Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
            document.dispatchEvent(new Event("visibilitychange"));
          });
          await expect(status).toBeEmpty();
          await expect(page.getByTestId("scan-outlines")).toHaveCount(0);
          await page.evaluate(() => {
            Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });
            document.dispatchEvent(new Event("visibilitychange"));
          });
          await expect(status).toHaveText("Barcode read");
        }
        await page.evaluate(() => window.__hbCameraStub?.clearBarcode());
        await expect(status).toHaveText("No barcode detected");
      });
    }
  });

  test.describe("bulk moves", () => {
    // Keep the browser from routing PATCHes through a service worker before Playwright can intercept them.
    test.use({ serviceWorkers: "block" });

    test("bulk move rejects an unverified type at lookup and immediately before writing", async ({ page }) => {
      const types: Array<{ id: string; isLocation: boolean }> = await (
        await page.request.get("/api/v1/entity-types", { headers: authHeaders })
      ).json();
      async function create(name: string, isLocation: boolean, parentId?: string) {
        const response = await page.request.post("/api/v1/entities", {
          headers: authHeaders,
          data: {
            name,
            quantity: 1,
            entityTypeId: types.find(type => type.isLocation === isLocation)!.id,
            parentId,
          },
        });
        expect(response.ok()).toBe(true);
        return (await response.json()).id as string;
      }
      const targetName = `Verified target ${Date.now()}`;
      const target = await create(targetName, true);
      const source = await create("Source box", true);
      const location = await create("Not a movable item", true, source);
      const item = await create("Previously verified item", false, source);
      const goodItem = await create("Verified item", false, source);
      const patches: string[] = [];
      page.on("request", request => {
        if (request.method() === "PATCH" && request.url().includes("/api/v1/entities/")) patches.push(request.url());
      });
      await page.route(`**/api/v1/entities/${location}?*`, async route => {
        if (route.request().method() !== "GET") return route.continue();
        const response = await route.fetch();
        const data = await response.json();
        expect(data.entityType.isLocation).toBe(true);
        delete data.entityType;
        await route.fulfill({ response, json: data });
      });
      let itemLookups = 0;
      await page.route(`**/api/v1/entities/${item}?*`, async route => {
        if (route.request().method() !== "GET") return route.continue();
        const response = await route.fetch();
        const data = await response.json();
        expect(data.entityType.isLocation).toBe(false);
        if (++itemLookups > 1) delete data.entityType.isLocation;
        await route.fulfill({ response, json: data });
      });
      await openScannerButton(page);
      await scannerDialog(page).getByRole("button", { name: "Bulk move" }).click();
      const bulk = page.getByRole("dialog").filter({
        has: page.getByRole("heading", { name: "Bulk move", exact: true }),
      });
      await bulk.getByRole("combobox", { name: "Parent location" }).click();
      await page.getByRole("option", { name: targetName, exact: true }).click();
      await expect(bulk.getByText(`Destination: ${targetName}`)).toBeVisible();
      await bulk.getByRole("button", { name: "Start moving" }).click();
      async function scan(id: string) {
        const video = bulk.locator("video");
        await video.scrollIntoViewIfNeeded();
        await expectPlayingCamera(video);
        const marker = await page.evaluate(
          value => window.__hbCameraStub!.setBarcode(value),
          await renderBarcode(`/item/${id}`)
        );
        await expectCameraFrame(video, marker);
      }
      await scan(location);
      await expect(bulk.getByText("Could not verify this label with the server.")).toBeVisible({ timeout: 20_000 });
      expect(patches).toHaveLength(0);
      await expect(bulk.getByText("Items moved: 0")).toBeVisible();
      await scan(item);
      await expect(bulk.getByText("Could not move Previously verified item. Scan it again to retry.")).toBeVisible({
        timeout: 20_000,
      });
      expect(itemLookups).toBeGreaterThanOrEqual(2);
      expect(patches).toHaveLength(0);
      await expect(bulk.getByText("Items moved: 0")).toBeVisible();
      await scan(goodItem);
      await expect(bulk.getByText("Items moved: 1")).toBeVisible({
        timeout: 20_000,
      });
      expect(patches).toHaveLength(1);
      expect(new URL(patches[0]!).pathname).toBe(`/api/v1/entities/${goodItem}`);
      await bulk.getByRole("button", { name: "Done" }).click();
      await expect(bulk).toBeHidden();
      for (const [id, parent] of [
        [location, source],
        [item, source],
        [goodItem, target],
      ]) {
        const entity = await (
          await page.request.get(`/api/v1/entities/${id}`, {
            headers: authHeaders,
          })
        ).json();
        expect(entity.parent.id).toBe(parent);
      }
    });

    for (const method of ["scan", "Code 128", "select"] as const) {
      test(`bulk moves items after choosing a destination by ${method}`, async ({ page }) => {
        const types: Array<{ id: string; isLocation: boolean }> = await (
          await page.request.get("/api/v1/entity-types", { headers: authHeaders })
        ).json();
        async function create(name: string, isLocation: boolean, parentId?: string) {
          const response = await page.request.post("/api/v1/entities", {
            headers: authHeaders,
            data: {
              name,
              quantity: 1,
              entityTypeId: types.find(type => type.isLocation === isLocation)!.id,
              parentId,
            },
          });
          expect(response.ok()).toBe(true);
          return (await response.json()).id as string;
        }
        async function scan(payload: string, format?: Parameters<typeof renderBarcode>[1]) {
          const barcode = await renderBarcode(payload, format);
          const video = bulk.locator("video");
          await video.scrollIntoViewIfNeeded();
          await expectPlayingCamera(video);
          const redMarker = await page.evaluate(value => window.__hbCameraStub!.setBarcode(value), barcode);
          await expectCameraFrame(video, redMarker);
        }

        const targetName = `Bulk move bin ${method} ${Date.now()}`;
        const target = await create(targetName, true);
        const source = await create(`Bulk move source ${method}`, true);
        const first = await create("First scanned item", false, source);
        const second = await create("Second scanned item", false, source);
        const patches: string[] = [];
        page.on("request", request => {
          if (request.method() === "PATCH" && request.url().includes("/api/v1/entities/")) patches.push(request.url());
        });

        await openScannerButton(page);
        await scannerDialog(page).getByRole("button", { name: "Bulk move" }).click();
        const bulk = page.getByRole("dialog").filter({
          has: page.getByRole("heading", { name: "Bulk move", exact: true }),
        });
        if (method === "scan") {
          // Location templates can use an item URL. The entity determines its role.
          await scan(`/item/${target}`);
        } else if (method === "Code 128") {
          const response = await page.request.get(`/api/v1/entities/${target}`, { headers: authHeaders });
          expect(response.ok()).toBe(true);
          const { assetId } = await response.json();
          expect(assetId).toMatch(/^\d{3}-\d{3,}$/);
          expect(assetId).not.toBe("000-000");
          await scan(assetId, "Code128");
        } else {
          await bulk.getByRole("combobox", { name: "Parent location" }).click();
          await page.getByRole("option", { name: targetName, exact: true }).click();
        }
        await expect(bulk.getByText(`Destination: ${targetName}`)).toBeVisible({
          timeout: 20_000,
        });
        expect(patches).toHaveLength(0);
        await bulk.getByRole("button", { name: "Start moving" }).click();

        if (method === "scan") {
          // Commit the PATCH but delay and replace its response while the camera changes.
          let committed = false;
          let releaseResponse!: () => void;
          const cameraChanged = new Promise<void>(resolve => {
            releaseResponse = resolve;
          });
          await page.route(`**/api/v1/entities/${first}`, async route => {
            if (route.request().method() !== "PATCH") return route.continue();
            const response = await route.fetch();
            expect(response.ok()).toBe(true);
            committed = true;
            await cameraChanged;
            await route.fulfill({ status: 500 });
          });
          await scan(`/item/${first}`);
          try {
            await expect.poll(() => committed, { timeout: 20_000 }).toBe(true);
            await page.evaluate(() => window.__hbCameraStub?.clearBarcode());
            await bulk.getByRole("combobox", { name: "Pick a video source" }).click();
            await page.getByRole("option", { name: CAMERAS.frontLabel, exact: true }).click();
            await expect.poll(async () => (await stubState(page)).acquisitions.at(-1)?.deviceId).toBe(CAMERAS.frontId);
            await expectPlayingCamera(bulk.locator("video"));
          } finally {
            releaseResponse();
          }
        } else {
          await scan(`/item/${first}`);
        }
        await expect(bulk.getByText("Items moved: 1")).toBeVisible({
          timeout: 20_000,
        });
        if (method === "select") {
          const secondEndpoint = `**/api/v1/entities/${second}`;
          await page.route(secondEndpoint, async route => {
            if (route.request().method() !== "PATCH") return route.continue();
            await route.fulfill({ status: 500 });
          });
          await scan(`/item/${second}`);
          await expect(bulk.getByText(/Could not confirm the move for Second scanned item/)).toBeVisible({
            timeout: 20_000,
          });
          await expect(bulk.getByText("Items moved: 1")).toBeVisible();
          await page.unroute(secondEndpoint);
          await scan(`/location/${second}`);
        } else {
          await scan(`/item/${second}`);
        }
        await expect(bulk.getByText("Items moved: 2")).toBeVisible({ timeout: 20_000 });
        if (method === "select") {
          const path = new URL(page.url()).pathname;
          await page.evaluate(() => {
            const key = "hb.offline.session";
            localStorage.setItem(key, "scanner-camera-session-changed");
            window.dispatchEvent(new StorageEvent("storage", { key, newValue: localStorage.getItem(key) }));
          });
          await expect(bulk).toBeHidden();
          expect(new URL(page.url()).pathname).toBe(path);
        } else {
          await bulk.getByRole("button", { name: "Done" }).click();
        }
        await expect(bulk).toBeHidden();
        await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
        expect((await stubState(page)).maxLiveStreams).toBe(1);
        expect(patches).toHaveLength(method === "select" ? 3 : 2);
        for (const id of [first, second]) {
          const entity = await (
            await page.request.get(`/api/v1/entities/${id}`, {
              headers: authHeaders,
            })
          ).json();
          expect(entity.parent.id).toBe(target);
        }
      });
    }
  });

  test("a Code 128 asset barcode navigates and releases the camera", async ({ page }) => {
    const locations = await (
      await page.request.get("/api/v1/entities?isLocation=true", { headers: authHeaders })
    ).json();
    const types: Array<{ id: string; isLocation: boolean }> = await (
      await page.request.get("/api/v1/entity-types", { headers: authHeaders })
    ).json();
    const created = await page.request.post("/api/v1/entities", {
      headers: authHeaders,
      data: {
        name: `Code128 asset ${Date.now().toString(36)}`,
        quantity: 1,
        parentId: locations.items[0].id,
        entityTypeId: types.find(t => !t.isLocation)!.id,
      },
    });
    expect(created.ok()).toBe(true);
    const { id } = await created.json();
    const entity = await (await page.request.get(`/api/v1/entities/${id}`, { headers: authHeaders })).json();
    expect(entity.assetId).toBeTruthy();

    await page.evaluate(b => window.__hbCameraStub?.setBarcode(b), await renderBarcode(entity.assetId, "Code128"));
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect.poll(() => page.evaluate(() => location.pathname), { timeout: 20_000 }).toBe(`/item/${id}`);
    await expect(scannerDialog(page)).toBeHidden();
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
    await expect.poll(async () => (await stubState(page)).busyRejections).toBe(0);
  });
});
