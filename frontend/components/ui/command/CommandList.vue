<script setup lang="ts">
import type { ComboboxContentEmits, ComboboxContentProps } from 'reka-ui'
import { cn } from '@/lib/utils'
import { ComboboxContent, injectPopoverRootContext, useForwardPropsEmits } from 'reka-ui'
import { computed, type HTMLAttributes } from 'vue'

const props = defineProps<ComboboxContentProps & { class?: HTMLAttributes['class'] }>()
const emits = defineEmits<ComboboxContentEmits>()

const delegatedProps = computed(() => {
  const { class: _, ...delegated } = props

  return delegated
})

const forwarded = useForwardPropsEmits(delegatedProps, emits)

// The list counts as the top layer, so Escape ends here and never reaches the popover it is shown in.
const popover = injectPopoverRootContext(null)

function closePopover(event: KeyboardEvent) {
  if (!event.defaultPrevented) popover?.onOpenChange(false)
}
</script>

<template>
  <ComboboxContent
    v-bind="forwarded"
    :class="cn('max-h-[300px] overflow-y-auto overflow-x-hidden', props.class)"
    @escape-key-down="closePopover"
  >
    <div role="presentation">
      <slot />
    </div>
  </ComboboxContent>
</template>
