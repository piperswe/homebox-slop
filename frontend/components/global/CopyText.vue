<template>
  <TooltipProvider :delay-duration="0">
    <Tooltip>
      <TooltipTrigger as-child>
        <Button
          size="icon"
          variant="outline"
          class="relative"
          :aria-label="tooltip || $t('components.global.copy_text.copy')"
          :disabled="copying"
          @click="copyText"
        >
          <div
            :data-copied="copied"
            class="group absolute inset-0 flex items-center justify-center transition-transform duration-300 data-[copied=true]:rotate-[360deg]"
          >
            <MdiContentCopy
              class="group-data-[copied=true]:hidden"
              :style="{
                height: `${iconSize}px`,
                width: `${iconSize}px`,
              }"
            />
            <MdiClipboard
              class="hidden group-data-[copied=true]:block"
              :style="{
                height: `${iconSize}px`,
                width: `${iconSize}px`,
              }"
            />
          </div>
        </Button>
      </TooltipTrigger>
      <TooltipContent v-if="tooltip">
        {{ tooltip }}
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>

  <AlertDialog v-model:open="copyError">
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle class="space-y-2">
          {{ $t("components.global.copy_text.failed_to_copy") }}
          {{ insecureContext ? $t("components.global.copy_text.https_required") : "" }}
        </AlertDialogTitle>
        <AlertDialogDescription class="text-sm">
          {{ $t("components.global.copy_text.learn_more") }}
          <a
            href="https://homebox.software/en/user-guide/tips-tricks.html#copy-to-clipboard"
            class="text-primary hover:underline"
            target="_blank"
            rel="noopener"
          >
            {{ $t("components.global.copy_text.documentation") }}
          </a>
        </AlertDialogDescription>
      </AlertDialogHeader>
      <AlertDialogFooter>
        <AlertDialogAction>{{ $t("components.global.copy_text.continue") }}</AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<script setup lang="ts">
  import MdiContentCopy from "~icons/mdi/content-copy";
  import MdiClipboard from "~icons/mdi/clipboard";
  import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
  } from "@/components/ui/alert-dialog";
  import { Button } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";

  const props = defineProps({
    text: {
      type: String as () => string,
      default: "",
    },
    iconSize: {
      type: Number as () => number,
      default: 20,
    },
    tooltip: {
      type: String as () => string,
      default: "",
    },
  });

  const copied = ref(false);
  const copyError = ref(false);
  const copying = ref(false);
  const insecureContext = ref(false);
  const { start: clearCopied, stop: stopCopiedTimer } = useTimeoutFn(() => (copied.value = false), 1000, {
    immediate: false,
  });

  function copyWithSelection(text: string): boolean {
    const field = document.createElement("textarea");
    const focused = document.activeElement;
    field.value = text;
    field.readOnly = true;
    field.style.cssText = "position:fixed;left:-9999px";
    document.body.append(field);
    try {
      field.select();
      return document.execCommand("copy");
    } finally {
      field.remove();
      if (focused instanceof HTMLElement) focused.focus();
    }
  }

  async function copyText() {
    if (copying.value) return;
    copying.value = true;
    stopCopiedTimer();
    copied.value = false;
    copyError.value = false;
    try {
      if (navigator.clipboard?.writeText) {
        try {
          await navigator.clipboard.writeText(props.text);
          copied.value = true;
        } catch {
          copied.value = copyWithSelection(props.text);
        }
      } else {
        copied.value = copyWithSelection(props.text);
      }
    } catch {
      copied.value = false;
    } finally {
      copying.value = false;
    }
    if (copied.value) {
      clearCopied();
    } else {
      insecureContext.value = !window.isSecureContext;
      copyError.value = true;
    }
  }
</script>
