<script setup lang="ts">
  import type { EmbeddedMetadata } from "~/decoders/parsers/metadata";
  import { fmtFileDate } from "~/composables/use-formatters";

  defineProps<{ metadata: EmbeddedMetadata }>();

  const dates: (keyof EmbeddedMetadata)[] = ["created", "modified", "captured"];
</script>

<template>
  <details class="my-2 rounded-md border text-sm">
    <summary class="cursor-pointer px-3 py-2 font-medium">
      {{ $t("components.item.attachment_preview.embedded_metadata.title") }}
    </summary>
    <dl class="grid gap-x-4 gap-y-1 border-t px-3 py-2 sm:grid-cols-[auto_minmax(0,1fr)]">
      <template v-for="(value, key) in metadata" :key="key">
        <dt class="text-muted-foreground">
          {{ $t(`components.item.attachment_preview.embedded_metadata.fields.${key}`) }}
        </dt>
        <dd class="whitespace-pre-wrap break-words">
          {{ value && dates.includes(key) ? fmtFileDate(value) : value }}
        </dd>
      </template>
    </dl>
  </details>
</template>
