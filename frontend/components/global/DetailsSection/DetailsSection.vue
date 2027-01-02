<template>
  <div class="border-t px-4 py-5 sm:p-0">
    <dl class="sm:divide-y">
      <div
        v-for="{ detail, key, url, rawText } in rows"
        :key="key"
        class="py-4 sm:grid sm:grid-cols-3 sm:items-baseline sm:gap-4 sm:px-6"
      >
        <dt class="text-sm font-medium">
          {{ detail.literalName ? detail.name : $t(detail.name) }}
        </dt>
        <dd class="min-w-0 text-start text-sm sm:col-span-2">
          <slot :name="detail.slot ?? ''" v-bind="{ detail }">
            <DateTime
              v-if="detail.type == 'date'"
              :date="detail.text"
              :datetime-type="detail.date ? 'date' : 'datetime'"
            />
            <Currency v-else-if="detail.type == 'currency'" :amount="detail.text" />
            <template v-else-if="detail.type === 'link'">
              <TooltipProvider :delay-duration="0">
                <Tooltip>
                  <TooltipTrigger as-child>
                    <a
                      :href="detail.href"
                      target="_blank"
                      rel="noopener noreferrer"
                      :class="badgeVariants()"
                      class="gap-1"
                    >
                      <MdiOpenInNew />
                      {{ detail.text }}
                    </a>
                  </TooltipTrigger>
                  <TooltipContent>
                    {{ detail.href }}
                  </TooltipContent>
                </Tooltip>
              </TooltipProvider>
            </template>
            <span
              v-else-if="detail.field === 'estimatedMarketValueJustification'"
              class="whitespace-pre-line [overflow-wrap:anywhere]"
              >{{ detail.text }}</span
            >
            <template v-else-if="detail.type === 'markdown'">
              <ClientOnly>
                <!-- eslint-disable-next-line tailwindcss/no-custom-classname -->
                <div class="markdown-container w-full overflow-hidden break-words">
                  <Markdown :source="detail.text" />
                </div>
              </ClientOnly>
            </template>
            <template v-else>
              <span class="flex w-full items-center break-words">
                <a
                  v-if="url?.isUrl"
                  :href="url.url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="overflow-hidden break-all text-primary underline hover:text-primary/80"
                  >{{ url.text || url.url }}</a
                >
                <span v-else class="overflow-hidden break-all">{{ detail.text }}</span>
                <span v-if="detail.copyable" class="ml-4 flex shrink-0">
                  <CopyText v-if="rawText" :text="rawText" :icon-size="16" />
                </span>
              </span>
            </template>
          </slot>
        </dd>
      </div>
    </dl>
  </div>
</template>

<script setup lang="ts">
  import type { Details } from "./types";
  import MdiOpenInNew from "~icons/mdi/open-in-new";
  import { badgeVariants } from "~/components/ui/badge";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import DateTime from "@/components/global/DateTime.vue";
  import Currency from "@/components/global/Currency.vue";
  import Markdown from "@/components/global/Markdown.vue";
  import CopyText from "@/components/global/CopyText.vue";

  const props = defineProps<{ details: Details }>();
  const rows = computed(() => {
    const ids = new Set<string>();
    return props.details.map((detail, index) => {
      const key = detail.id && !ids.has(detail.id) ? `id:${detail.id}` : `row:${index}:${detail.name}`;
      if (detail.id) ids.add(detail.id);
      const rawText = String(detail.text ?? "");
      const url = detail.type === undefined || detail.type === "text" ? maybeUrl(rawText) : undefined;
      return { detail, key, url, rawText };
    });
  });
</script>

<style scoped>
  .markdown-container {
    width: 100%;
    overflow-wrap: break-word;
    word-wrap: break-word;

    :deep(table) {
      table-layout: fixed;
      width: 100%;
    }

    :deep(:is(td, th)) {
      word-break: break-word;
      overflow-wrap: break-word;
      max-width: 100%;
    }

    :deep(:is(pre, code)) {
      white-space: pre-wrap;
      word-break: break-all;
      overflow-x: auto;
    }

    :deep(img) {
      max-width: 100%;
      height: auto;
    }

    :deep(:is(h1, h2, h3, h4, h5, h6)) {
      word-break: break-word;
      overflow-wrap: break-word;
    }

    :deep(blockquote) {
      overflow-wrap: break-word;
      word-break: break-word;
    }

    :deep(:is(a, strong, em)) {
      word-break: break-all;
      overflow-wrap: break-word;
    }
  }
</style>
