<script setup lang="ts">
  import MdiDotsVertical from "~icons/mdi/dots-vertical";
  import { Button } from "@/components/ui/button";
  import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";

  /**
   * The ⋮ button of a page header, for the actions beside the main ones. Put Delete
   * last, after a separator, as a `variant="destructive"` entry.
   */
  // A class is for the button.
  defineOptions({ inheritAttrs: false });
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child>
      <Button v-bind="$attrs" variant="outline" size="icon" :aria-label="$t('global.more_actions')">
        <MdiDotsVertical class="size-5" />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end" class="w-56">
      <slot />
    </DropdownMenuContent>
  </DropdownMenu>
</template>
