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
  /** "start" where the button may stand at the left of the page: the menu then opens to its right. */
  withDefaults(defineProps<{ align?: "start" | "end" }>(), { align: "end" });
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child>
      <Button v-bind="$attrs" variant="outline" size="icon" :aria-label="$t('global.more_actions')">
        <MdiDotsVertical class="size-5" />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent :align="align" class="w-56">
      <slot />
    </DropdownMenuContent>
  </DropdownMenu>
</template>
