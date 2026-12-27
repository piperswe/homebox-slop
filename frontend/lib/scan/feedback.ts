import type { ScanFrame } from "./result";

export type ScanFeedback = {
  frame: ScanFrame;
  status: "empty" | "unreadable" | "read";
  missed: number;
};

export const FEEDBACK_TIMEOUT_MS = 1500;
// Four deskew angles, plus the skipped diagnostic frame before an amber read.
const READ_HOLD_FRAMES = 4;
const UNREADABLE_HOLD_FRAMES = 1;

export function updateScanFeedback(previous: ScanFeedback | null, frame: ScanFrame): ScanFeedback {
  const status = frame.barcodes.length ? "read" : frame.unreadable.length ? "unreadable" : "empty";
  if (previous?.status === "read" && status !== "read" && previous.missed < READ_HOLD_FRAMES) {
    return { ...previous, missed: previous.missed + 1 };
  }
  if (previous?.status === "unreadable" && status === "empty" && previous.missed < UNREADABLE_HOLD_FRAMES) {
    return { ...previous, missed: previous.missed + 1 };
  }
  return { frame, status, missed: 0 };
}
