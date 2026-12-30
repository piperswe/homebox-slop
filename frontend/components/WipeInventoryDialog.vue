<template>
  <AlertDialog :open="dialog" @update:open="handleOpenChange">
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle>{{ $t("tools.actions_set.wipe_inventory") }} — {{ collectionName }}</AlertDialogTitle>
        <AlertDialogDescription>
          {{ $t("tools.actions_set.wipe_inventory_confirm") }}
        </AlertDialogDescription>
      </AlertDialogHeader>

      <div class="space-y-2">
        <div class="flex items-center space-x-2">
          <Checkbox id="wipe-tags-checkbox" v-model="wipeTags" />
          <label for="wipe-tags-checkbox" class="cursor-pointer text-sm font-medium">
            {{ $t("tools.actions_set.wipe_inventory_tags") }}
          </label>
        </div>

        <div class="flex items-center space-x-2">
          <Checkbox id="wipe-locations-checkbox" v-model="wipeLocations" />
          <label for="wipe-locations-checkbox" class="cursor-pointer text-sm font-medium">
            {{ $t("tools.actions_set.wipe_inventory_locations") }}
          </label>
        </div>

        <div class="flex items-center space-x-2">
          <Checkbox id="wipe-maintenance-checkbox" v-model="wipeMaintenance" />
          <label for="wipe-maintenance-checkbox" class="cursor-pointer text-sm font-medium">
            {{ $t("tools.actions_set.wipe_inventory_maintenance") }}
          </label>
        </div>
      </div>

      <p class="text-sm text-foreground/90">
        {{ $t("tools.actions_set.wipe_inventory_note") }}
      </p>
      <form id="wipe-inventory-form" @submit.prevent="confirm">
        <FormTextField
          v-model="typedName"
          :label="$t('tools.actions_set.wipe_inventory_type', { name: collectionName })"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
        />
      </form>

      <AlertDialogFooter>
        <AlertDialogCancel @click="close">
          {{ $t("global.cancel") }}
        </AlertDialogCancel>
        <Button variant="destructive" type="submit" form="wipe-inventory-form" :disabled="!nameMatches">
          {{ $t("tools.actions_set.wipe_inventory_button") }}
        </Button>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<script setup lang="ts">
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { useDialog } from "~/components/ui/dialog-provider";
  import {
    AlertDialog,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
  } from "@/components/ui/alert-dialog";
  import { Button } from "@/components/ui/button";
  import FormTextField from "~/components/Form/TextField.vue";
  import { Checkbox } from "@/components/ui/checkbox";

  const { activeDialog, registerOpenDialogCallback, closeDialog, addAlert, removeAlert } = useDialog();

  const dialog = ref(false);
  const wipeTags = ref(false);
  const wipeLocations = ref(false);
  const wipeMaintenance = ref(false);
  const isConfirming = ref(false);

  const collectionName = ref("");
  const typedName = ref("");
  const nameMatches = computed(() => !!collectionName.value && typedName.value.trim() === collectionName.value.trim());
  const prefs = useViewPreferences();
  const { selectedId } = useCollections();
  watch(
    [selectedId, () => prefs.value.collectionId],
    () => {
      if (dialog.value) close();
    },
    { flush: "sync" }
  );

  // The page that asked may take its question back.
  watch(activeDialog, active => {
    if (active !== DialogID.WipeInventory) dialog.value = false;
  });

  registerOpenDialogCallback(DialogID.WipeInventory, params => {
    collectionName.value = params.name;
    typedName.value = "";
    dialog.value = true;
    wipeTags.value = false;
    wipeLocations.value = false;
    wipeMaintenance.value = false;
    isConfirming.value = false;
  });

  watch(
    dialog,
    val => {
      if (val) {
        addAlert("wipe-inventory-dialog");
      } else {
        removeAlert("wipe-inventory-dialog");
      }
    },
    { immediate: true }
  );

  function handleOpenChange(open: boolean) {
    if (!open && !isConfirming.value) {
      close();
    }
  }

  function close() {
    dialog.value = false;
    closeDialog(DialogID.WipeInventory, undefined);
  }

  function confirm() {
    if (!nameMatches.value) return;
    isConfirming.value = true;
    const result = {
      wipeTags: wipeTags.value,
      wipeLocations: wipeLocations.value,
      wipeMaintenance: wipeMaintenance.value,
    };
    closeDialog(DialogID.WipeInventory, result);
    dialog.value = false;
    isConfirming.value = false;
  }
</script>
