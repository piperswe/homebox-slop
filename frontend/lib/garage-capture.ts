import { attachmentFilename } from "./attachments/organization";

export function captureCandidate(
  item: Parameters<typeof attachmentFilename>[0] & { mimeType?: string },
  task: "invoice" | "odometer" | "csv"
) {
  const filename = attachmentFilename(item) ?? "";
  const mime = item.mimeType?.split(";", 1)[0]?.trim().toLowerCase() ?? "";
  if (/\.eml$/i.test(filename) || mime === "message/rfc822") return task === "invoice";
  if (task === "csv") return /\.csv$/i.test(filename) || ["text/csv", "text/plain"].includes(mime);
  if (/\.(jpe?g|png)$/i.test(filename) || /^image\/(jpeg|png)$/.test(mime)) return true;
  return task === "invoice" && (/\.pdf$/i.test(filename) || mime === "application/pdf");
}
