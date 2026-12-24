<template>
  <DialogProvider>
    <ClientOnly>
      <Toaster class="pointer-events-auto" />
    </ClientOnly>

    <NuxtLayout>
      <Html :lang="locale" :data-theme="theme || 'homebox'" />
      <Link rel="icon" type="image/svg" href="./favicon.svg" />
      <Link rel="apple-touch-icon" href="./apple-touch-icon.png" sizes="180x180" />
      <Link rel="mask-icon" href="./mask-icon.svg" color="#5b7f67" />
      <Meta name="theme-color" :content="themeColor" />
      <Link rel="manifest" href="./manifest.webmanifest" />
      <NuxtPage />
    </NuxtLayout>
  </DialogProvider>
</template>

<script lang="ts" setup>
  import { useI18n } from "vue-i18n";
  import { DialogProvider } from "@/components/ui/dialog-provider";
  import { Toaster } from "@/components/ui/sonner";
  import { hslTripletToHex } from "~~/lib/theme";

  const { theme } = useTheme();

  // The browser / PWA status bar takes the header's colour in the active theme.
  const themeColor = ref("#5b7f67");
  function updateThemeColor() {
    const header = getComputedStyle(document.documentElement).getPropertyValue("--secondary");
    themeColor.value = hslTripletToHex(header) ?? themeColor.value;
  }
  onMounted(() => nextTick(updateThemeColor));
  // "post" runs after useTheme's watcher has put the new theme on <html>
  watch(theme, () => nextTick(updateThemeColor), { flush: "post" });

  const { locale } = useI18n();

  useViewPreferencesSync();
</script>
