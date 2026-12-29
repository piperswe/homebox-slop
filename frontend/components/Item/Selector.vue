<template>
  <div class="flex flex-col gap-1">
    <!-- An empty <label> would give the combobox an empty name; skip it so
         the button's own text (selection or placeholder) names it. -->
    <Label v-if="label" :for="id" class="px-1">
      {{ label }}
    </Label>
    <Popover v-model:open="open">
      <div class="relative">
        <PopoverTrigger as-child>
          <Button
            :id="id"
            type="button"
            variant="outline"
            role="combobox"
            :aria-expanded="open"
            :aria-label="!label && ariaLabel ? ariaLabel : undefined"
            :class="cn('w-full justify-between', !displayValue(value) && 'text-placeholder')"
          >
            <span :class="cn('min-w-0 flex-auto truncate text-left', selected && 'pr-8')">
              <slot name="display" v-bind="{ item: value }">
                {{ displayValue(value) || localizedPlaceholder }}
              </slot>
            </span>

            <ChevronsUpDown class="ml-2 size-4 shrink-0 opacity-50" />
          </Button>
        </PopoverTrigger>
        <button
          v-if="selected"
          type="button"
          class="absolute right-10 top-1/2 -translate-y-1/2 rounded p-1 hover:bg-primary/20"
          :aria-label="t('components.item.selector.clear')"
          @click="clearSelection"
        >
          <X class="size-4" />
        </button>
      </div>
      <PopoverContent class="w-[--reka-popper-anchor-width] p-0">
        <div class="flex size-full flex-col overflow-hidden rounded-md bg-popover text-popover-foreground">
          <div class="flex items-center px-3">
            <!-- Keep the input and existing options stationary as a debounced
                 search starts; progress replaces the same-size search icon. -->
            <div
              v-if="isLoading"
              class="mr-2 size-4 shrink-0 animate-spin rounded-full border-2 border-primary border-t-transparent"
              aria-hidden="true"
            />
            <Search v-else class="mr-2 size-4 shrink-0 opacity-50" aria-hidden="true" />
            <span v-if="isLoading" role="status" class="sr-only">{{ t("components.item.selector.searching") }}</span>
            <input
              ref="searchInput"
              v-model="search"
              type="text"
              role="combobox"
              autocomplete="off"
              aria-autocomplete="list"
              aria-expanded="true"
              :aria-label="localizedSearchPlaceholder"
              :aria-controls="listboxId"
              :aria-activedescendant="activeOptionId"
              :placeholder="localizedSearchPlaceholder"
              class="flex h-11 w-full rounded-md bg-transparent py-3 text-base outline-none md:text-sm"
              @keydown="onSearchKeydown"
            />
          </div>
          <p v-if="filtered.length === 0" role="status" class="p-4 text-center text-sm">
            {{ isLoading ? t("components.item.selector.searching") : localizedNoResultsText }}
          </p>
          <div
            :id="listboxId"
            ref="viewport"
            role="listbox"
            :aria-label="label || ariaLabel || localizedPlaceholder"
            :aria-busy="isLoading"
            class="max-h-[300px] overflow-y-auto overflow-x-hidden [overflow-anchor:none]"
            @scroll.passive="onScroll"
          >
            <div v-if="topPadding > 0" aria-hidden="true" :style="{ height: topPadding + 'px' }" />
            <div
              v-for="entry in visibleItems"
              :id="optionId(entry.index)"
              :key="entry.key"
              role="option"
              :aria-selected="selected === entry.key"
              :aria-posinset="entry.index + 1"
              :aria-setsize="filtered.length"
              :aria-disabled="isLoading || undefined"
              :data-state="selected === entry.key ? 'checked' : 'unchecked'"
              :data-highlighted="activeKey === entry.key ? '' : undefined"
              :style="{ height: itemHeightPx + 'px' }"
              class="relative flex cursor-default select-none items-center rounded-sm px-2 py-1.5 text-sm outline-none data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground"
              @pointermove="activeKey = entry.key"
              @pointerdown="beginPointer($event, entry.key)"
              @mousedown.prevent
              @click="onOptionClick($event, entry.key)"
            >
              <Check :class="cn('mr-2 h-4 w-4 shrink-0', selected === entry.key ? 'opacity-100' : 'opacity-0')" />
              <slot name="display" v-bind="{ item: entry.item }">
                {{ displayValue(entry.item) }}
              </slot>
            </div>
            <div v-if="bottomPadding > 0" aria-hidden="true" :style="{ height: bottomPadding + 'px' }" />
          </div>
        </div>
      </PopoverContent>
    </Popover>
  </div>
