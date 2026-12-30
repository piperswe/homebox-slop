<template>
  <Button
    v-if="supported"
    type="button"
    variant="outline"
    data-testid="paste-image-button"
    :disabled="busy"
    @click.prevent="paste"
  >
    <MdiContentPaste class="mr-1 size-5" />
    {{ $t("global.paste_image") }}
  </Button>
</template>

<script setup lang="ts">
  import { ref } from "vue";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "~/components/ui/button";
  import MdiContentPaste from "~icons/mdi/content-paste";

  const props = defineProps<{
    /**
     * Called when the button is pressed; what it returns gets the images, or null when there are
     * none. Unlike the event, it is also told when the button is gone by then.
     */
    receive?: () => (files: File[] | null) => void;
  }>();
  const emit = defineEmits<{
    (e: "paste", files: File[]): void;
  }>();

  const { t } = useI18n();

  // Where the async clipboard API is missing, Ctrl+V is still the way in - hide the
  // button rather than offer something that can only fail.
  const supported = canReadClipboardImages();

  const busy = ref(false);

  async function paste() {
    if (busy.value) return;
    busy.value = true;
    const deliver = props.receive?.();
    let images: File[];

    try {
      images = await readClipboardImages();
    } catch {
      toast.error(t("items.toast.clipboard_read_failed"));
      deliver?.(null);
      return;
    } finally {
      busy.value = false;
    }

    if (images.length === 0) {
      toast.error(t("items.toast.no_image_in_clipboard"));
      deliver?.(null);
      return;
    }

    deliver?.(images);
    emit("paste", images);
  }
</script>
