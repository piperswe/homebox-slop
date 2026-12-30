<script setup lang="ts">
  import { ALPHABET } from "~/lib/alphabet";
  import MdiClose from "~icons/mdi/close";
  import { Button } from "@/components/ui/button";
  import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

  /**
   * Jumps to a letter in a long list on a phone: one button at the edge of the
   * screen, which opens letters large enough to tap.
   */
  const props = defineProps<{
    /** The list, or what holds its rows. */
    list: HTMLElement | null;
    /** Letters with entries; others are dimmed. All are lit when omitted. */
    available?: Set<string>;
  }>();

  const emit = defineEmits<{ (e: "jump", letter: string): void }>();

  const open = ref(false);
  const trigger = ref<InstanceType<typeof Button> | null>(null);

  // Half way up the screen, but not over the controls above the list.
  const top = ref("50%");
  function place() {
    const start = (props.list?.querySelector("[data-list-row]") ?? props.list)?.getBoundingClientRect().top;
    top.value = start === undefined ? "50%" : `clamp(50% - 1.375rem, ${Math.round(start) + 8}px, 100% - 9rem)`;
  }
  onMounted(place);
  useEventListener("scroll", place, { passive: true });
  useEventListener("resize", place, { passive: true });
  useResizeObserver(() => props.list, place);

  function choose(letter: string) {
    open.value = false;
    emit("jump", letter);
  }

  // Taking the focus back must not scroll away from where the jump went.
  function closed(event: Event) {
    event.preventDefault();
    (trigger.value?.$el as HTMLElement | undefined)?.focus({ preventScroll: true });
  }
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button
        ref="trigger"
        variant="outline"
        class="fixed right-0 z-30 size-11 rounded-r-none border-r-0 p-0 text-xs shadow-md md:hidden"
        :style="{ top }"
        :aria-label="$t('components.global.alphabet_rail.open')"
      >
        {{ $t("components.global.alphabet_rail.button") }}
      </Button>
    </PopoverTrigger>
    <PopoverContent
      side="left"
      :side-offset="4"
      :collision-padding="8"
      class="max-h-[--reka-popover-content-available-height] w-auto overflow-y-auto p-2 md:hidden"
      :aria-label="$t('components.global.alphabet_rail.label')"
      @close-auto-focus="closed"
    >
      <div class="flex items-center justify-between pl-2">
        <h2 class="text-sm font-medium">{{ $t("components.global.alphabet_rail.label") }}</h2>
        <Button variant="ghost" size="icon" class="size-11" :aria-label="$t('global.close')" @click="open = false">
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <div class="grid grid-cols-[repeat(6,2.75rem)]">
        <Button
          v-for="letter in ALPHABET"
          :key="letter"
          type="button"
          variant="ghost"
          class="size-11 p-0 text-base"
          :class="available && !available.has(letter) ? 'font-normal text-muted-foreground' : 'font-semibold'"
          :aria-label="$t('components.global.alphabet_rail.jump_to', { letter })"
          @click="choose(letter)"
        >
          {{ letter }}
        </Button>
      </div>
    </PopoverContent>
  </Popover>
</template>
