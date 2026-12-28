<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { formatBytes } from "~/lib/format-bytes";
  import { isExternalURLAttachment } from "~/lib/attachments/media";
  import { attachmentFilename } from "~/lib/attachments/organization";
  import { formatLocale } from "~/lib/format-locale";

  const props = defineProps<{
    attachment: {
      title: string;
      filename?: string | null;
      legacyFilename?: string | null;
      mimeType?: string;
      path?: string;
      size?: number | null;
    };
  }>();

  const { locale } = useI18n();
  const filename = computed(() => {
    const name = attachmentFilename(props.attachment);
    return name === props.attachment.title ? undefined : name;
  });
  const size = computed(() => {
    const bytes = props.attachment.size;
    return bytes == null || bytes < 0 || !Number.isFinite(bytes) || isExternalURLAttachment(props.attachment)
      ? undefined
      : formatBytes(bytes, formatLocale(locale.value));
  });
</script>

<template>
  <span v-if="filename || size" class="flex min-w-0 gap-x-2 text-xs text-muted-foreground">
    <span v-if="filename" class="min-w-0 truncate" :title="filename">{{ filename }}</span>
    <span v-if="size" class="shrink-0 tabular-nums">{{ size }}</span>
  </span>
</template>
