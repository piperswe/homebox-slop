<script setup lang="ts">
  import AttachmentInspector from "./AttachmentInspector.vue";
  import { Dialog, DialogContent, DialogTitle, DialogDescription } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  const image = reactive<{
    attachmentId: string;
    title: string;
    filename?: string;
    originalFilename?: string | null;
    fallback: boolean;
    failed: boolean;
    decoded: boolean;
    itemId: string;
    originalSrc: string;
    originalType?: string;
    thumbnailSrc?: string;
  }>({
    attachmentId: "",
    title: "",
    fallback: false,
    failed: false,
    decoded: false,
    itemId: "",
    originalSrc: "",
  });

  defineProps<{ readOnly?: boolean }>();
  const { opened, deleteAttachment, deletionPending } = useAttachmentViewerDeletion(DialogID.ItemImage, () => image);

  const auth = useAuthContext();
  const prefs = useViewPreferences();
  watch(
    [() => auth.sessionVersion, () => prefs.value.collectionId],
    () => {
      if (activeDialog.value === DialogID.ItemImage) closeDialog(DialogID.ItemImage);
    },
    { flush: "sync" }
  );

  function unavailable() {
    if (!image.fallback && image.thumbnailSrc && image.originalSrc !== image.thumbnailSrc) image.fallback = true;
    else image.failed = true;
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemImage, params => {
      opened();
      image.title = params.title ?? "";
      image.filename = params.filename;
      image.originalFilename = params.originalFilename;
      image.fallback = false;
      image.failed = false;
      image.decoded = false;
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

  // Always in view. The buttons under a large picture can lie below the edge of a low screen.
  const closeButton = useTemplateRef<InstanceType<typeof Button>>("closeButton");
  function startOnClose(event: Event) {
    event.preventDefault();
    (closeButton.value?.$el as HTMLElement | undefined)?.focus();
  }
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemImage">
    <DialogContent
      class="max-h-[90svh] w-auto min-w-[min(calc(100vw_-_1rem),16rem)] max-w-[min(calc(100vw_-_1rem),32rem)] grid-cols-[minmax(0,1fr)] overflow-auto border-transparent bg-transparent p-0"
      disable-close
      @open-auto-focus="startOnClose"
    >
      <DialogTitle class="sr-only">{{ image.title || $t("items.photo") }}</DialogTitle>
      <DialogDescription class="sr-only">{{ $t("components.item.attachment_preview.description") }}</DialogDescription>
      <img
        v-if="activeDialog === DialogID.ItemImage && !image.failed && !image.decoded"
        :key="image.originalSrc"
        :src="image.fallback ? image.thumbnailSrc : image.originalSrc"
        :alt="image.title || $t('items.photo')"
        class="max-h-[74svh] min-w-0 max-w-full justify-self-center object-contain"
        @error="unavailable"
      />
      <div v-if="activeDialog === DialogID.ItemImage && image.originalSrc" class="min-w-0 rounded bg-background p-2">
        <AttachmentInspector
          :key="image.originalSrc"
          :source="image.originalSrc"
          :title="image.title"
          :filename="image.filename"
          :original-filename="image.originalFilename"
          :mime-type="image.originalType"
          :kind="image.failed ? 'binary' : 'image'"
          :show-preview="image.fallback || image.failed"
          @image-decoded="image.decoded = true"
        />
      </div>
      <!-- A row of its own, so that it covers neither the picture nor the buttons of the inspector. It
           comes last for the keyboard, which starts at the file. -->
      <div class="order-first flex gap-1 justify-self-end p-1">
        <a
          :class="buttonVariants({ variant: 'outline', size: 'icon' })"
          :href="image.originalSrc"
          :download="image.filename || image.title"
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
          ref="closeButton"
          variant="outline"
          size="icon"
          :aria-label="$t('global.close')"
          @click="
            closeDialog(DialogID.ItemImage);
            image.originalSrc = '';
          "
        >
          <MdiClose />
        </Button>
      </div>
    </DialogContent>
  </Dialog>
</template>
