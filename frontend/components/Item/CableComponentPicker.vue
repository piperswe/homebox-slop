<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  import { useI18n } from "vue-i18n";
  const { t } = useI18n();
  const props = defineProps<{ itemId: string; label: string; snapshot: string; required: boolean }>();
  const selection = defineModel<string | null>();
  const api = useUserApi();
  const results = ref<EntitySummary[]>([]);
  // Names of every item seen so far, so the selected one keeps its name when the
  // results change. An empty name means the item could not be read.
  const names = reactive<Record<string, string>>({});
  if (selection.value && props.snapshot) names[selection.value] = props.snapshot;
  watch(
    selection,
    async id => {
      if (!id || id in names) return;
      const result = await api.items.get(id).catch(() => null);
      if (!(id in names)) names[id] = result?.data?.name ?? "";
    },
    { immediate: true }
  );
  const options = computed(() => {
    const id = selection.value;
    return [
      ...(props.required ? [] : [{ value: null, label: t("cables.values.unknown") }]),
      ...(id && !results.value.some(item => item.id === id)
        ? [{ value: id, label: id in names ? names[id] || t("cables.ui.unavailable") : "…" }]
        : []),
      ...results.value.map(item => ({ value: item.id, label: item.name })),
    ];
  });
  let request = 0;
  async function search(event: Event) {
    const current = ++request;
    const q = (event.target as HTMLInputElement).value;
    results.value = [];
    const result = await api.items.getAll({ q, live: 1, isLocation: false, pageSize: 50 });
    if (current !== request || result.error) return;
    results.value = result.data.items.filter(i => i.id !== props.itemId && (!props.required || i.quantity === 1));
    for (const item of results.value) names[item.id] = item.name;
  }
</script>
<template>
  <label class="cable-label"
    >{{ $t("cables.ui.search_component", { label })
    }}<input class="cable-field" type="search" :placeholder="$t('cables.ui.search_inventory')" @input="search"
  /></label>
  <label class="cable-label"
    >{{ label }}<FormSelect v-model="selection" class="border-foreground/70" :required="required" :options="options"
  /></label>
</template>
