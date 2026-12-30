<script setup lang="ts">
  import { ALPHABET } from "~/lib/alphabet";
  import MdiClose from "~icons/mdi/close";
  import { Button } from "@/components/ui/button";
  import { useConnectivity } from "~~/composables/use-connectivity";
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

  // Half way up the screen, but not over the controls above the list or the bars at the
  // bottom. It hides where they leave no room, on a short screen.
  const top = ref("50%");
  const covered = ref(false);
  function place() {
    const start = (props.list?.querySelector("[data-list-row]") ?? props.list)?.getBoundingClientRect().top ?? 0;
    // 44 px, and more with larger text.
    const height = (trigger.value?.$el as HTMLElement | undefined)?.offsetHeight || 44;
    const edges = [...document.querySelectorAll("[data-bottom-tab-bar], [data-offline-banner]")]
      .map(element => element.getBoundingClientRect())
      .filter(box => box.height > 0)
      .map(box => box.top);
    const floor = Math.min(innerHeight, ...edges);
    const ceiling = Math.max(
      0,
      document.querySelector("header[data-no-pull-refresh]")?.getBoundingClientRect().bottom ?? 0
    );
    const wanted = Math.max((innerHeight - height) / 2, start + 8);
    const y = Math.max(ceiling, Math.min(wanted, floor - height - 8));
    const bar = props.list?.querySelector("[data-bulk-bar]");
    top.value = `${Math.round(y)}px`;
    covered.value = y + height > Math.min(floor, bar?.getBoundingClientRect().top ?? floor);
  }
  onMounted(place);
  useEventListener("scroll", place, { passive: true });
  useEventListener("resize", place, { passive: true });
  // Loading rows and opening the bar both change its size.
  useResizeObserver(() => props.list, place);
  useResizeObserver(() => trigger.value?.$el as HTMLElement | undefined, place);
  const { readOnly } = useConnectivity();
  watch(readOnly, place, { flush: "post" });

  function choose(letter: string) {
    open.value = false;
    emit("jump", letter);
  }

  // Taking the focus back must not scroll away from where the jump went. A tap
  // elsewhere keeps the focus that it gave.
  let leftOutside = false;
  watch(open, now => {
    if (now) leftOutside = false;
  });
  function closed(event: Event) {
    event.preventDefault();
    if (!leftOutside) (trigger.value?.$el as HTMLElement | undefined)?.focus({ preventScroll: true });
  }
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button
        ref="trigger"
        variant="outline"
        class="fixed right-0 z-30 size-11 rounded-r-none border-r-0 p-0 text-xs shadow-md md:hidden"
        :class="{ invisible: covered }"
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
      class="w-auto max-w-[--reka-popover-content-available-width] p-2 md:hidden"
      :aria-label="$t('components.global.alphabet_rail.label')"
      @interact-outside="leftOutside = true"
      @close-auto-focus="closed"
    >
      <div class="flex items-center justify-between pl-2">
        <h2 class="text-sm font-medium">{{ $t("components.global.alphabet_rail.label") }}</h2>
        <Button variant="ghost" size="icon" class="size-11" :aria-label="$t('global.close')" @click="open = false">
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <!-- Six in a row, and fewer where larger text leaves no room. -->
      <div class="grid w-[16.5rem] max-w-full grid-cols-[repeat(auto-fill,2.75rem)] justify-center">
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
