import { createRenderer, h, nextTick } from "@vue/runtime-core";
import { describe, expect, it, vi } from "vitest";
import { AiDescriptionBlock, type AiDescriptionSlot } from "./ai-description";

// A renderer over plain objects: enough to mount the block without a DOM.
type Node = { text: string; children: Node[]; parent: Node | null };
const node = (text = ""): Node => ({ text, children: [], parent: null });
const detach = (child: Node) => {
  const siblings = child.parent?.children;
  if (siblings) siblings.splice(siblings.indexOf(child), 1);
  child.parent = null;
};
const { createApp } = createRenderer<Node, Node>({
  createElement: () => node(),
  createText: text => node(text),
  createComment: () => node(),
  setText: (n, text) => void (n.text = text),
  setElementText: (n, text) => void (n.text = text),
  insert: (child, parent, anchor) => {
    detach(child);
    child.parent = parent;
    const at = anchor ? parent.children.indexOf(anchor) : -1;
    parent.children.splice(at === -1 ? parent.children.length : at, 0, child);
  },
  remove: detach,
  patchProp: () => {},
  parentNode: n => n.parent,
  nextSibling: n => n.parent?.children[n.parent.children.indexOf(n) + 1] ?? null,
});
const textOf = (n: Node): string => n.text + n.children.map(textOf).join("");

function mount(text: string, answers: { confirm?: boolean; clear?: boolean } = {}) {
  const confirm = vi.fn(async () => answers.confirm ?? true);
  const clear = vi.fn(async () => answers.clear ?? true);
  const cleared = vi.fn();
  let slot: AiDescriptionSlot | undefined;
  const root = node();
  createApp({
    render: () =>
      h(
        AiDescriptionBlock,
        { text, confirm, clear, onCleared: cleared },
        {
          default: (props: AiDescriptionSlot) => {
            slot = props;
            return h("section", [h("h3", "AI Description"), h("p", props.text), h("button", "Clear")]);
          },
        }
      ),
  }).mount(root);
  return { root, confirm, clear, cleared, slot: () => slot };
}

describe("AiDescriptionBlock", () => {
  it("shows the text with its label and a Clear button", () => {
    const block = mount("A cordless drill with two batteries.");
    expect(textOf(block.root)).toBe("AI DescriptionA cordless drill with two batteries.Clear");
  });

  it("renders nothing when there is no text", () => {
    expect(textOf(mount("").root)).toBe("");
    expect(textOf(mount("  \n").root)).toBe("");
  });

  it("clears after the person confirms", async () => {
    const block = mount("A cordless drill.");
    await block.slot()!.clear();
    expect(block.confirm).toHaveBeenCalledTimes(1);
    expect(block.clear).toHaveBeenCalledTimes(1);
    expect(block.cleared).toHaveBeenCalledTimes(1);
  });

  it("leaves the text alone when the person declines", async () => {
    const block = mount("A cordless drill.", { confirm: false });
    await block.slot()!.clear();
    expect(block.clear).not.toHaveBeenCalled();
    expect(block.cleared).not.toHaveBeenCalled();
    expect(textOf(block.root)).toContain("A cordless drill.");
  });

  it("does not report a clear that failed", async () => {
    const block = mount("A cordless drill.", { clear: false });
    await block.slot()!.clear();
    expect(block.clear).toHaveBeenCalledTimes(1);
    expect(block.cleared).not.toHaveBeenCalled();
  });

  it("ignores a second press while the first is being answered", async () => {
    const block = mount("A cordless drill.");
    const first = block.slot()!.clear();
    await nextTick();
    expect(block.slot()!.clearing).toBe(true);
    await block.slot()!.clear();
    await first;
    expect(block.confirm).toHaveBeenCalledTimes(1);
    expect(block.clear).toHaveBeenCalledTimes(1);
  });
});
