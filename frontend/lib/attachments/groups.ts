import type { ItemAttachment } from "../api/types/data-contracts";
import { AttachmentTypes } from "../api/types/non-generated";
import { isTextAttachment, isVideoAttachment } from "./media";

const groups = [
  { type: AttachmentTypes.Manual, label: "items.manuals" },
  { type: AttachmentTypes.Attachment, label: "items.attachments" },
  { type: AttachmentTypes.Warranty, label: "items.warranty" },
  { type: AttachmentTypes.Receipt, label: "items.receipts" },
  { type: AttachmentTypes.TechnicalReference, label: "items.technical_reference" },
  { type: AttachmentTypes.ServiceManual, label: "items.service_manual" },
  { type: AttachmentTypes.SafetyRegulatory, label: "items.safety_regulatory" },
  { type: AttachmentTypes.Provenance, label: "items.provenance" },
  { type: AttachmentTypes.Configuration, label: "items.configuration" },
  { type: AttachmentTypes.ServiceHistory, label: "items.service_history" },
  { type: AttachmentTypes.Video, label: "items.video" },
];

export function groupAttachments(attachments: ItemAttachment[]) {
  const result = groups.map(group => ({ ...group, attachments: [] as ItemAttachment[] }));
  for (const attachment of attachments) {
    if (attachment.type === "thumbnail") continue;
    if (attachment.type === "photo" && !isVideoAttachment(attachment) && !isTextAttachment(attachment)) continue;
    const group =
      result.find(g => g.type === attachment.type) ?? result.find(g => g.type === AttachmentTypes.Attachment)!;
    group.attachments.push(attachment);
  }
  return result.filter(group => group.attachments.length > 0);
}
