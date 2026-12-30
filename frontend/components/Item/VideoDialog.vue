<script setup lang="ts">
  import AttachmentInspector from "./AttachmentInspector.vue";
  import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { PreviewFormat } from "~/lib/attachments/preview-formats";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  const detected = ref<PreviewFormat | "cfb">("video");
  const video = reactive({
    attachmentId: "",
    itemId: "",
    title: "",
    filename: undefined as string | undefined,
    originalFilename: undefined as string | null | undefined,
    src: "",
    failed: false,
  });

  defineProps<{ readOnly?: boolean }>();
  const { opened, deleteAttachment, deletionPending } = useAttachmentViewerDeletion(DialogID.ItemVideo, () => video);
  const auth = useAuthContext();
  const prefs = useViewPreferences();
  watch(
    [() => auth.sessionVersion, () => prefs.value.collectionId],
    () => {
      if (activeDialog.value === DialogID.ItemVideo) closeDialog(DialogID.ItemVideo);
    },
    { flush: "sync" }
  );

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemVideo, params => {
      opened();
      video.attachmentId = params.attachmentId;
      video.itemId = params.itemId;
      video.title = params.title;
      video.filename = params.filename;
      video.originalFilename = params.originalFilename;
      video.src = api.authURL(`/entities/${params.itemId}/attachments/${params.attachmentId}`);
      video.failed = false;
      detected.value = "video";
    });

    onUnmounted(() => {
      cleanup();
      // Otherwise it stays the active dialog and reopens, empty, on the next page.
      closeDialog(DialogID.ItemVideo);
    });
  });
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemVideo">
    <DialogContent class="flex max-h-[90svh] w-[calc(100vw_-_1rem)] max-w-3xl flex-col gap-2 p-2 sm:p-4" disable-close>
      <div class="flex items-center gap-2">
        <DialogTitle class="min-w-0 flex-1 truncate">{{ video.title }}</DialogTitle>
        <DialogDescription class="sr-only">{{ $t("components.item.video_dialog.description") }}</DialogDescription>
        <a
          :class="buttonVariants({ variant: 'outline', size: 'icon' })"
          :href="video.src"
          :download="video.filename || video.title"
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
        <Button variant="outline" size="icon" :aria-label="$t('global.close')" @click="closeDialog(DialogID.ItemVideo)">
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <AttachmentInspector
        v-if="activeDialog === DialogID.ItemVideo && video.src"
        :key="video.src"
        :source="video.src"
        :title="video.title"
        :filename="video.filename"
        :original-filename="video.originalFilename"
        kind="video"
        :show-preview="video.failed || detected !== 'video'"
        @detected="detected = $event"
      />
      <p v-if="video.failed" role="alert" class="text-sm">{{ $t("components.item.video_dialog.cannot_play") }}</p>
      <!-- eslint-disable-next-line vuejs-accessibility/media-has-caption -->
      <video
        v-if="activeDialog === DialogID.ItemVideo && detected === 'video'"
        :key="video.src"
        :src="video.src"
        class="min-h-0 w-full rounded bg-black"
        controls
        playsinline
        preload="metadata"
        @error="video.failed = true"
      />
    </DialogContent>
  </Dialog>
</template>
