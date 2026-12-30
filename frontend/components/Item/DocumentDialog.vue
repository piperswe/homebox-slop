<script setup lang="ts">
  import { definePreviewViewer } from "~/lib/attachments/async-viewer";
  import type { EmbeddedMetadata } from "~/decoders/parsers/metadata";
  import AttachmentInspector from "./AttachmentInspector.vue";
  import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID, type DialogParamsMap } from "~/components/ui/dialog-provider/utils";
  import { isPreviewImage, type PreviewFormat } from "~/lib/attachments/preview-formats";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";
  const PdfViewer = definePreviewViewer(() => import("./PdfViewer.vue"));
  const TextViewer = definePreviewViewer(() => import("./TextViewer.vue"));

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  const detected = ref<PreviewFormat | "cfb">();
  const pdfMetadata = shallowRef<EmbeddedMetadata>();
  const selected = reactive<DialogParamsMap[DialogID.ItemDocument] & { src: string }>({
    attachmentId: "",
    itemId: "",
    title: "",
    filename: undefined as string | undefined,
    originalFilename: undefined as string | null | undefined,
    src: "",
    kind: "pdf",
  });

  const nativePreview = computed(
    () => selected.kind === detected.value && (selected.kind === "pdf" || selected.kind === "text")
  );
  const autoPreview = computed(
    () => selected.kind !== "pdf" && selected.kind !== "text" && !isPreviewImage(selected.kind)
  );

  defineProps<{ readOnly?: boolean }>();
  const { opened, deleteAttachment, deletionPending } = useAttachmentViewerDeletion(
    DialogID.ItemDocument,
    () => selected
  );

  const auth = useAuthContext();
  const prefs = useViewPreferences();
  watch(
    [() => auth.sessionVersion, () => prefs.value.collectionId],
    () => {
      if (activeDialog.value === DialogID.ItemDocument) closeDialog(DialogID.ItemDocument);
    },
    { flush: "sync" }
  );

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemDocument, params => {
      opened();
      selected.attachmentId = params.attachmentId;
      selected.itemId = params.itemId;
      selected.title = params.title;
      selected.filename = params.filename;
      selected.originalFilename = params.originalFilename;
      selected.kind = params.kind;
      detected.value = undefined;
      pdfMetadata.value = undefined;
      selected.mimeType = params.mimeType;
      selected.thumbnailSrc =
        params.thumbnailSrc ??
        (params.thumbnailId ? api.authURL(`/entities/${params.itemId}/attachments/${params.thumbnailId}`) : undefined);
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
                : selected.kind === "text"
                  ? "components.item.text_viewer.description"
                  : "components.item.attachment_preview.description"
            )
          }}
        </DialogDescription>
        <a
          :class="buttonVariants({ variant: 'outline', size: 'icon' })"
          :href="selected.src"
          :download="selected.filename || selected.title"
          :aria-label="$t('global.download')"
        >
          <MdiDownload aria-hidden="true" />
        </a>
        <Button
          v-if="!readOnly"
          v-write-guard
          variant="destructive-outline"
          size="icon"
          :aria-label="$t('global.delete')"
          :disabled="deletionPending"
          @click="deleteAttachment"
        >
          <MdiDelete aria-hidden="true" />
        </Button>
        <Button
          variant="outline"
          size="icon"
          :aria-label="$t('global.close')"
          @click="closeDialog(DialogID.ItemDocument)"
        >
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <AttachmentInspector
        v-if="activeDialog === DialogID.ItemDocument && selected.src"
        :key="selected.src"
        :source="selected.src"
        :title="selected.title"
        :filename="selected.filename"
        :original-filename="selected.originalFilename"
        :kind="selected.kind"
        :mime-type="selected.mimeType"
        :thumbnail-src="selected.thumbnailSrc"
        :auto-raster="['heif', 'avif', 'jxl'].includes(selected.kind)"
        :auto-preview="autoPreview"
        :show-preview="detected !== undefined && !nativePreview"
        :open="selected.kind === 'binary'"
        :embedded-metadata="nativePreview ? pdfMetadata : undefined"
        @detected="detected = $event"
      />
      <PdfViewer
        v-if="activeDialog === DialogID.ItemDocument && nativePreview && selected.kind === 'pdf'"
        :key="selected.src"
        :src="selected.src"
        @metadata="pdfMetadata = $event"
      />
      <TextViewer
        v-else-if="activeDialog === DialogID.ItemDocument && nativePreview && selected.kind === 'text'"
        :key="selected.src"
        :src="selected.src"
      />
    </DialogContent>
  </Dialog>
</template>
