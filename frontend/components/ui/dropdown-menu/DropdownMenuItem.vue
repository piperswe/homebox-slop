<script setup lang="ts">
  import { DropdownMenuItem, type DropdownMenuItemProps, useForwardProps } from "reka-ui";
  import { computed, type HTMLAttributes } from "vue";
  import { cn } from "@/lib/utils";

  const props = defineProps<
    DropdownMenuItemProps & {
      class?: HTMLAttributes["class"];
      inset?: boolean;
      /** An entry that deletes: red, and a solid fill while it is highlighted. */
      variant?: "destructive";
    }
  >();

  const delegatedProps = computed(() => {
    const { class: _, variant: __, inset: ___, ...delegated } = props;

    return delegated;
  });

  const forwardedProps = useForwardProps(delegatedProps);
</script>

<template>
  <DropdownMenuItem
    v-bind="forwardedProps"
    :class="
      cn(
        'relative flex cursor-default select-none items-center rounded-sm gap-2 px-2 py-1.5 text-sm outline-none transition-colors focus:bg-accent focus:text-accent-foreground data-[disabled]:pointer-events-none data-[disabled]:opacity-50  [&>svg]:size-4 [&>svg]:shrink-0',
        inset && 'pl-8',
        variant === 'destructive' &&
          'text-destructive focus:bg-destructive focus:text-destructive-foreground',
        props.class
      )
    "
  >
    <slot />
  </DropdownMenuItem>
</template>
