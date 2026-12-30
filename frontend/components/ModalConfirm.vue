<template>
  <AlertDialog :open="isRevealed">
    <AlertDialogContent @escape-key-down.prevent="cancel(false)" @close-auto-focus="returnFocus">
      <AlertDialogHeader class="min-w-0">
        <AlertDialogTitle>{{ options.title }}</AlertDialogTitle>
        <AlertDialogDescription>{{ options.message }}</AlertDialogDescription>
        <div v-if="options.href">
          <a :href="options.href" target="_blank" rel="noopener noreferrer" class="break-all text-sm underline">
            {{ options.linkLabel || options.href }}
          </a>
        </div>
      </AlertDialogHeader>
      <AlertDialogFooter v-if="options.alert">
        <!-- The dialog focuses its cancel button when it opens. -->
        <AlertDialogCancel ref="safeButton" variant="default" @click="cancel(false)">{{
          $t("global.ok")
        }}</AlertDialogCancel>
      </AlertDialogFooter>
      <AlertDialogFooter v-else class="min-w-0">
        <AlertDialogCancel ref="safeButton" @click="cancel(false)">
          {{ options.cancelLabel || $t("global.cancel") }}
        </AlertDialogCancel>
        <AlertDialogAction
          :class="[buttonVariants({ variant: options.tone }), 'h-auto min-h-9 whitespace-normal']"
          @click="confirm(true)"
        >
          {{ options.confirmLabel || options.title }}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<script setup lang="ts">
  import type { ComponentPublicInstance } from "vue";
  import { useDialog } from "./ui/dialog-provider";
  import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
  } from "@/components/ui/alert-dialog";
  import { buttonVariants } from "@/components/ui/button";

  const { options, isRevealed, confirm, cancel } = useConfirm();
  const { addAlert, removeAlert } = useDialog();

  let registered = false;
  function register(open: boolean) {
    if (open === registered) return;
    registered = open;
    if (open) addAlert("confirm-modal");
    else removeAlert("confirm-modal");
  }
  // The dialog only moves focus when it mounts. A request that arrives while the last one is still
  // closing reuses the mounted dialog, and would leave focus on the button that was just pressed.
  const safeButton = ref<ComponentPublicInstance>();
  watch(options, async () => {
    if (!safeButton.value) return;
    await nextTick();
    (safeButton.value?.$el as HTMLElement | undefined)?.focus();
  });

  // A question asked from a menu outlives the entry that asked it, so the focus goes back to the
  // button of that menu.
  let menuButton: HTMLElement | null = null;
  watch(
    isRevealed,
    open => {
      // The next of several questions keeps the button of the first.
      if (!open || document.activeElement?.closest('[role="alertdialog"]')) return;
      const menu = document.activeElement?.closest('[role="menu"]');
      menuButton = document.getElementById(menu?.getAttribute("aria-labelledby") ?? "");
    },
    { flush: "sync" }
  );
  function returnFocus(event: Event) {
    if (!menuButton?.isConnected) return;
    event.preventDefault();
    menuButton.focus();
  }

  watch(isRevealed, register, { immediate: true });
  onBeforeUnmount(() => register(false));
</script>
