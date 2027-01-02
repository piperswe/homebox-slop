<script setup lang="ts">
  import AppBackLink from "~/components/App/BackLink.vue";
  import { cn } from "~/lib/utils";

  /**
   * The heading every page starts with: where it leads back to, its title, what
   * describes it, and its main actions at the top right.
   *
   * Slots: leading (a photo), eyebrow (above the title), default (badges beside the
   * title, outside its accessible name), description, actions.
   *
   * The actions stand beside the title and move below it when the title has no room
   * left. A record with a toolbar wider than its name can spare has them below at
   * every width: `actions="below"`.
   */
  const props = withDefaults(
    defineProps<{
      title: string;
      /** 2 for a section with a header of its own, such as a Collection tab. */
      level?: 1 | 2;
      back?: { to: string; label: string };
      actions?: "beside" | "below";
      class?: string;
    }>(),
    { level: 1, back: undefined, actions: "beside", class: undefined }
  );
</script>

<template>
  <header data-page-header :class="cn('mb-4 flex flex-col gap-1', props.class)">
    <AppBackLink v-if="back" :to="back.to" :label="back.label" />
    <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
      <!-- Wide enough to read before the actions move below it. -->
      <div class="flex min-w-[min(100%,12rem)] flex-1 items-start gap-3">
        <slot name="leading" />
        <div class="min-w-0 flex-1">
          <slot name="eyebrow" />
          <div class="flex min-h-9 flex-wrap items-center gap-x-3 gap-y-1">
            <component
              :is="`h${level}`"
              :class="[level === 1 ? 'text-2xl' : 'text-xl', 'min-w-0 font-semibold [overflow-wrap:anywhere]']"
            >
              {{ title }}
            </component>
            <slot />
          </div>
          <div v-if="$slots.description" class="text-sm text-muted-foreground">
            <slot name="description" />
          </div>
        </div>
      </div>
      <div
        v-if="$slots.actions"
        data-page-actions
        :class="[
          'flex max-w-full flex-wrap items-center gap-1 empty:hidden sm:gap-2',
          // On a row of their own, and a label too long for the row wraps inside its button.
          actions === 'below' &&
            'basis-full [&_[data-button]]:h-auto [&_[data-button]]:min-h-9 [&_[data-button]]:max-w-full [&_[data-button]]:whitespace-normal [&_[data-button]]:py-1.5',
        ]"
      >
        <slot name="actions" />
      </div>
    </div>
  </header>
</template>