</template>

<script setup lang="ts">
  import { computed, nextTick, ref, watch } from "vue";
  import { Check, ChevronsUpDown, Search, X } from "lucide-vue-next";
  import { useEventListener, useVModel } from "@vueuse/core";
  import {
    itemDisplay,
    itemKey as selectorKey,
    selectedKey,
    filterSelectorItems,
    useSelectorSearch,
    type SelectorItem,
    type SelectorObject,
  } from "~/lib/item-selector";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Label } from "~/components/ui/label";
  import { Popover, PopoverContent, PopoverTrigger } from "~/components/ui/popover";
  import { cn } from "~/lib/utils";
  import type { ItemSearchOutcome } from "~/composables/use-item-search";

  const { t } = useI18n();
  const route = useRoute();
  const auth = useAuthContext();
  const { selectedId: collectionId } = useCollections();
  const preferences = useViewPreferences();

  type ItemsObject = SelectorObject;

  interface Props {
    label?: string;
    /** Accessible name when no visible label is shown. */
    ariaLabel?: string;
    modelValue?: string | ItemsObject | null | undefined;
    items?: ItemsObject[] | string[];
    itemText?: string;
    itemValue?: string;
    search?: string;
    searchPlaceholder?: string;
    noResultsText?: string;
    placeholder?: string;
    excludeItems?: ItemsObject[];
    isLoading?: boolean;
    searchOutcome?: ItemSearchOutcome;
    triggerSearch?: () => Promise<boolean>;
    itemHeight?: number;
  }

  const emit = defineEmits(["update:modelValue", "update:search"]);
  const props = withDefaults(defineProps<Props>(), {
    label: "",
    ariaLabel: "",
    modelValue: "",
    items: () => [],
    itemText: "text",
    itemValue: "value",
    search: "",
    searchPlaceholder: undefined,
    noResultsText: undefined,
    placeholder: undefined,
    excludeItems: undefined,
    isLoading: false,
    searchOutcome: undefined,
    triggerSearch: undefined,
    itemHeight: 32,
  });

  const id = useId();
  const open = ref(false);
  const listboxId = `${id}-options`;
  const searchInput = ref<HTMLInputElement | null>(null);
  const viewport = ref<HTMLElement | null>(null);
  const search = useSelectorSearch(props, emit);
  const value = useVModel(props, "modelValue", emit);
  const hasInitialSearch = ref(false);

  const localizedSearchPlaceholder = computed(
    () => props.searchPlaceholder ?? t("components.item.selector.search_placeholder")
  );
  const localizedNoResultsText = computed(() => props.noResultsText ?? t("components.item.selector.no_results"));
  const localizedPlaceholder = computed(() => props.placeholder ?? t("components.item.selector.placeholder"));

  // Trigger search when popover opens for the first time if no results exist
  async function handlePopoverOpen() {
    if (hasInitialSearch.value || props.items.length !== 0 || !props.triggerSearch) return;

    try {
      const success = await props.triggerSearch();
      if (success) {
        // Only mark as attempted after successful completion
        hasInitialSearch.value = true;
      }
      // If not successful, leave hasInitialSearch false to allow retries
    } catch (err) {
      console.error("triggerSearch failed:", err);
      // Leave hasInitialSearch false to allow retries on subsequent opens
    }
  }

  watch(open, async isOpen => {
    if (isOpen) {
      void handlePopoverOpen();
      await nextTick();
      searchInput.value?.focus();
    } else {
      search.value = "";
    }
  });

  function displayValue(item: SelectorItem | null | undefined): string {
    return itemDisplay(item, props.itemText);
  }

  function itemKey(item: SelectorItem): string {
    return selectorKey(item, props.itemValue, props.itemText);
  }

  const selected = computed(() => selectedKey(value.value, props.items, props.itemValue, props.itemText));
  const filtered = computed(() =>
    filterSelectorItems(props.items, search.value, props.excludeItems, props.itemValue, props.itemText)
  );
  const itemsByKey = computed(() => new Map(filtered.value.map(item => [itemKey(item), item])));
  const filteredKeys = computed(() => [...itemsByKey.value.keys()]);
  const itemIndex = computed(() => new Map(filteredKeys.value.map((key, index) => [key, index])));
  const activeKey = ref("");
  const scrollTop = ref(0);
  const itemHeightPx = computed(() => (Number.isFinite(props.itemHeight) ? Math.max(1, props.itemHeight) : 32));
  const viewportHeight = computed(() => Math.min(300, filtered.value.length * itemHeightPx.value));
  const OVERSCAN = 5;
  const visibleRange = computed(() => {
    const total = filtered.value.length;
    const start = Math.max(0, Math.floor(scrollTop.value / itemHeightPx.value) - OVERSCAN);
    const end = Math.min(total, Math.ceil((scrollTop.value + viewportHeight.value) / itemHeightPx.value) + OVERSCAN);
    return { start: Math.min(start, total), end };
  });
  const visibleItems = computed(() =>
    filtered.value.slice(visibleRange.value.start, visibleRange.value.end).map((item, i) => ({
      item,
      key: itemKey(item),
      index: visibleRange.value.start + i,
    }))
  );
  const topPadding = computed(() => visibleRange.value.start * itemHeightPx.value);
  const bottomPadding = computed(() => (filtered.value.length - visibleRange.value.end) * itemHeightPx.value);
  const optionId = (index: number) => `${listboxId}-${index}`;
  const activeOptionId = computed(() => {
    const index = itemIndex.value.get(activeKey.value);
    if (index === undefined || index < visibleRange.value.start || index >= visibleRange.value.end) return undefined;
    return optionId(index);
  });

  function setScrollTop(top: number) {
    scrollTop.value = Math.max(0, Math.min(top, filtered.value.length * itemHeightPx.value - viewportHeight.value));
    if (viewport.value) viewport.value.scrollTop = scrollTop.value;
  }

  function activate(index: number) {
    if (!filteredKeys.value.length) {
      activeKey.value = "";
      return;
    }
    index = Math.max(0, Math.min(index, filteredKeys.value.length - 1));
    activeKey.value = filteredKeys.value[index]!;
    const top = index * itemHeightPx.value;
    const bottom = top + itemHeightPx.value;
    if (top < scrollTop.value) setScrollTop(top);
    else if (bottom > scrollTop.value + viewportHeight.value) setScrollTop(bottom - viewportHeight.value);
  }

  // A fresh result list or reopened popover has no valid old scroll offset.
  // Resolve the selected key over the *entire* result list before scrolling.
  watch(
    [open, selected, () => JSON.stringify(filteredKeys.value)],
    ([isOpen]) => {
      setScrollTop(0);
      if (isOpen) activate(search.value.trim() ? 0 : (itemIndex.value.get(selected.value) ?? 0));
      else activeKey.value = "";
    },
    { flush: "post" }
  );

  function onScroll(event: Event) {
    const el = event.currentTarget as HTMLElement;
    scrollTop.value = el.scrollTop;
    if (!filteredKeys.value.length) return;
    const firstVisible = Math.min(filteredKeys.value.length - 1, Math.ceil(el.scrollTop / itemHeightPx.value));
    const lastVisible = Math.max(
      firstVisible,
      Math.min(filteredKeys.value.length - 1, Math.floor((el.scrollTop + el.clientHeight) / itemHeightPx.value) - 1)
    );
    const current = itemIndex.value.get(activeKey.value);
    // Manual scroll must not leave a disconnected active descendant. Keep a
    // visibly highlighted option; Enter follows that, not a hidden old row.
    if (current === undefined || current < firstVisible) activeKey.value = filteredKeys.value[firstVisible]!;
    else if (current > lastVisible) activeKey.value = filteredKeys.value[lastVisible]!;
  }

  function onSearchKeydown(event: KeyboardEvent) {
    if (event.isComposing || event.keyCode === 229) return;
    if (!["ArrowDown", "ArrowUp", "Home", "End", "Enter"].includes(event.key)) return;
    event.preventDefault();
    event.stopPropagation();
    if (props.isLoading || !filteredKeys.value.length) return;
    const index = itemIndex.value.get(activeKey.value);
    switch (event.key) {
      case "ArrowDown":
        activate(index === undefined ? 0 : index + 1);
        break;
      case "ArrowUp":
        activate(index === undefined ? filteredKeys.value.length - 1 : index - 1);
        break;
      case "Home":
        activate(0);
        break;
      case "End":
        activate(filteredKeys.value.length - 1);
        break;
      case "Enter": {
        // The active option must already be rendered and visibly highlighted.
        // A pending scroll or list replacement cannot select an unseen row.
        const list = viewport.value;
        const option = activeOptionId.value && list?.ownerDocument.getElementById(activeOptionId.value);
        if (list && option && list.contains(option) && option.hasAttribute("data-highlighted")) {
          const rowBounds = option.getBoundingClientRect();
          const listBounds = list.getBoundingClientRect();
          if (rowBounds.top >= listBounds.top - 1 && rowBounds.bottom <= listBounds.bottom + 1) {
            select(activeKey.value, false);
          }
        }
        break;
      }
    }
  }

  // Pointer activation is intentionally distinct from keyboard activation. A
  // real press on a visible, eligible row may span a pending search, but
  // never commits until the matching query confirms that key is eligible.
  type PointerChoice = {
    pointerId: number;
    key: string;
    x: number;
    y: number;
    query: string;
    selection: string;
    context: string;
    outcomeRevision: number;
    waitedForSearch: boolean;
  };
  let pressed: PointerChoice | null = null;
  let released: PointerChoice | null = null;
  const context = computed(() =>
    JSON.stringify([auth.sessionVersion, collectionId.value, preferences.value.collectionId, route.fullPath])
  );
  const MOVE_TOLERANCE = 8;

  function cancelPointer() {
    pressed = null;
    released = null;
  }

  function stillEligible(choice: PointerChoice) {
    return (
      open.value &&
      choice.context === context.value &&
      choice.query === search.value &&
      choice.selection === selected.value &&
      itemsByKey.value.has(choice.key)
    );
  }

  function beginPointer(event: PointerEvent, key: string) {
    cancelPointer();
    const row = event.currentTarget as HTMLElement;
    const list = viewport.value;
    if (event.button !== 0 || !event.isPrimary || !open.value || !list?.contains(row) || !itemsByKey.value.has(key))
      return;
    const rowRect = row.getBoundingClientRect();
    const listRect = list.getBoundingClientRect();
    // A virtual overscan row outside the viewport is not a valid hit target.
    if (
      event.clientX < Math.max(rowRect.left, listRect.left) ||
      event.clientX > Math.min(rowRect.right, listRect.right) ||
      event.clientY < Math.max(rowRect.top, listRect.top) ||
      event.clientY > Math.min(rowRect.bottom, listRect.bottom)
    )
      return;
    pressed = {
      pointerId: event.pointerId,
      key,
      x: event.clientX,
      y: event.clientY,
      query: search.value,
      selection: selected.value,
      context: context.value,
      outcomeRevision: props.searchOutcome?.revision ?? 0,
      waitedForSearch: props.isLoading,
    };
  }

  function movedTooFar(choice: PointerChoice, event: PointerEvent) {
    return Math.hypot(event.clientX - choice.x, event.clientY - choice.y) > MOVE_TOLERANCE;
  }

  function commitReleased() {
    if (props.isLoading || !released) return;
    const choice = released;
    if (!stillEligible(choice)) {
      released = null;
      return;
    }
    // A response for an older queued query (or unchanged stale results on
    // failure) cannot authorize this gesture. Wait for a new completion of
    // this exact query; a failed matching request discards the gesture.
    if (choice.waitedForSearch) {
      const outcome = props.searchOutcome;
      if (!outcome || outcome.revision <= choice.outcomeRevision || outcome.query !== choice.query) return;
      if (!outcome.success) {
        released = null;
        return;
      }
    }
    released = null;
    select(choice.key, true);
  }

  useEventListener(
    "pointermove",
    event => {
      if (pressed?.pointerId === event.pointerId && movedTooFar(pressed, event)) cancelPointer();
    },
    { capture: true }
  );
  useEventListener(
    "pointerup",
    event => {
      if (pressed?.pointerId !== event.pointerId) return;
      const choice = pressed;
      pressed = null;
      if (movedTooFar(choice, event) || !stillEligible(choice)) return;
      choice.waitedForSearch ||= props.isLoading;
      released = choice;
      // A pending request must settle before we decide that the
      // originally pressed logical key is still eligible. No timer or fallback
      // to whichever row now happens to be under the pointer.
      commitReleased();
    },
    { capture: true }
  );
  useEventListener(
    "pointercancel",
    event => {
      if (pressed?.pointerId === event.pointerId) cancelPointer();
    },
    { capture: true }
  );
  useEventListener("blur", cancelPointer);
  watch([open, selected, search], cancelPointer, { flush: "sync" });
  watch(
    context,
    () => {
      cancelPointer();
      open.value = false;
    },
    { flush: "sync" }
  );
  watch(
    filteredKeys,
    keys => {
      if ((pressed && !keys.includes(pressed.key)) || (released && !keys.includes(released.key))) cancelPointer();
    },
    { flush: "sync" }
  );
  watch(
    () => props.isLoading,
    loading => {
      if (!loading) return;
      if (pressed) pressed.waitedForSearch = true;
      if (released) released.waitedForSearch = true;
    },
    { flush: "sync" }
  );
  watch([() => props.isLoading, () => props.searchOutcome], commitReleased, {
    flush: "post",
  });

  function onOptionClick(event: MouseEvent, key: string) {
    // Pointer clicks resolve through the captured gesture above, not the row
    // index at click time. A non-pointer accessibility activation is allowed
    // only against the current nonpending visible option.
    if (event.detail !== 0 || props.isLoading) return;
    const row = event.currentTarget as HTMLElement;
    const list = viewport.value;
    if (!list?.contains(row)) return;
    const rowRect = row.getBoundingClientRect();
    const listRect = list.getBoundingClientRect();
    if (rowRect.bottom <= listRect.top || rowRect.top >= listRect.bottom) return;
    select(key, false);
  }

  function select(key: string, pointer: boolean) {
    if (props.isLoading) return;
    const item = itemsByKey.value.get(key);
    if (!item) return;
    if (key !== selected.value) value.value = item;
    // Enter on the highlighted current selection preserves it. A direct
    // pointer re-selection can still toggle it off, or use the clear button.
    else if (pointer) value.value = null;
    open.value = false;
  }

  function clearSelection() {
    value.value = null;
    search.value = "";
    open.value = false;
  }
</script>
