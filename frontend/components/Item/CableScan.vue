<script setup lang="ts">
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { resolveMoveLabel } from "~/lib/scan/bulk-move";
  const { openDialog } = useDialog();
  const prefs = useViewPreferences();
  const auth = useAuthContext();
  const api = useUserApi();
  const code = ref("");
  const scanInput = ref<HTMLInputElement>();
  const feedbackId = useId();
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
    if (busy.value) return;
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
      if (ticket === generation) {
        busy.value = false;
        if (error.value) {
          await nextTick();
          scanInput.value?.focus();
          scanInput.value?.select();
        }
      }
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
    <label class="min-w-0 max-w-full"
      >Asset ID or Homebox QR link<input
        ref="scanInput"
        v-model="code"
        required
        :readonly="busy"
        :aria-invalid="!!error"
        :aria-describedby="feedbackId"
        @input="error = ''"
    /></label>
    <button type="submit" :disabled="busy">Find item</button>
    <p :id="feedbackId" role="status">{{ busy ? "Looking up item…" : error }}</p>
  </form>
</template>

<style scoped>
  input,
  button {
    max-width: 100%;
    min-height: 44px;
    padding: 0.5rem;
    border: 1px solid var(--border);
    border-radius: 0.375rem;
  }
  input {
    display: block;
  }
</style>
