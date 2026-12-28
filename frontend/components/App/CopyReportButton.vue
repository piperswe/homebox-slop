<script setup lang="ts">
  // Used by the crash screens, which render outside DialogProvider and may have no
  // Toaster: feedback stays inline, and no dialog or toast is used.
  import { Button } from "@/components/ui/button";
  import MdiContentCopy from "~icons/mdi/content-copy";

  const props = defineProps<{
    label: string;
    text: () => string;
    source?: readonly unknown[];
  }>();

  const copied = ref(false);
  const manualText = ref("");
  const generationFailed = ref(false);
  const field = ref<HTMLTextAreaElement | null>(null);
  let attempt = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function reset() {
    attempt++;
    clearTimeout(timer);
    copied.value = false;
    manualText.value = "";
    generationFailed.value = false;
  }

  watch(() => props.source, reset, { flush: "sync" });
  onBeforeUnmount(reset);

  async function copy() {
    reset();
    const current = attempt;
    let text: string;
    try {
      text = props.text();
    } catch {
      generationFailed.value = true;
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      if (current !== attempt) return;
      copied.value = true;
      timer = setTimeout(() => {
        if (current === attempt) copied.value = false;
      }, 2000);
    } catch {
      if (current !== attempt) return;
      manualText.value = text;
      await nextTick();
      if (current !== attempt) return;
      field.value?.focus();
      field.value?.select();
    }
  }
</script>

<template>
  <div class="contents">
    <Button type="button" variant="outline" @click="copy">
      <MdiContentCopy class="mr-2" aria-hidden="true" />
      <span aria-live="polite">{{ copied ? $t("diagnostics.copied") : label }}</span>
    </Button>
    <p v-if="generationFailed" role="alert">{{ $t("diagnostics.report_generation_failed") }}</p>
    <label v-if="manualText" class="block w-full basis-full text-left text-sm font-normal">
      {{ $t("diagnostics.copy_manually") }}
      <textarea
        ref="field"
        readonly
        rows="8"
        :value="manualText"
        class="mt-1 w-full rounded-md border bg-muted p-2 font-mono text-xs"
      />
    </label>
  </div>
</template>
