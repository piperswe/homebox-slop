<template>
  <Card class="overflow-hidden shadow-xl">
    <CardHeader v-if="$slots.title" class="px-4 py-5 sm:px-6">
      <!-- The heading wraps the toggle button (not the other way round), so the
           title stays a heading and the button exposes its expanded state.
           plainTitle: the slot brings its own heading (e.g. BaseSectionHeader). -->
      <component :is="plainTitle ? 'div' : 'h2'" class="flex items-center text-lg font-medium leading-6">
        <slot v-if="plainTitle" name="title" />
        <button
          v-if="collapsable"
          type="button"
          class="flex items-center text-left"
          :aria-expanded="!collapsed"
          :aria-label="plainTitle ? $t(collapsed ? 'locations.expand_tree' : 'locations.collapse_tree') : undefined"
          :aria-controls="contentId"
          @click="toggle"
        >
          <slot v-if="!plainTitle" name="title" />
          <span class="ml-2 transition-transform" :class="{ 'rotate-180': collapsed }" aria-hidden="true">
            <MdiChevronDown class="size-6" />
          </span>
        </button>
        <slot v-else-if="!plainTitle" name="title" />
      </component>
      <div>
        <p v-if="$slots.subtitle" class="mt-1 max-w-2xl text-sm text-muted-foreground">
          <slot name="subtitle" />
        </p>
        <template v-if="$slots['title-actions']">
          <slot name="title-actions" />
        </template>
      </div>
    </CardHeader>
    <CardContent
      :id="contentId"
      :inert="(collapsable && collapsed) || undefined"
      :class="{
        'max-h-[9000px]': collapsable && !collapsed,
        'max-h-0 overflow-hidden': collapsable && collapsed,
      }"
      class="p-0 transition-[max-height] duration-200"
    >
      <slot />
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import { Card, CardContent, CardHeader } from "@/components/ui/card";

  const props = defineProps<{
    collapsable?: boolean;
    /** Render the title wrapper as a <div> because the title slot contains its own heading. */
    plainTitle?: boolean;
  }>();

  const contentId = `card-content-${useId()}`;

  function toggle() {
    collapsed.value = !collapsed.value;
  }

  const collapsed = ref(false);
  watch(
    () => props.collapsable,
    enabled => {
      if (!enabled) collapsed.value = false;
    }
  );
</script>
