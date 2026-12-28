import type { ItemAttachment } from "../api/types/data-contracts";
import { AttachmentTypes } from "../api/types/non-generated";
import { builtinAttachmentCategories } from "./organization";
import { isGalleryPhoto } from "./preview-formats";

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
  const result: { type: string; label: string; name?: string; attachments: ItemAttachment[] }[] = groups.map(group => ({
    ...group,
    attachments: [],
  }));
  const indexed = new Map(result.map(group => [group.type, group]));
  for (const attachment of attachments) {
    if (attachment.type === "thumbnail") continue;
    if (isGalleryPhoto(attachment)) continue;
    const id = attachment.customCategoryId ?? attachment.type;
    let group = indexed.get(id);
    if (
      !group &&
      (attachment.customCategoryId ||
        (id !== "photo" && builtinAttachmentCategories.some(category => category.id === id)))
    ) {
      group = {
        type: id,
        label: `attachment_catalog.headings.${attachment.type}`,
        name: attachment.customCategoryName ?? undefined,
        attachments: [],
      };
      result.push(group);
      indexed.set(id, group);
    }
    (group ?? indexed.get(AttachmentTypes.Attachment))?.attachments.push(attachment);
  }
  return result.filter(group => group.attachments.length > 0);
}
