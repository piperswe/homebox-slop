import { expect, it } from "vitest";
import { captureCandidate } from "./garage-capture";

it("uses a renamed linked document's filename for invoice and CSV choices", () => {
  for (const mimeType of ["text/plain", "message/rfc822", "text/csv"]) {
    const doc = { title: "Brake invoice", filename: "invoice.EML", mimeType };
    expect(captureCandidate(doc, "invoice")).toBe(true);
    expect(captureCandidate(doc, "csv")).toBe(false);
    expect(captureCandidate(doc, "odometer")).toBe(false);
  }
});
