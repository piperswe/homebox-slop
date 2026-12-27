<script setup lang="ts">
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { resolveMoveLabel } from "~/lib/scan/bulk-move";
  const { openDialog } = useDialog();
  const prefs = useViewPreferences();
  const auth = useAuthContext();
  const api = useUserApi();
  const code = ref("");
  const busy = ref(false);
  const error = ref("");
  let generation = 0;
  function invalidate() {
    generation++;
    busy.value = false;
    code.value = "";
    error.value = "";
  }
  watch([() => prefs.value.collectionId, () => auth.user?.defaultGroupId, () => auth.user?.id], invalidate, {
    flush: "sync",
  });
  onUnmounted(invalidate);
  async function resolve(rawValue: string, format: string) {
    const ticket = ++generation;
    busy.value = true;
    error.value = "";
    try {
      const result = await resolveMoveLabel(
        api,
        { rawValue: rawValue.trim(), format },
        { origin: window.location.origin, base: useAppBase(), destination: false }
      );
      if (ticket !== generation) return;
      if ("reason" in result || result.entity.quantity !== 1) {
        error.value = "No unique single item found in this collection.";
        return;
      }
      code.value = "";
      await navigateTo("/item/" + result.entity.id + "#cable-profile");
    } catch {
      if (ticket === generation) error.value = "Unable to check the item. Try again online.";
    } finally {
      if (ticket === generation) busy.value = false;
    }
  }
  function scan() {
    const ticket = ++generation;
    openDialog(DialogID.Scanner, {
      params: {
        onAssetScan: (value, format) => {
          if (ticket === generation) void resolve(value, format);
        },
      },
    });
  }
</script>
<template>
  <form class="flex flex-wrap items-center gap-2" @submit.prevent="resolve(code, 'qr_code')">
    <button type="button" :disabled="busy" @click="scan">Scan next item</button>
    <label>Asset ID or Homebox QR link<input v-model="code" required /></label>
    <button type="submit" :disabled="busy">Find item</button>
    <p role="status">{{ error }}</p>
  </form>
</template>
