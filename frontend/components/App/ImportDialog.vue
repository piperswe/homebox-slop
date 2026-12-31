<template>
  <Dialog :dialog-id="DialogID.Import">
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{{ $t("components.app.import_dialog.title") }}</DialogTitle>
        <DialogDescription> {{ $t("components.app.import_dialog.description") }} </DialogDescription>
      </DialogHeader>

      <div class="flex gap-2 rounded bg-destructive p-2 text-destructive-foreground shadow-lg">
        <svg
          xmlns="http://www.w3.org/2000/svg"
          class="mb-auto size-6 shrink-0 stroke-current"
          fill="none"
          viewBox="0 0 24 24"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"
          />
        </svg>
        <span class="text-sm">
          {{ $t("components.app.import_dialog.change_warning") }}
        </span>
      </div>

      <form class="flex flex-col gap-4" @submit.prevent="submitCsvFile">
        <Input :key="filePickerGeneration" type="file" accept=".csv,.tsv" :disabled="importLoading" @change="setFile" />

        <DialogFooter>
          <Button type="submit" :disabled="!importCsv || importLoading">
            {{ $t("tools.import_export_set.import_button") }}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID, useDialog } from "@/components/ui/dialog-provider/utils";
  import { toast } from "@/components/ui/sonner";
  import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
  } from "@/components/ui/dialog";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  const { t } = useI18n();
  const { activeDialog, closeDialog } = useDialog();

  // The CSV goes into the collection that is on screen, never into a default one.
  const { selectedCollection } = useCollections();
  const prefs = useViewPreferences();
  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const collectionId = computed(() =>
    selectedCollection.value?.id === prefs.value.collectionId ? selectedCollection.value?.id : undefined
  );

  const importCsv = ref<File | undefined>(undefined);
  const importLoading = ref(false);
  const filePickerGeneration = ref(0);
  let generation = 0;
  watch(
    activeDialog,
    (current, previous) => {
      if (current !== DialogID.Import && previous !== DialogID.Import) return;
      generation++;
      importCsv.value = undefined;
      importLoading.value = false;
      filePickerGeneration.value++;
    },
    { flush: "sync" }
  );

  // A file picked for one collection does not go into the next.
  watch(collectionId, () => {
    if (activeDialog.value === DialogID.Import) closeDialog(DialogID.Import);
  });

  onBeforeUnmount(() => {
    closeDialog(DialogID.Import);
    generation++;
  });

  function setFile(e: Event) {
    const result = e.target as HTMLInputElement;
    importCsv.value = result.files?.[0];
  }

  async function submitCsvFile() {
    if (importLoading.value) return;
    if (!importCsv.value) {
      toast.error(t("components.app.import_dialog.toast.please_select_file"));
      return;
    }
    const id = collectionId.value;
    if (!id) return;
    const submittedGeneration = generation;
    const session = auth.sessionVersion;
    const current = () => session === auth.sessionVersion && prefs.value.collectionId === id;
    importLoading.value = true;
    try {
      const { error } = await (await nuxt.runWithContext(() => useUserApi(id))).items.import(importCsv.value);
      if (!current()) return;
      if (error) {
        toast.error(t("components.app.import_dialog.toast.import_failed"));
        return;
      }
      toast.success(t("components.app.import_dialog.toast.import_success"));
      if (submittedGeneration === generation) closeDialog(DialogID.Import);
    } catch {
      if (current()) toast.error(t("components.app.import_dialog.toast.import_failed"));
    } finally {
      // An old submission finishing must not reset a newly opened picker.
      if (submittedGeneration === generation) importLoading.value = false;
    }
  }
</script>
