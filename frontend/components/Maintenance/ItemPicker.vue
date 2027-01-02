<script setup lang="ts">
  import ItemSelector from "~/components/Item/Selector.vue";
  import type { ItemSearchOutcome } from "~/composables/use-item-search";
  import { Button } from "~/components/ui/button";
  import type { EntityPickerItem } from "~~/lib/api/types/data-contracts";

  // Mounted with the dialog, for the collection the entry will be created in.
  const props = defineProps<{ collection: string; disabled?: boolean }>();
  const emit = defineEmits<{ select: [id: string | null] }>();

  const closed = new AbortController();
  onScopeDispose(() => closed.abort());
  const api = useUserApi(props.collection);
  const results = shallowRef<EntityPickerItem[]>([]);
  const isLoading = ref(false);
  const failed = ref(false);
  const searchOutcome = shallowRef<ItemSearchOutcome>();
  let revision = 0;
  async function triggerSearch() {
    if (closed.signal.aborted || isLoading.value) return false;
    failed.value = false;
    isLoading.value = true;
    try {
      const items = await api.items.maintenancePicker(props.collection, closed.signal);
      if (closed.signal.aborted) return false;
      results.value = items;
      searchOutcome.value = { query: "", revision: ++revision, success: true };
      return true;
    } catch {
      if (!closed.signal.aborted) {
        failed.value = true;
        searchOutcome.value = { query: "", revision: ++revision, success: false };
      }
      return false;
    } finally {
      isLoading.value = false;
    }
  }
  void triggerSearch();
  // Names repeat, and what this is for has to be the right one of them.
  const items = computed(() => {
    const rows = results.value;
    const asset = (item: EntityPickerItem) => (/[1-9]/.test(item.assetId) ? `#${item.assetId}` : "");
    const shown = (item: EntityPickerItem) => JSON.stringify([item.name, asset(item)]);
    const seen = new Map<string, number>();
    for (const item of rows) seen.set(shown(item), (seen.get(shown(item)) ?? 0) + 1);
    return rows.map(item => {
      const marks = [asset(item), seen.get(shown(item))! > 1 ? item.id.slice(0, 8) : ""].filter(Boolean);
      const place = item.place;
      return {
        ...item,
        marks,
        place,
        label: [item.name, ...marks, place].filter(Boolean).join(" · "),
      };
    });
  });
  type Row = (typeof items.value)[number];
  const row = (shown: unknown) => shown as Row;
  const item = ref<EntityPickerItem | null>(null);
  watch(item, chosen => emit("select", chosen?.id ?? null));
</script>

<template>
  <div :inert="disabled">
    <ItemSelector
      v-model="item"
      :label="$t('global.item')"
      :items="items"
      item-text="label"
      item-value="id"
      :is-loading="isLoading"
      :search-outcome="searchOutcome"
      :trigger-search="triggerSearch"
      :no-results-text="failed ? $t('items.toast.failed_load_items') : undefined"
    >
      <template #display="{ item: shown }">
        <!-- Long names and places give way to what tells two items apart. -->
        <span v-if="shown" class="flex w-full min-w-0 gap-1" :title="row(shown).label">
          <span class="truncate">{{ row(shown).name }}</span>
          <span v-for="mark in row(shown).marks" :key="mark" class="shrink-0 text-muted-foreground">· {{ mark }}</span>
          <span v-if="row(shown).place" class="max-w-[40%] shrink-0 truncate text-muted-foreground"
            >· {{ row(shown).place }}</span
          >
        </span>
        <template v-else>{{ $t("components.item.selector.placeholder") }}</template>
      </template>
    </ItemSelector>
    <div v-if="failed" role="alert" class="mt-1 flex flex-wrap items-center gap-2 px-1 text-sm">
      <p>{{ $t("items.toast.failed_load_items") }}</p>
      <Button type="button" variant="outline" size="sm" :disabled="isLoading" @click="triggerSearch()">
        {{ $t("garage.retry") }}
      </Button>
    </div>
  </div>
</template>
