<script setup lang="ts">
  /**
   * Shows the name of an icon-only button on mouse hover and on keyboard focus.
   * Mounted once. A button with visible text, a `title` or a tooltip of its own is
   * left alone, and so is one whose menu is open.
   *
   * The name is painted by CSS and hidden from assistive technology, which reads it
   * from the button itself.
   */
  const DELAY = 200;

  const tip = ref<HTMLElement | null>(null);
  const name = ref("");
  const position = ref({ left: "0px", top: "0px" });
  let target: HTMLElement | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function hasVisibleText(button: HTMLElement) {
    const texts = document.createTreeWalker(button, NodeFilter.SHOW_TEXT);
    while (texts.nextNode()) {
      const parent = texts.currentNode.parentElement;
      if (texts.currentNode.textContent?.trim() && parent && !parent.closest(".sr-only") && parent.offsetWidth > 1) {
        return true;
      }
    }
    return false;
  }

  function buttonAt(node: EventTarget | null) {
    const button = node instanceof Element ? node.closest<HTMLElement>("button, a, [role='button']") : null;
    const label = button?.getAttribute("aria-label") || button?.querySelector(".sr-only")?.textContent?.trim();
    if (!button || !label || button.title || button.closest("[data-grace-area-trigger]")) return undefined;
    if (button.getAttribute("aria-expanded") === "true" || hasVisibleText(button)) return undefined;
    return { button, label };
  }

  function hide() {
    clearTimeout(timer);
    target = undefined;
    name.value = "";
  }

  async function show(button: HTMLElement, label: string) {
    if (!button.isConnected) return hide();
    name.value = label;
    await nextTick();
    if (!tip.value || target !== button) return;
    const at = button.getBoundingClientRect();
    const { width, height } = tip.value.getBoundingClientRect();
    const left = Math.min(
      Math.max(8, at.left + (at.width - width) / 2),
      document.documentElement.clientWidth - width - 8
    );
    const above = at.top - height - 4;
    position.value = { left: `${left}px`, top: `${above < 8 ? at.bottom + 4 : above}px` };
  }

  useEventListener(document, "pointerover", (event: PointerEvent) => {
    if (event.pointerType !== "mouse" || event.buttons) return;
    const found = buttonAt(event.target);
    if (found?.button === target) return;
    hide();
    if (!found) return;
    target = found.button;
    timer = setTimeout(() => show(found.button, found.label), DELAY);
  });
  useEventListener(document, "focusin", (event: FocusEvent) => {
    const found = buttonAt(event.target);
    hide();
    if (!found?.button.matches(":focus-visible")) return;
    target = found.button;
    show(found.button, found.label);
  });
  useEventListener(document, "focusout", hide);
  useEventListener(document, "pointerdown", hide, { capture: true });
  useEventListener(document, "scroll", hide, { capture: true, passive: true });
  useEventListener(
    document,
    "keydown",
    (event: KeyboardEvent) => {
      if (["Escape", "Enter", " "].includes(event.key)) hide();
    },
    { capture: true }
  );
  // Leaving the page sends no further event to it.
  useEventListener(document.documentElement, "mouseleave", hide);
  useEventListener(window, "blur", hide);
  onBeforeUnmount(hide);
</script>

<template>
  <Teleport to="body">
    <div
      v-if="name"
      ref="tip"
      aria-hidden="true"
      data-icon-tooltip
      :data-name="name"
      :style="position"
      class="pointer-events-none fixed z-[100] max-w-xs rounded-md border bg-popover px-3 py-1.5 text-sm text-popover-foreground shadow-md before:content-[attr(data-name)]"
    />
  </Teleport>
</template>
