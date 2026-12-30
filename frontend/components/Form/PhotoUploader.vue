<template>
  <div class="w-full">
    <div class="flex w-full flex-col gap-1.5">
      <Label for="photo-uploader" class="flex w-full px-1">
        {{ label }}
      </Label>

      <div class="flex gap-2">
        <!-- The file input is stacked on top of the button and is the real click target -->
        <div class="relative inline-block grow">
          <Button
            type="button"
            variant="outline"
            class="w-full"
            aria-hidden="true"
            tabindex="-1"
            @click.prevent="openFilePicker"
          >
            {{ buttonLabel }}
          </Button>
          <input
            id="photo-uploader"
            ref="fileInput"
            class="absolute left-0 top-0 size-full cursor-pointer opacity-0"
            type="file"
            accept="image/png,image/jpeg,image/gif,image/avif,image/webp,android/force-camera-workaround"
            multiple
            @change="onFilesSelected"
          />
        </div>
        <PasteImageButton @start="startPaste" @paste="readPhotos($event, pasting)" @fail="pasting?.(null)" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";
  import { useI18n } from "vue-i18n";
  import { Label } from "~/components/ui/label";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { toast } from "~/components/ui/sonner";
  import { createSerialQueue } from "~/lib/serial-queue";
  import { Button } from "~/components/ui/button";
  import PasteImageButton from "~/components/Form/PasteImageButton.vue";
  import { filesToPhotoPreviews, type PhotoPreview } from "./photo-uploader";

  type Deliver = (photos: PhotoPreview[] | null) => void;

  const props = withDefaults(
    defineProps<{
      label?: string;
      buttonLabel?: string;
      existingCount?: number;
      /** Called when photos were chosen; what it returns gets them once they are read, or null. */
      receive: () => Deliver;
    }>(),
    {
      label: undefined,
      buttonLabel: undefined,
      existingCount: 0,
    }
  );

  const { t } = useI18n();
  const fileInput = ref<HTMLInputElement | null>(null);

  // Some translations end with a picture of a camera, as English once did.
  const label = computed(() =>
    (props.label || t("components.entity.create_modal.item_photo")).replace(/\s*\p{Extended_Pictographic}\uFE0F?$/u, "")
  );
  const buttonLabel = computed(() => props.buttonLabel || t("components.entity.create_modal.upload_photos"));

  const { activeDialog, activeAlerts } = useDialog();
  usePasteImage(
    files => void readPhotos(files),
    () => activeDialog.value === DialogID.CreateEntity && activeAlerts.value.length === 0
  );

  function openFilePicker() {
    fileInput.value?.click();
  }

  const queue = createSerialQueue();
  // Who gets the photos of the button, from the moment it was pressed.
  let pasting: Deliver | undefined;

  function startPaste() {
    pasting = props.receive();
  }

  function readPhotos(files: FileList | File[], deliver?: Deliver) {
    const selected = Array.from(files);
    if (selected.length === 0) return;
    deliver ??= props.receive();
    return queue.run(async () => {
      try {
        const photos = await filesToPhotoPreviews(selected, 1);
        if (props.existingCount === 0 && photos[0]) photos[0].primary = true;
        deliver?.(photos);
        await nextTick();
      } catch {
        deliver?.(null);
        toast.error(t("components.entity.create_modal.toast.some_photos_failed", { count: selected.length }));
      }
    });
  }

  function onFilesSelected(event: Event) {
    const input = event.target as HTMLInputElement;
    const selected = Array.from(input.files ?? []);
    input.value = "";
    void readPhotos(selected);
  }
</script>
