<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppNotFound from "~/components/App/NotFound.vue";
  import { Button } from "~/components/ui/button";

  /** What stands in for a record that is not on screen: loading, not there, or not loaded. */
  const props = defineProps<{
    record: "item" | "location" | "tag" | "template" | "label_template" | "asset";
    state: "loading" | "missing" | "failed";
    /** The record is still shown, as it was before the last attempt to load it. */
    besideRecord?: boolean;
  }>();
  defineEmits<{ retry: [] }>();

  const { t } = useI18n();

  usePageTitle(() => {
    if (props.besideRecord || props.state === "loading") return;
    return t(`components.app.${props.state === "missing" ? "not_found.title" : "load_failed"}.${props.record}`);
  });

  const lists = {
    item: { to: "/search", label: "menu.search" },
    asset: { to: "/search", label: "menu.search" },
    location: { to: "/locations", label: "menu.locations" },
    tag: { to: "/tags", label: "global.tags" },
    template: { to: "/templates", label: "menu.templates" },
    label_template: { to: "/label-templates", label: "menu.label_templates" },
  };
  const list = computed(() => ({ to: lists[props.record].to, label: t(lists[props.record].label) }));
</script>

<template>
  <AppNotFound
    v-if="state === 'missing'"
    :title="$t(`components.app.not_found.title.${record}`)"
    :message="$t(`components.app.not_found.${record === 'label_template' ? 'message_personal' : 'message'}`)"
    :list="list"
  />
  <div v-else-if="state === 'failed'" class="flex flex-wrap items-center gap-3 py-4" role="alert">
    {{ $t(`components.app.load_failed.${record}`) }}
    <Button variant="outline" @click="$emit('retry')">{{ $t("garage.retry") }}</Button>
  </div>
  <p v-else class="py-4" role="status">{{ $t("global.loading") }}</p>
</template>
