import { SaxesParser } from "saxes";

export type XMLNode = { name: string; attrs: Record<string, string>; children: (XMLNode | string)[] };

export function parseXML(text: string): XMLNode {
  const parser = new SaxesParser({ xmlns: false });
  const stack: XMLNode[] = [];
  let root: XMLNode | undefined;
  let nodes = 0;
  parser.on("doctype", declaration => {
    // Some document formats use a standard PUBLIC doctype. No declaration
    // with an internal subset is needed by the preview formats.
    if (declaration.includes("[")) throw new Error("XML entity declarations are unsupported");
  });
  parser.on("opentag", tag => {
    if (++nodes > 100_000 || stack.length >= 64) throw new Error("XML exceeds the preview limits");
    const node = { name: tag.name.split(":").pop()!, attrs: tag.attributes, children: [] };
    stack.at(-1)?.children.push(node);
    stack.push(node);
    root ??= node;
  });
  parser.on("closetag", () => stack.pop());
  const append = (value: string) => {
    if (++nodes > 100_000) throw new Error("XML exceeds the preview limits");
    stack.at(-1)?.children.push(value);
  };
  parser.on("text", append);
  parser.on("cdata", append);
  parser.write(text).close();
  if (!root) throw new Error("Empty XML");
  return root;
}

export function elements(node: XMLNode, name?: string): XMLNode[] {
  return node.children.filter((child): child is XMLNode => typeof child !== "string" && (!name || child.name === name));
}

export function* descendants(node: XMLNode, name: string): Generator<XMLNode> {
  for (const child of elements(node)) {
    if (child.name === name) yield child;
    yield* descendants(child, name);
  }
}

export function nodeText(node: XMLNode): string {
  return node.children.map(child => (typeof child === "string" ? child : nodeText(child))).join("");
}
