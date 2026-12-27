import type { Locator } from "@playwright/test";
import { expect, test } from "@playwright/test";

export async function expectPlayingCamera(video: Locator) {
  await expect(video).toBeVisible();
  await expect
    .poll(() =>
      video.evaluate((element: HTMLVideoElement) => {
        const stream = element.srcObject;
        return (
          element.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA &&
          element.videoWidth > 0 &&
          !element.paused &&
          stream instanceof MediaStream &&
          stream.getVideoTracks().some(track => track.readyState === "live")
        );
      })
    )
    .toBe(true);
}

// The scanner stub draws a color marker outside the barcode. Read it back
// from the video so a stale or blank captured frame can't satisfy readiness.
export async function expectCameraFrame(video: Locator, redMarker: boolean) {
  try {
    await expect
      .poll(() =>
        video.evaluate((element: HTMLVideoElement) => {
          if (element.readyState < HTMLMediaElement.HAVE_CURRENT_DATA) return "unavailable";
          const canvas = document.createElement("canvas");
          canvas.width = canvas.height = 1;
          const ctx = canvas.getContext("2d")!;
          ctx.drawImage(element, 5, 5, 1, 1, 0, 0, 1, 1);
          const [red, , blue] = ctx.getImageData(0, 0, 1, 1).data;
          if (red! - blue! > 100) return "red";
          if (blue! - red! > 100) return "blue";
          return "blank";
        })
      )
      .toBe(redMarker ? "red" : "blue");
  } catch (error) {
    // Preserve the original assertion failure. A source marker alone does
    // not satisfy this assertion; it only distinguishes a stale capture
    // stream from an incorrect source frame when diagnosing WebKit retries.
    let diagnostics: unknown;
    try {
      diagnostics = await video.evaluate(
        (element: HTMLVideoElement) => {
          const stream = element.srcObject;
          const canvas = document.createElement("canvas");
          canvas.width = element.videoWidth || 1;
          canvas.height = element.videoHeight || 1;
          const ctx = canvas.getContext("2d")!;
          let fullFrameMarker: number[] | null = null;
          if (element.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA && canvas.width > 5 && canvas.height > 5) {
            ctx.drawImage(element, 0, 0);
            fullFrameMarker = Array.from(ctx.getImageData(5, 5, 1, 1).data);
          }
          const stub = (window as Window & { __hbCameraStub?: { frameDiagnostics?: () => unknown } }).__hbCameraStub;
          return {
            playback: {
              readyState: element.readyState,
              paused: element.paused,
              ended: element.ended,
              currentTime: element.currentTime,
              width: element.videoWidth,
              height: element.videoHeight,
              tracks:
                stream instanceof MediaStream
                  ? stream.getVideoTracks().map(track => ({
                      readyState: track.readyState,
                      muted: track.muted,
                      enabled: track.enabled,
                    }))
                  : [],
            },
            fullFrameMarker,
            source: stub?.frameDiagnostics?.(),
          };
        },
        undefined,
        { timeout: 1000 }
      );
    } catch (diagnosticError) {
      diagnostics = { unavailable: String(diagnosticError) };
    }
    // Even if the runner cannot attach an artifact, retain the original
    // strict marker failure rather than replacing it with an attachment error.
    await test
      .info()
      .attach("camera-frame-diagnostics", {
        body: JSON.stringify({ expectedMarker: redMarker ? "red" : "blue", diagnostics }, null, 2),
        contentType: "application/json",
      })
      .catch(() => {});
    throw error;
  }
}
