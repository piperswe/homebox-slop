<script lang="ts" setup>
  import { Toaster as Sonner, type ToasterProps } from "vue-sonner";
  import { useMediaQuery } from "@vueuse/core";
  import "vue-sonner/style.css";

  const props = defineProps<ToasterProps>();

  // On a phone the buttons of a form or a dialog are at the bottom, so messages show over the app's header.
  const isPhone = useMediaQuery("(max-width: 767.98px)");
  // Up to 600 px the library adds the safe area itself, to the offset for phones.
  const top = { top: "calc(env(safe-area-inset-top, 0px) + 0.25rem)" };
</script>

<template>
  <Sonner
    class="toaster group"
    v-bind="props"
    :position="isPhone ? 'top-center' : (position ?? 'bottom-right')"
    :offset="isPhone ? top : offset"
    :mobile-offset="{ top: '0.25rem', left: '1rem', right: '1rem' }"
    rich-colors
    :visible-toasts="10"
    :toast-options="{
      classes: {
        toast:
          'group toast group-[.toaster]:bg-background group-[.toaster]:text-foreground group-[.toaster]:border-border group-[.toaster]:shadow-lg',
        description: 'group-[.toast]:text-muted-foreground',
        actionButton: 'group-[.toast]:bg-primary group-[.toast]:text-primary-foreground',
        cancelButton: 'group-[.toast]:bg-muted group-[.toast]:text-muted-foreground',
      },
    }"
  />
</template>

<style>
  /* The library's own text colours are just too light on their backgrounds. */
  [data-sonner-toaster].toaster[data-sonner-theme="light"] {
    --success-text: hsl(140, 100%, 24%);
    --info-text: hsl(210, 92%, 40%);
    --warning-text: hsl(31, 92%, 34%);
    --error-text: hsl(360, 100%, 40%);
  }
</style>
