<script setup lang="ts">
  import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import PdfViewer from "~/components/Item/PdfViewer.vue";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";

  const { closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  const pdf = reactive({ attachmentId: "", itemId: "", title: "", src: "" });

  const { opened, deleteAttachment, deletionPending } = useAttachmentViewerDeletion(DialogID.ItemPdf, () => pdf);

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemPdf, params => {
      opened();
      pdf.attachmentId = params.attachmentId;
      pdf.itemId = params.itemId;
      pdf.title = params.title;
      pdf.src = api.authURL(`/entities/${params.itemId}/attachments/${params.attachmentId}`);
    });

    onBeforeUnmount(() => {
      cleanup();
      if (pdf.attachmentId) closeDialog(DialogID.ItemPdf);
      Object.assign(pdf, { attachmentId: "", itemId: "", title: "", src: "" });
    });
  });
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemPdf">
    <DialogContent class="flex h-[90svh] w-[calc(100vw_-_1rem)] max-w-4xl flex-col gap-2 p-2 sm:p-4" disable-close>
      <div class="flex items-center gap-2">
        <DialogTitle class="min-w-0 flex-1 truncate">{{ pdf.title }}</DialogTitle>
        <DialogDescription class="sr-only">{{ $t("components.item.pdf_viewer.description") }}</DialogDescription>
        <Button
          v-write-guard
          variant="destructive"
          size="icon"
          :aria-label="$t('global.delete')"
          :disabled="deletionPending"
          @click="deleteAttachment"
        >
          <MdiDelete aria-hidden="true" />
        </Button>
        <a
          :class="buttonVariants({ size: 'icon' })"
          :href="pdf.src"
          :download="pdf.title"
          :aria-label="$t('global.download')"
        >
          <MdiDownload aria-hidden="true" />
        </a>
        <Button size="icon" :aria-label="$t('global.close')" @click="closeDialog(DialogID.ItemPdf)">
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <PdfViewer :key="pdf.src" :src="pdf.src" />
    </DialogContent>
  </Dialog>
</template>
