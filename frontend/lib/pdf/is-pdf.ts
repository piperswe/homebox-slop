import { isExternalURLAttachment } from "../attachments/media";

/** Whether an attachment is a PDF stored in Homebox, which the built-in viewer can open. */
export function isPdfAttachment(attachment: { mimeType?: string; path?: string; title?: string }): boolean {
  if (isExternalURLAttachment(attachment)) return false;
  const mime = attachment.mimeType?.split(";", 1)[0]?.trim().toLowerCase() ?? "";
  if (mime === "application/pdf") return true;
  if (mime !== "" && mime !== "application/octet-stream") return false;
  return [attachment.title, attachment.path].some(value => value?.trim().toLowerCase().endsWith(".pdf"));
}
