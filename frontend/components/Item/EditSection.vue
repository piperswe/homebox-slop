<script setup lang="ts">
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import { Card } from "~/components/ui/card";

  defineProps<{ section: string; title: string; filled: boolean }>();
  const open = defineModel<boolean>("open", { required: true });
  const heading = useId();
  const content = useId();
</script>

<template>
  <Card :id="section" class="scroll-mt-32 overflow-visible shadow-xl" role="group" :aria-labelledby="heading">
    <h3 class="text-lg font-medium leading-6">
      <button
        type="button"
        class="flex w-full items-center gap-2 p-4 text-left sm:px-6"
        :aria-expanded="open"
        :aria-controls="content"
        @click="open = !open"
      >
        <span :id="heading">{{ title }}</span>
        <span class="ml-auto shrink-0 text-sm font-normal text-muted-foreground">{{
          $t(filled ? "items.filled_in" : "items.not_filled_in")
        }}</span>
        <MdiChevronDown
          class="size-6 shrink-0 transition-transform"
          :class="{ 'rotate-180': open }"
          aria-hidden="true"
        />
      </button>
    </h3>
    <!-- Kept mounted, so closing a section never drops what was typed in it. -->
    <div v-show="open" :id="content" class="border-t">
      <slot />
    </div>
  </Card>
</template>
