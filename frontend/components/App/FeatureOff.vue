<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";

  /** Shown in place of Garage or Cable Library while `collection` has it turned off. */
  const props = defineProps<{ feature: string; collection: string }>();

  const { t } = useI18n();
  const auth = useAuthContext();
  const nuxt = useNuxtApp();

  // Only owners can change collection settings. Until a live answer says which this
  // is, both facts are shown and no role is claimed.
  const role = ref<"owner" | "member" | null>(null);
  watch(
    [() => props.collection, () => auth.sessionVersion],
    async ([id], _, onCleanup) => {
      role.value = null;
      const request = new AbortController();
      onCleanup(() => request.abort());
      try {
        const api = await nuxt.runWithContext(() => useUserApi(id));
        const response = await api.group.getMembers(id, request.signal);
        if (request.signal.aborted || response.error || response.fromCache || !Array.isArray(response.data)) return;
        const self = response.data.find(member => member.id === auth.user?.id);
        if (self?.role === "owner") role.value = "owner";
        else if (self?.role === "user") role.value = "member";
      } catch (error) {
        if (!request.signal.aborted) console.error("Role lookup failed", error);
      }
    },
    { immediate: true }
  );

  const help = computed(() =>
    t(`components.app.feature_off.${role.value === "owner" ? "owner" : role.value === "member" ? "member" : "unknown"}`)
  );
</script>

<template>
  <section data-feature-off class="flex flex-col items-start gap-3 rounded-lg border bg-card p-4">
    <div>
      <p class="font-medium">{{ $t("components.app.feature_off.message", { feature }) }}</p>
      <p>{{ help }}</p>
    </div>
    <Button v-if="role !== 'member'" as-child :variant="role === 'owner' ? 'default' : 'outline'">
      <NuxtLink to="/collection/settings">{{ $t("components.app.feature_off.open_settings") }}</NuxtLink>
    </Button>
  </section>
</template>
