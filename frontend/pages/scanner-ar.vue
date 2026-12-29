<template>
  <ScannerARView />
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import ScannerARView from "@/components/Scanner/ARView.vue";

  definePageMeta({
    middleware: ["auth"],
    layout: "empty",
  });

  const { t } = useI18n();
  usePageTitle(() => t("scanner_ar.title"));
</script>
