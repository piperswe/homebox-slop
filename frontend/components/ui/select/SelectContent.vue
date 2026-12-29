<script setup lang="ts">
import { cn } from '@/lib/utils'
import {
  SelectContent,
  type SelectContentEmits,
  type SelectContentProps,
  SelectPortal,
  useForwardPropsEmits,
} from 'reka-ui'
import { unrefElement } from '@vueuse/core'
import { computed, type HTMLAttributes, ref, watch } from 'vue'
import { useResizeFrame } from '~/composables/use-resize-frame'
import { SelectScrollDownButton, SelectScrollUpButton } from '.'
import { SelectViewport } from './viewport'

defineOptions({
  inheritAttrs: false,
})

const props = withDefaults(
  defineProps<SelectContentProps & { class?: HTMLAttributes['class'] }>(),
  {
    position: 'popper',
  },
)
const emits = defineEmits<SelectContentEmits>()

const delegatedProps = computed(() => {
  const { class: _, ...delegated } = props

  return delegated
})

const forwarded = useForwardPropsEmits(delegatedProps, emits)

// Keep the whole focused option in view. The scroll buttons take their room from
// the list when they appear, after the option was scrolled into view, and Firefox
// does not scroll to an option that is only partly hidden. Leave the list alone
// while it is scrolled by mouse or touch.
const viewport = ref<InstanceType<typeof SelectViewport> | null>(null)
const list = computed(() => unrefElement(viewport) as HTMLElement | null | undefined)
let followFocus = true
watch(list, () => (followFocus = true))
function showFocused() {
  const focused = document.activeElement
  if (followFocus && focused !== list.value && list.value?.contains(focused)) {
    focused?.scrollIntoView({ block: 'nearest' })
  }
}
useResizeFrame([list], showFocused)
</script>

<template>
  <SelectPortal>
    <SelectContent
      v-bind="{ ...forwarded, ...$attrs }"
      :class="cn(
        'relative z-50 max-h-96 min-w-32 overflow-hidden rounded-md border bg-popover text-popover-foreground shadow-md data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2',
        position === 'popper'
          && 'max-h-[min(24rem,var(--reka-select-content-available-height))] max-w-[--reka-select-content-available-width] data-[side=bottom]:translate-y-1 data-[side=left]:-translate-x-1 data-[side=right]:translate-x-1 data-[side=top]:-translate-y-1',
        props.class,
      )"
      @keydown.capture="followFocus = true"
    >
      <SelectScrollUpButton />
      <SelectViewport
        ref="viewport"
        :class="cn('p-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden', position === 'popper' && 'h-[--reka-select-trigger-height] w-full min-w-[--reka-select-trigger-width]')"
        @focusin="showFocused"
        @pointerdown.capture="followFocus = false"
        @pointermove.capture="followFocus = false"
        @wheel.passive="followFocus = false"
      >
        <slot />
      </SelectViewport>
      <SelectScrollDownButton />
    </SelectContent>
  </SelectPortal>
</template>
