import { defineComponent, ref, type PropType } from "vue";

export type AiDescriptionSlot = {
  /** The text to show. */
  text: string;
  /** Asks first, then clears. Does nothing while a clear is under way. */
  clear: () => Promise<void>;
  clearing: boolean;
};

/**
 * The AI Description of an item: text enrichment wrote, which a person can
 * read and clear but never edit. It renders nothing when the text is empty.
 * The markup comes from the default slot.
 */
export const AiDescriptionBlock = defineComponent({
  name: "AiDescriptionBlock",
  props: {
    text: { type: String, default: "" },
    /** Resolves true when the person agreed to clear the text. */
    confirm: { type: Function as PropType<() => Promise<boolean>>, required: true },
    /** Clears the stored text; resolves false when that failed. */
    clear: { type: Function as PropType<() => Promise<boolean>>, required: true },
  },
  emits: { cleared: () => true },
  setup(props, { slots, emit }) {
    const clearing = ref(false);
    async function clear() {
      if (clearing.value) return;
      clearing.value = true;
      try {
        if (!(await props.confirm())) return;
        if (await props.clear()) emit("cleared");
      } finally {
        clearing.value = false;
      }
    }
    return () =>
      props.text.trim()
        ? slots.default?.({ text: props.text, clear, clearing: clearing.value } satisfies AiDescriptionSlot)
        : null;
  },
});
