import { expect, it } from "vitest";
import { BarcodeDecoderFatalError } from "../scan/decoder";
import english from "../../locales/en.json";
import { cameraProblem } from "./problem";

const named = (name: string) => Object.assign(new Error(name), { name });

it.each([
  ["NotAllowedError", "permission_denied", "playback_blocked"],
  ["SecurityError", "permission_denied", "error"],
  ["NotFoundError", "no_sources", "no_sources"],
  ["NotReadableError", "camera_busy", "camera_busy"],
  ["AbortError", "camera_busy", "error"],
  ["OverconstrainedError", "camera_gone", "camera_gone"],
  ["NotSupportedError", "unsupported", "error"],
  ["TypeError", "unsupported", "error"],
  ["Error", "error", "error"],
])("%s is %s while asking and %s afterwards", (name, asking, afterwards) => {
  for (const [stage, expected] of [
    [true, asking],
    [false, afterwards],
  ] as const) {
    const problem = cameraProblem(named(name), stage);
    expect(problem).toBe("scanner." + expected);
    expect(english.scanner[problem.replace("scanner.", "") as "error"]).toBeTruthy();
  }
});

it("does not blame the camera when the barcode reader fails", () => {
  expect(cameraProblem(new BarcodeDecoderFatalError("gone"), true)).toBe("scanner.decoder_failed");
  expect(cameraProblem(undefined, false)).toBe("scanner.error");
});
