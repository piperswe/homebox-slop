<script setup lang="ts">
  import MdiArrowLeft from "~icons/mdi/arrow-left";
  import MdiArrowRight from "~icons/mdi/arrow-right";
  import { useMediaQuery } from "@vueuse/core";
  import { Button } from "~/components/ui/button";

  // The Navigation API exposes actual same-origin history availability,
  // unlike history.length (which includes forward and cross-origin entries).
  type NavigationHistory = EventTarget & {
    readonly canGoBack: boolean;
    readonly canGoForward: boolean;
  };

  const standalone = useMediaQuery("(display-mode: standalone)");
  const router = useRouter();
  const supported = ref(false);
  const canGoBack = ref(false);
  const canGoForward = ref(false);
  let navigation: NavigationHistory | undefined;

  function updateHistory() {
    canGoBack.value = navigation?.canGoBack === true;
    canGoForward.value = navigation?.canGoForward === true;
  }

  onMounted(() => {
    navigation = (window as Window & { navigation?: NavigationHistory }).navigation;
    if (!navigation) return;
    supported.value = true;
    updateHistory();
    // Includes router pushes/replaces, browser traversal, and same-page
    // history changes. Refresh again when restored from the back/forward cache.
    navigation.addEventListener("currententrychange", updateHistory);
    window.addEventListener("pageshow", updateHistory);
  });

  onUnmounted(() => {
    navigation?.removeEventListener("currententrychange", updateHistory);
    window.removeEventListener("pageshow", updateHistory);
  });

  function back() {
    if (navigation?.canGoBack) router.back();
  }

  function forward() {
    if (navigation?.canGoForward) router.forward();
  }
</script>

<template>
  <div v-if="standalone && supported" class="flex shrink-0 items-center gap-1" data-pwa-history-navigation>
    <Button
      type="button"
      size="icon"
      :aria-label="$t('components.app.history_navigation.back')"
      :title="$t('components.app.history_navigation.back')"
      :disabled="!canGoBack"
      @click="back"
    >
      <MdiArrowLeft aria-hidden="true" />
    </Button>
    <Button
      type="button"
      size="icon"
      :aria-label="$t('components.app.history_navigation.forward')"
      :title="$t('components.app.history_navigation.forward')"
      :disabled="!canGoForward"
      @click="forward"
    >
      <MdiArrowRight aria-hidden="true" />
    </Button>
  </div>
</template>
