<script setup lang="ts">
  import { ALPHABET } from "~/lib/alphabet";

  defineProps<{
    /** Letters with entries; others are dimmed. All are lit when omitted. */
    available?: Set<string>;
  }>();

  const emit = defineEmits<{ (e: "jump", letter: string): void }>();

  const rail = ref<HTMLElement | null>(null);
  const scrubbing = ref<string | null>(null);

  let pointerId: number | null = null;

  function letterAt(clientY: number): string | null {
    let nearest: string | null = null;
    let gap = Infinity;
    const buttons = rail.value?.querySelectorAll("button");
    if (!buttons) return null;
    for (const [index, button] of buttons.entries()) {
      const { top, bottom } = button.getBoundingClientRect();
      const letter = ALPHABET[index]!;
      if (clientY >= top && clientY < bottom) return letter;
      const distance = Math.min(Math.abs(top - clientY), Math.abs(bottom - clientY));
      if (distance < gap) {
        nearest = letter;
        gap = distance;
      }
    }
    return nearest;
  }

  function start(event: PointerEvent) {
    if (!rail.value || event.button !== 0 || pointerId !== null) return;
    rail.value.setPointerCapture(event.pointerId);
    pointerId = event.pointerId;
    scrubbing.value = letterAt(event.clientY);
  }

  function drag(event: PointerEvent) {
    if (event.pointerId === pointerId) scrubbing.value = letterAt(event.clientY);
  }

  function clear() {
    pointerId = null;
    scrubbing.value = null;
  }

  function finish(event: PointerEvent) {
    if (event.pointerId !== pointerId) return;
    const letter = letterAt(event.clientY);
    clear();
    if (letter !== null) emit("jump", letter);
  }

  function cancel(event: PointerEvent) {
    if (event.pointerId === pointerId) clear();
  }

  function lostCapture(event: PointerEvent) {
    if (event.target === rail.value) cancel(event);
  }

  // Keyboard and assistive technology click without a pointer (detail 0).
  function click(event: MouseEvent, letter: string) {
    if (event.detail === 0) emit("jump", letter);
  }
</script>

<template>
  <nav
    ref="rail"
    :aria-label="$t('components.global.alphabet_rail.label')"
    class="fixed right-0 top-1/2 z-30 flex h-[min(30rem,70dvh)] w-6 -translate-y-1/2 touch-none select-none flex-col rounded-l-md border bg-background/90 md:hidden"
    @pointerdown="start"
    @pointermove="drag"
    @pointerup="finish"
    @pointercancel="cancel"
    @lostpointercapture="lostCapture"
  >
    <button
      v-for="letter in ALPHABET"
      :key="letter"
      type="button"
      class="min-h-0 flex-1 text-[10px] font-semibold leading-none"
      :class="available && !available.has(letter) ? 'text-muted-foreground/40' : 'text-foreground'"
      :aria-label="$t('components.global.alphabet_rail.jump_to', { letter })"
      @click="click($event, letter)"
    >
      {{ letter }}
    </button>
    <div
      v-if="scrubbing"
      aria-hidden="true"
      class="pointer-events-none absolute right-10 top-1/2 flex size-14 -translate-y-1/2 items-center justify-center rounded-full bg-primary text-2xl font-bold text-primary-foreground"
    >
      {{ scrubbing }}
    </div>
  </nav>
</template>
