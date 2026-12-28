<script setup lang="ts">
  import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID, type DialogParamsMap } from "~/components/ui/dialog-provider/utils";
  import PdfViewer from "~/components/Item/PdfViewer.vue";
  import TextViewer from "~/components/Item/TextViewer.vue";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  const selected = reactive<DialogParamsMap[DialogID.ItemDocument] & { src: string }>({
    attachmentId: "",
    itemId: "",
    title: "",
    src: "",
    kind: "pdf",
  });

  const { opened, deleteAttachment, deletionPending } = useAttachmentViewerDeletion(
    DialogID.ItemDocument,
    () => selected
  );

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemDocument, params => {
      opened();
      selected.attachmentId = params.attachmentId;
      selected.itemId = params.itemId;
      selected.title = params.title;
      selected.kind = params.kind;
      selected.src = api.authURL(`/entities/${params.itemId}/attachments/${params.attachmentId}`);
    });

    onBeforeUnmount(() => {
      cleanup();
      if (selected.attachmentId) closeDialog(DialogID.ItemDocument);
      Object.assign(selected, { attachmentId: "", itemId: "", title: "", src: "" });
    });
  });
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemDocument">
    <DialogContent class="flex h-[90svh] w-[calc(100vw_-_1rem)] max-w-4xl flex-col gap-2 p-2 sm:p-4" disable-close>
      <div class="flex items-center gap-2">
        <DialogTitle class="min-w-0 flex-1 truncate">{{ selected.title }}</DialogTitle>
        <DialogDescription class="sr-only">
          {{
            $t(
              selected.kind === "pdf"
                ? "components.item.pdf_viewer.description"
                : "components.item.text_viewer.description"
            )
          }}
        </DialogDescription>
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
          :href="selected.src"
          :download="selected.title"
          :aria-label="$t('global.download')"
        >
          <MdiDownload aria-hidden="true" />
        </a>
        <Button size="icon" :aria-label="$t('global.close')" @click="closeDialog(DialogID.ItemDocument)">
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <PdfViewer v-if="selected.kind === 'pdf'" :key="selected.src" :src="selected.src" />
      <TextViewer
        v-else-if="activeDialog === DialogID.ItemDocument && selected.src"
        :key="selected.src"
        :src="selected.src"
      />
    </DialogContent>
  </Dialog>
</template>
