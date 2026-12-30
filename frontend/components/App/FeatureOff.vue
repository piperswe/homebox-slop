<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";

  /** Shown in place of Garage or Cable Library while `collection` has it turned off. */
  const props = defineProps<{ feature: string; collection: string }>();

  const { t } = useI18n();
  // Until it is known, both facts are shown and no role is claimed.
  const role = useCollectionRole(() => props.collection);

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
