<template>
  <ul role="list" class="divide-y rounded-md border">
    <li
      v-for="attachment in attachments"
      :id="`attachment-${attachment.id}`"
      :key="attachment.id"
      class="flex flex-wrap items-center justify-between py-3 pl-3 pr-4 text-sm"
    >
      <template v-if="isExternalURLAttachment(attachment)">
        <div class="flex w-0 flex-1 items-center">
          <MdiLinkVariant class="size-5 shrink-0 text-foreground/50" aria-hidden="true" />
          <a
            class="ml-2 w-0 flex-1 truncate text-primary underline"
            :href="attachment.path"
            target="_blank"
            rel="noopener noreferrer"
          >
            {{ attachment.title }}
          </a>
        </div>
        <div class="ml-4 flex shrink-0 gap-2">
          <TooltipProvider :delay-duration="0">
            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  :class="buttonVariants({ size: 'icon' })"
                  :href="attachment.path"
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <MdiOpenInNew />
                </a>
              </TooltipTrigger>
              <TooltipContent> {{ $t("components.item.attachments_list.open_new_tab") }} </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      </template>
      <template v-else>
        <div class="flex w-0 flex-1 items-center">
          <MdiPaperclip class="size-5 shrink-0 text-foreground/50" aria-hidden="true" />
          <span class="ml-2 w-0 flex-1 truncate">
            {{ attachment.title }}
            <small
              v-if="attachmentFilename(attachment) !== attachment.title"
              class="block truncate text-muted-foreground"
              >{{ attachmentFilename(attachment) }}</small
            >
          </span>
        </div>
        <div class="ml-4 flex shrink-0 gap-2">
          <ItemDocumentPreviewButton :item-id="itemId" :attachment="attachment" />
          <TooltipProvider :delay-duration="0">
            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  :class="buttonVariants({ size: 'icon' })"
                  :href="attachmentURL(attachment.id)"
                  :download="attachmentFilename(attachment)"
                >
                  <MdiDownload />
                </a>
              </TooltipTrigger>
              <TooltipContent> {{ $t("components.item.attachments_list.download") }} </TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger as-child>
                <a :class="buttonVariants({ size: 'icon' })" :href="attachmentURL(attachment.id)" target="_blank">
                  <MdiOpenInNew />
                </a>
              </TooltipTrigger>
              <TooltipContent> {{ $t("components.item.attachments_list.open_new_tab") }} </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      </template>
      <slot name="uses" :file="attachment.id" />
    </li>
  </ul>
</template>

<script setup lang="ts">
  import { attachmentFilename } from "~/lib/attachments/organization";
  import ItemDocumentPreviewButton from "~/components/Item/DocumentPreviewButton.vue";
  import { isExternalURLAttachment } from "~/lib/attachments/media";
  import type { ItemAttachment } from "~~/lib/api/types/data-contracts";
  import MdiPaperclip from "~icons/mdi/paperclip";
  import MdiLinkVariant from "~icons/mdi/link-variant";
  import MdiDownload from "~icons/mdi/download";
  import MdiOpenInNew from "~icons/mdi/open-in-new";
  import { buttonVariants } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";

  const props = defineProps({
    attachments: {
      type: Object as () => ItemAttachment[],
      required: true,
    },
    itemId: {
      type: String,
      required: true,
    },
  });

  const api = useUserApi();

  function attachmentURL(attachmentId: string) {
    return api.authURL(`/entities/${props.itemId}/attachments/${attachmentId}`);
  }
</script>

<style scoped></style>
