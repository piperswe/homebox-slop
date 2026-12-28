<script setup lang="ts">
  import { readTextPreview } from "~/lib/attachments/text-preview";

  const props = defineProps<{ src: string }>();
  const preview = ref<Awaited<ReturnType<typeof readTextPreview>>>();
  const failed = ref(false);
  const controller = new AbortController();

  onMounted(async () => {
    try {
      const response = await fetch(props.src, {
        mode: "same-origin",
        redirect: "error",
        signal: controller.signal,
      });
      if (!response.ok || !response.headers.has("Content-Disposition") || !response.body) {
        await response.body?.cancel();
        throw new Error("Attachment unavailable");
      }
      preview.value = await readTextPreview(response.body);
    } catch {
      if (!controller.signal.aborted) failed.value = true;
    }
  });

  onBeforeUnmount(() => controller.abort());
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-2">
    <p v-if="failed" role="alert" class="text-sm">{{ $t("components.item.text_viewer.load_failed") }}</p>
    <p v-else-if="!preview" role="status" class="text-sm">{{ $t("components.item.text_viewer.loading") }}</p>
    <p v-else-if="!preview.text" class="text-sm">{{ $t("components.item.text_viewer.empty") }}</p>
    <template v-else>
      <p v-if="preview.truncated" role="status" class="text-sm text-muted-foreground">
        {{ $t("components.item.text_viewer.truncated") }}
      </p>
      <pre
        tabindex="0"
        class="min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-words rounded-md border bg-muted/30 p-3 text-sm"
        v-text="preview.text"
      />
    </template>
  </div>
</template>
