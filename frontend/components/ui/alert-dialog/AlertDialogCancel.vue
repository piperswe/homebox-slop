<script setup lang="ts">
import { type ButtonVariants, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { AlertDialogCancel, type AlertDialogCancelProps } from 'reka-ui'
import { computed, type HTMLAttributes } from 'vue'

const props = withDefaults(
  defineProps<AlertDialogCancelProps & { class?: HTMLAttributes['class'], variant?: ButtonVariants['variant'] }>(),
  { variant: 'outline' },
)

const delegatedProps = computed(() => {
  const { class: _, variant: __, ...delegated } = props

  return delegated
})
</script>

<template>
  <AlertDialogCancel
    v-bind="delegatedProps"
    :class="cn(
      buttonVariants({ variant }),
      'mt-2 sm:mt-0',
      props.class,
    )"
  >
    <slot />
  </AlertDialogCancel>
</template>
