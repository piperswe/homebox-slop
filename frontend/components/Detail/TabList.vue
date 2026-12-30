<script setup lang="ts">
  import { TabsList, TabsTrigger } from "reka-ui";
  import AppScrollRow from "~/components/App/ScrollRow.vue";
  import type { DetailTab } from "~/composables/use-detail-tabs";

  const props = defineProps<{
    tabs: DetailTab[];
    selected: string;
    label: string;
    linkBase?: string;
    currentLink?: string;
  }>();
  const emit = defineEmits<{ select: [tab: string] }>();
  const tabClass =
    "inline-flex min-h-10 items-center justify-center rounded-md px-3 py-2 text-center text-sm font-medium text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[state=active]:bg-background data-[state=active]:text-foreground data-[state=active]:shadow-sm aria-[current=page]:bg-background aria-[current=page]:text-foreground aria-[current=page]:shadow-sm";
  const bar = useTemplateRef("bar");
  const list = useTemplateRef("list");
  watch(
    () => props.linkBase,
    async (base, previous) => {
      if (base || !previous || !bar.value?.querySelector("[data-section-link]:focus")) return;
      await nextTick();
      bar.value?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus();
    }
  );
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
  <div ref="bar" class="rounded-lg border bg-muted p-1.5">
    <AppScrollRow muted>
      <template v-if="linkBase">
        <NuxtLink
          v-for="tab in tabs"
          :key="tab.id"
          data-section-link
          :aria-current="currentLink === tab.id ? 'page' : undefined"
          :to="{ path: linkBase, query: tab.id === 'overview' ? {} : { tab: tab.id } }"
          :class="tabClass"
        >
          {{ $t(tab.label) }}{{ tab.count ? ` (${tab.count})` : "" }}
        </NuxtLink>
      </template>
      <TabsList v-else ref="list" :aria-label="label" class="contents">
        <TabsTrigger
          v-for="tab in tabs"
          :key="tab.id"
          :value="tab.id"
          :class="tabClass"
          @click="emit('select', tab.id)"
          @keydown.enter="emit('select', tab.id)"
          @keydown.space="emit('select', tab.id)"
        >
          {{ $t(tab.label) }}{{ tab.count ? ` (${tab.count})` : "" }}
        </TabsTrigger>
      </TabsList>
      <slot :tab-class="tabClass" />
    </AppScrollRow>
  </div>
</template>
