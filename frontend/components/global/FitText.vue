<script setup lang="ts">
  import { useResizeFrame } from "~/composables/use-resize-frame";

  // Text that must stay on one line, such as an amount of money: "$28,91" above
  // "8.74" reads as two figures. It shrinks to fit the width it is given.
  const MIN_SCALE = 0.5;

  const box = ref<HTMLElement>();
  const text = ref<HTMLElement>();

  function fit() {
    if (!box.value || !text.value) return;
    const { style } = text.value;
    // Start from the full size, so that the result never depends on the last one.
    style.fontSize = "";
    style.whiteSpace = "";
    // The spare pixel absorbs the rounding of glyph widths.
    const available = box.value.clientWidth - 1;
    if (available <= 0) return;
    let scale = 1;
    // Glyphs do not scale exactly with the font size, so measure the result again.
    for (let pass = 0; pass < 4; pass++) {
      const { width } = text.value.getBoundingClientRect();
      if (width <= available) return;
      scale *= available / width;
      if (scale < MIN_SCALE) {
        // Too small to read. Two lines are better.
        style.fontSize = `${MIN_SCALE}em`;
        style.whiteSpace = "normal";
        return;
      }
      style.fontSize = `${scale}em`;
    }
  }

  useResizeFrame([box, text], fit);
</script>

<template>
  <span ref="box" class="block w-full min-w-0 text-center">
    <span ref="text" class="inline-block max-w-none whitespace-nowrap align-top"><slot /></span>
  </span>
</template>
