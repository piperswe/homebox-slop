<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import QuickAddCapture from "~/components/QuickAdd/Capture.vue";
  import QuickAddNotices from "~/components/QuickAdd/Notices.vue";
  import QuickAddSetup from "~/components/QuickAdd/Setup.vue";
  import { Button } from "~/components/ui/button";
  import { onReconnect } from "~/composables/use-connectivity";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  useHead({
    title: computed(() => `HomeBox | ${t("menu.quick_add")}`),
  });

  const scope = effectScope();
  const quickAdd = shallowRef(scope.run(() => useQuickAdd()));
  const active = computed(() => quickAdd.value?.active.value ?? false);
  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const api = useUserApi();
  const retrying = ref(false);
  let disposed = false;

  // The auth middleware deliberately allows offline navigation with an
  // uncached identity. Only create the per-user draft after resolving it.
  async function retryUser() {
    if (quickAdd.value || retrying.value || disposed) return;
    retrying.value = true;
    try {
      const result = await api.user.self();
      if (!disposed && !result.error && result.data?.item) {
        auth.user = result.data.item;
        const restored = await nuxt.runWithContext(() => scope.run(() => useQuickAdd()));
        if (!disposed) quickAdd.value = restored;
      }
    } catch (error) {
      console.warn("Unable to restore the Quick Add user", error);
    } finally {
      retrying.value = false;
    }
  }

  const stopReconnect = onReconnect(() => void retryUser());
  onScopeDispose(() => {
    disposed = true;
    stopReconnect();
  });
</script>

<template>
  <div>
    <BaseContainer>
      <AppPageHeader :title="$t('menu.quick_add')">
        <template #description>{{ $t("pages.quick_add.description") }}</template>
      </AppPageHeader>
      <div class="flex max-w-2xl flex-col gap-4">
        <template v-if="quickAdd">
          <QuickAddNotices :quick-add="quickAdd" />
          <QuickAddCapture v-if="active" :quick-add="quickAdd" />
          <QuickAddSetup v-else :quick-add="quickAdd" />
        </template>
        <div v-else class="flex flex-col gap-2 rounded-lg border p-4" role="status" data-testid="quick-add-unavailable">
          <p>{{ $t("offline.not_cached") }}</p>
          <Button class="self-start" :disabled="retrying" @click="retryUser">
            {{ retrying ? $t("offline.retrying") : $t("offline.retry") }}
          </Button>
        </div>
      </div>
    </BaseContainer>
  </div>
</template>
