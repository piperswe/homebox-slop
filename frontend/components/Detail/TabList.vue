<script setup lang="ts">
  import { injectTabsRootContext, TabsList, TabsTrigger } from "reka-ui";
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
  watch(
    () => props.linkBase,
    async (base, previous) => {
      if (base || !previous || !bar.value?.querySelector("[data-section-link]:focus")) return;
      await nextTick();
      bar.value?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus();
    }
  );
  // One tab leaves nothing to choose. Its panel is then the page itself, see soloPanel().
  const shown = computed(() => !!props.linkBase || props.tabs.length > 1);
  const { baseId } = injectTabsRootContext();
  const panel = (tab: string) => document.getElementById(`${baseId}-content-${tab}`);
  const DIALOG = '[role="dialog"], [role="alertdialog"]';
  const unfocused = () => !document.activeElement || document.activeElement === document.body;
  /** Whether the dialogs on screen close now, and leave the focus to nothing that is still there. */
  async function lostWithDialogs() {
    const end = Date.now() + 2000;
    while (document.querySelector(DIALOG)) {
      if (Date.now() > end) return false;
      await new Promise(resolve => requestAnimationFrame(resolve));
    }
    // A dialog hands the focus back a moment after it is gone.
    await new Promise(resolve => requestAnimationFrame(() => setTimeout(resolve)));
    return unfocused();
  }
  watch([() => props.selected, shown], async ([selected], [previous]) => {
    const gone = !props.tabs.some(tab => tab.id === previous);
    if (!gone && shown.value) return;
    const focused = document.activeElement;
    // The last file goes from its viewer, which covers the page, after a question that covers the viewer.
    const covered = gone && !!document.querySelector(DIALOG) && (unfocused() || !!focused?.closest(DIALOG));
    if (!covered && !bar.value?.contains(focused) && !(gone && panel(previous)?.contains(focused))) return;
    await nextTick();
    if (covered && !(await lostWithDialogs())) return;
    const tab = bar.value?.querySelector<HTMLElement>('[aria-selected="true"]');
    const target = tab ?? panel(selected);
    if (!tab) target?.setAttribute("tabindex", "-1");
    target?.focus();
  });
</script>

<template>
  <div v-if="shown" ref="bar" class="rounded-lg border bg-muted p-1.5">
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
      <TabsList v-else :aria-label="label" class="contents">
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
