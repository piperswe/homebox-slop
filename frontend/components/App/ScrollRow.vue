<script setup lang="ts">
  import MdiChevronLeft from "~icons/mdi/chevron-left";
  import MdiChevronRight from "~icons/mdi/chevron-right";

  /**
   * A row of tabs. On a phone it is one line that scrolls sideways, with an arrow at
   * an edge that has more; from `md` it wraps. The current and the focused entry are
   * brought into view, sideways only, and never selected or focused by that.
   */
  defineProps<{ muted?: boolean }>();

  const row = ref<HTMLElement | null>(null);
  const before = ref(false);
  const after = ref(false);

  function measure() {
    const element = row.value;
    if (!element) return;
    before.value = element.scrollLeft > 4;
    after.value = element.scrollLeft + element.clientWidth < element.scrollWidth - 4;
  }

  function reveal(target?: Element | null) {
    const element = row.value;
    if (!element || !target || element.scrollWidth <= element.clientWidth) return measure();
    const frame = element.getBoundingClientRect();
    const box = target.getBoundingClientRect();
    // Clear of the arrows, which lie over the ends.
    const edge = 48;
    if (box.left < frame.left + edge) element.scrollLeft += box.left - frame.left - edge;
    else if (box.right > frame.right - edge) element.scrollLeft += box.right - frame.right + edge;
    measure();
  }

  let current: Element | null | undefined;
  // The entry to keep in view: the focused or the current one, whichever came last.
  let kept: Element | null | undefined;

  function revealCurrent() {
    const found = row.value?.querySelector('[aria-selected="true"], [aria-current]');
    if (found !== current) current = kept = found;
    settle();
  }

  function onFocus(event: FocusEvent) {
    kept = event.target as Element;
    reveal(kept);
  }

  // An entry that arrives later, or a new width, can push the entry in use out of view.
  function settle() {
    reveal(kept?.isConnected ? kept : current);
  }

  onMounted(revealCurrent);
  // The entries change their state themselves, not through this component.
  useMutationObserver(row, revealCurrent, {
    subtree: true,
    childList: true,
    attributes: true,
    attributeFilter: ["aria-selected", "aria-current"],
  });
  useResizeObserver(row, settle);

  function page(direction: 1 | -1) {
    row.value?.scrollBy({ left: direction * row.value.clientWidth * 0.7, behavior: "smooth" });
  }
</script>

<template>
  <div class="relative min-w-0">
    <div
      ref="row"
      data-scroll-row
      class="flex gap-1 overflow-x-auto [scrollbar-width:none] md:flex-wrap md:overflow-visible [&::-webkit-scrollbar]:hidden max-md:[&_*]:shrink-0 max-md:[&_*]:whitespace-nowrap"
      @scroll.passive="measure"
      @focusin="onFocus"
      @focusout="kept = current"
    >
      <slot />
    </div>
    <!-- For a finger or a mouse. The keyboard and a screen reader reach the entries themselves. -->
    <div
      v-if="before"
      aria-hidden="true"
      class="absolute inset-y-0 left-0 flex w-10 cursor-pointer items-center justify-start rounded-l-md bg-gradient-to-r from-60% to-transparent md:hidden"
      :class="muted ? 'from-muted' : 'from-background-accent'"
      @click="page(-1)"
    >
      <MdiChevronLeft class="size-6" />
    </div>
    <div
      v-if="after"
      aria-hidden="true"
      class="absolute inset-y-0 right-0 flex w-10 cursor-pointer items-center justify-end rounded-r-md bg-gradient-to-l from-60% to-transparent md:hidden"
      :class="muted ? 'from-muted' : 'from-background-accent'"
      @click="page(1)"
    >
      <MdiChevronRight class="size-6" />
    </div>
  </div>
</template>
