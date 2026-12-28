<script setup lang="ts">
  import { Button } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { ItemAttachment } from "~/lib/api/types/data-contracts";
  import { attachmentFilename } from "~/lib/attachments/organization";
  import { initialAttachmentFormat, isPreviewImage } from "~/lib/attachments/preview-formats";
  import MdiFileEyeOutline from "~icons/mdi/file-eye-outline";

  const props = defineProps<{
    itemId: string;
    attachment: ItemAttachment;
    variant?: "outline";
  }>();

  const { openDialog } = useDialog();
  const kind = computed(() =>
    props.attachment.type === "thumbnail" ? "external" : initialAttachmentFormat(props.attachment)
  );
  const label = computed(() => {
    if (kind.value === "pdf") return "items.edit.view_pdf";
    if (kind.value === "text") return "items.edit.view_text";
    if (kind.value === "video") return "items.edit.view_video";
    if (isPreviewImage(kind.value)) return "items.edit.view_image";
    return "components.item.attachment_preview.open";
  });

  function preview() {
    if (kind.value === "external") return;
    const { id: attachmentId, title, mimeType, thumbnail } = props.attachment;
    const target = {
      itemId: props.itemId,
      attachmentId,
      title,
      filename: attachmentFilename(props.attachment),
      originalFilename: props.attachment.filename ?? null,
    };
    if (kind.value === "image") {
      openDialog(DialogID.ItemImage, {
        params: {
          ...target,
          type: "attachment",
          thumbnailId: thumbnail?.id,
          mimeType,
        },
      });
    } else if (kind.value === "video") {
      openDialog(DialogID.ItemVideo, { params: target });
    } else {
      openDialog(DialogID.ItemDocument, {
        params: { ...target, kind: kind.value, mimeType, thumbnailId: thumbnail?.id },
      });
    }
  }
</script>

<template>
  <TooltipProvider v-if="kind !== 'external'" :delay-duration="0">
    <Tooltip>
      <TooltipTrigger as-child>
        <Button :variant="variant" size="icon" :aria-label="$t(label)" @click="preview">
          <MdiFileEyeOutline aria-hidden="true" />
        </Button>
      </TooltipTrigger>
      <TooltipContent>{{ $t(label) }}</TooltipContent>
    </Tooltip>
  </TooltipProvider>
</template>
