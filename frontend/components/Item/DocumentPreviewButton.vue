<script setup lang="ts">
  import { Button } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { ItemAttachment } from "~/lib/api/types/data-contracts";
  import { isExternalURLAttachment, isTextAttachment } from "~/lib/attachments/media";
  import { isPdfAttachment } from "~/lib/pdf/is-pdf";
  import MdiFileEyeOutline from "~icons/mdi/file-eye-outline";

  const props = defineProps<{
    itemId: string;
    attachment: ItemAttachment;
    variant?: "outline";
  }>();

  const { openDialog } = useDialog();
  const kind = computed(() => {
    if (isExternalURLAttachment(props.attachment)) return null;
    if (isPdfAttachment(props.attachment)) return "pdf";
    if (isTextAttachment(props.attachment)) return "text";
    return null;
  });
  const label = computed(() => (kind.value === "pdf" ? "items.edit.view_pdf" : "items.edit.view_text"));

  function preview() {
    if (!kind.value) return;
    openDialog(DialogID.ItemDocument, {
      params: {
        itemId: props.itemId,
        attachmentId: props.attachment.id,
        title: props.attachment.title,
        kind: kind.value,
      },
    });
  }
</script>

<template>
  <TooltipProvider v-if="kind" :delay-duration="0">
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
