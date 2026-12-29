<template>
  <AlertDialog :open="isRevealed">
    <AlertDialogContent @escape-key-down.prevent="cancel(false)">
      <AlertDialogHeader>
        <AlertDialogTitle>{{ options.title }}</AlertDialogTitle>
        <AlertDialogDescription>{{ options.message }}</AlertDialogDescription>
        <div v-if="options.href">
          <a
            :href="options.href"
            target="_blank"
            rel="noopener noreferrer"
            class="break-all text-sm text-primary underline"
          >
            {{ options.linkLabel || options.href }}
          </a>
        </div>
      </AlertDialogHeader>
      <AlertDialogFooter v-if="options.alert">
        <!-- The dialog focuses its cancel button when it opens. -->
        <AlertDialogCancel variant="default" @click="cancel(false)">{{ $t("global.ok") }}</AlertDialogCancel>
      </AlertDialogFooter>
      <AlertDialogFooter v-else>
        <AlertDialogCancel @click="cancel(false)">
          {{ options.cancelLabel || $t("global.cancel") }}
        </AlertDialogCancel>
        <AlertDialogAction :class="buttonVariants({ variant: options.tone })" @click="confirm(true)">
          {{ options.confirmLabel || options.title }}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<script setup lang="ts">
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
  watch(isRevealed, register, { immediate: true });
  onBeforeUnmount(() => register(false));
</script>
