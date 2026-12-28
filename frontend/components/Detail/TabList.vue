<script setup lang="ts">
  import { TabsList, TabsTrigger } from "reka-ui";
  import type { DetailTab } from "~/composables/use-detail-tabs";

  const props = defineProps<{ tabs: DetailTab[]; selected: string; label: string }>();
  const emit = defineEmits<{ select: [tab: string] }>();
  const list = useTemplateRef("list");
  watch(
    () => props.selected,
    async (_, previous) => {
      if (props.tabs.some(tab => tab.id === previous)) return;
      const element = list.value?.$el as HTMLElement | undefined;
      const oldTab = element?.querySelector('[aria-selected="true"]');
      const oldPanel = document.getElementById(oldTab?.getAttribute("aria-controls") ?? "");
      if (oldTab !== document.activeElement && !oldPanel?.contains(document.activeElement)) return;
      await nextTick();
      element?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus();
    }
  );
</script>

<template>
  <TabsList ref="list" :aria-label="label" class="flex flex-wrap gap-1 rounded-lg border bg-muted p-1.5">
    <TabsTrigger
      v-for="tab in tabs"
      :key="tab.id"
      :value="tab.id"
      class="min-h-10 rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[state=active]:bg-background data-[state=active]:text-foreground data-[state=active]:shadow-sm"
      @click="emit('select', tab.id)"
      @keydown.enter="emit('select', tab.id)"
      @keydown.space="emit('select', tab.id)"
    >
      {{ $t(tab.label) }}
    </TabsTrigger>
  </TabsList>
</template>
