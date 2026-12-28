<template>
  <AlertDialog
    :open="isRevealed"
    @update:open="
      open => {
        if (!open && isRevealed) cancel(false);
      }
    "
  >
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle>{{ $t("global.confirm") }}</AlertDialogTitle>
        <AlertDialogDescription>
          {{ text || $t("global.delete_confirm") }}
        </AlertDialogDescription>
        <div v-if="href && href !== ''">
          <a :href="href" target="_blank" rel="noopener noreferrer" class="break-all text-sm text-primary underline">
            {{ href }}
          </a>
        </div>
      </AlertDialogHeader>
      <AlertDialogFooter>
        <AlertDialogCancel @click="cancel(false)">
          {{ $t("global.cancel") }}
        </AlertDialogCancel>
        <AlertDialogAction @click="confirm(true)">
          {{ $t("global.confirm") }}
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

  const { text, href, isRevealed, confirm, cancel } = useConfirm();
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
