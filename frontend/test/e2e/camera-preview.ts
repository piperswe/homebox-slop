import type { Locator } from "@playwright/test";
import { expect } from "@playwright/test";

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
}
