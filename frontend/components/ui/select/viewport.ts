import { SelectViewport as RekaSelectViewport } from "reka-ui";
import { defineComponent, type SetupContext, type VNode } from "vue";

type Render = (...args: unknown[]) => VNode;
const { setup } = RekaSelectViewport as unknown as { setup: (props: object, context: SetupContext) => Render };

/**
 * Reka's viewport without the style element it renders next to the list, which only
 * hides the scrollbar: SelectContent does that with classes. After opening a link to
 * a #section, WebKit scrolls back to that section whenever a style element is added,
 * until the page is scrolled by hand. A list further down then opened off screen.
 */
export const SelectViewport = defineComponent({
  ...(RekaSelectViewport as object),
  name: "SelectViewport",
  // The list takes the attributes itself, as next to the style element.
  inheritAttrs: false,
  setup(props: object, context: SetupContext) {
    const render = setup(props, context);
    return (...args: unknown[]) => (render(...args).children as VNode[])[0];
  },
}) as unknown as typeof RekaSelectViewport;
