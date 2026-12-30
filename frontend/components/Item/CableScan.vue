<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { resolveMoveLabel } from "~/lib/scan/bulk-move";
  /** Whether it is in sight. It takes the focus when it comes into sight. */
  const props = defineProps<{ active?: boolean }>();
  const { t } = useI18n();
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
        error.value = t("cables.ui.scan_no_match");
        return;
      }
      code.value = "";
      await navigateTo("/item/" + result.entity.id + "#cable-profile");
    } catch {
      if (ticket === generation) error.value = t("cables.ui.scan_error");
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
  watch(
    () => props.active,
    active => active && scanInput.value?.focus(),
    { flush: "post" }
  );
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
  <form class="grid items-end gap-2 sm:grid-cols-[minmax(0,1fr)_auto_auto]" @submit.prevent="resolve(code, 'qr_code')">
    <label class="cable-label"
      >{{ $t("cables.ui.scan_code")
      }}<input
        ref="scanInput"
        v-model="code"
        class="cable-field min-h-11"
        required
        :readonly="busy"
        :aria-invalid="!!error"
        :aria-describedby="feedbackId"
        @input="error = ''"
    /></label>
    <Button type="button" variant="outline" class="min-h-11 border-foreground/70" :disabled="busy" @click="scan">{{
      $t("cables.ui.scan_next")
    }}</Button>
    <Button variant="outline" type="submit" class="min-h-11" :disabled="busy">{{ $t("cables.ui.find_item") }}</Button>
    <p :id="feedbackId" role="status" class="text-sm sm:col-span-3">
      {{ busy ? $t("cables.ui.looking_up") : error }}
    </p>
  </form>
</template>
