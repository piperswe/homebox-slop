import { BarcodeDecoderFatalError } from "../scan/decoder";

/** The messages that say why there is no camera picture, or why nothing in it is read. */
export type CameraProblem =
  | "scanner.unsupported"
  | "scanner.permission_denied"
  | "scanner.no_sources"
  | "scanner.camera_busy"
  | "scanner.camera_gone"
  | "scanner.playback_blocked"
  | "scanner.decoder_failed"
  | "scanner.error";

/** The camera was handed over, but its picture did not start. Keeps the name of the browser's error. */
export class CameraPlaybackError extends Error {
  constructor(cause: unknown) {
    super("The camera picture did not start", { cause });
    this.name = (cause as { name?: string } | null)?.name ?? "Error";
  }
}

/**
 * Names what went wrong with a camera. `asking` is true while the browser is asked for
 * the camera: after that, the same names mean that it did not start the picture.
 */
export function cameraProblem(error: unknown, asking: boolean): CameraProblem {
  if (error instanceof BarcodeDecoderFatalError) return "scanner.decoder_failed";
  switch ((error as { name?: string } | null)?.name) {
    case "NotAllowedError":
      return asking ? "scanner.permission_denied" : "scanner.playback_blocked";
    case "SecurityError":
      return asking ? "scanner.permission_denied" : "scanner.error";
    case "NotFoundError":
      return "scanner.no_sources";
    // Another program holds the camera, or the system did not hand it over.
    case "NotReadableError":
      return "scanner.camera_busy";
    case "AbortError":
      return asking ? "scanner.camera_busy" : "scanner.error";
    // Only a camera asked for by its ID can be ruled out by what was asked.
    case "OverconstrainedError":
      return "scanner.camera_gone";
    case "NotSupportedError":
    case "TypeError":
      return asking ? "scanner.unsupported" : "scanner.error";
    default:
      return "scanner.error";
  }
}
