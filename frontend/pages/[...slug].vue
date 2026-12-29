<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "~/components/Base/Container.vue";
  import AppNotFound from "~/components/App/NotFound.vue";

  // Signed out, an unknown address leads to the login page like any other.
  definePageMeta({ middleware: ["auth"], notFound: true });

  const { t } = useI18n();
  useHead({ title: computed(() => `HomeBox | ${t("components.app.not_found.page_title")}`) });
</script>

<template>
  <BaseContainer>
    <AppNotFound
      :title="$t('components.app.not_found.page_title')"
      :message="$t('components.app.not_found.page_message')"
    />
  </BaseContainer>
</template>
