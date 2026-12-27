<script setup lang="ts">
  import { Dialog, DialogContent } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";

  const { closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  const image = reactive<{
    attachmentId: string;
    itemId: string;
    originalSrc: string;
    originalType?: string;
    thumbnailSrc?: string;
  }>({
    attachmentId: "",
    itemId: "",
    originalSrc: "",
  });

  const { opened, deleteAttachment, deletionPending } = useAttachmentViewerDeletion(DialogID.ItemImage, () => image);

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemImage, params => {
      opened();
      image.attachmentId = params.attachmentId;
      image.itemId = params.itemId;
      if (params.type === "preloaded") {
        image.originalSrc = params.originalSrc;
        image.originalType = params.originalType;
        image.thumbnailSrc = params.thumbnailSrc ?? params.originalSrc;
      } else if (params.type === "attachment") {
        image.originalSrc = api.authURL(`/entities/${params.itemId}/attachments/${params.attachmentId}`);
        image.originalType = params.mimeType;
        image.thumbnailSrc = params.thumbnailId
          ? api.authURL(`/entities/${params.itemId}/attachments/${params.thumbnailId}`)
          : image.originalSrc;
      }
    });

    onBeforeUnmount(() => {
      cleanup();
      if (image.attachmentId) closeDialog(DialogID.ItemImage);
      Object.assign(image, {
        attachmentId: "",
        itemId: "",
        originalSrc: "",
        originalType: undefined,
        thumbnailSrc: undefined,
      });
    });
  });
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemImage">
    <DialogContent
      class="max-h-[90svh] w-auto max-w-[min(calc(100vw_-_1rem),32rem)] border-transparent bg-transparent p-0 md:max-w-lg"
      disable-close
    >
      <picture>
        <source :srcset="image.originalSrc" :type="image.originalType" />
        <img
          :src="image.thumbnailSrc"
          alt="attachment image"
          class="min-w-64 max-w-[min(calc(100vw_-_1rem),32rem)] md:w-auto md:max-w-lg"
        />
      </picture>
      <Button
        v-write-guard
        variant="destructive"
        size="icon"
        class="absolute right-[84px] top-1"
        :aria-label="$t('global.delete')"
        :disabled="deletionPending"
        @click="deleteAttachment"
      >
        <MdiDelete aria-hidden="true" />
      </Button>
      <a
        :class="buttonVariants({ size: 'icon' })"
        :href="image.originalSrc"
        download
        class="absolute right-11 top-1"
        :aria-label="$t('global.download')"
      >
        <MdiDownload aria-hidden="true" />
      </a>
      <Button
        size="icon"
        class="absolute right-1 top-1"
        :aria-label="$t('global.close')"
        @click="
          closeDialog(DialogID.ItemImage);
          image.originalSrc = '';
        "
      >
        <MdiClose />
      </Button>
    </DialogContent>
  </Dialog>
</template>
