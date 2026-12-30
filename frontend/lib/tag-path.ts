import { joinPath } from "./path";
import { compareNames } from "./list-controls";

type TagNode = { id: string; name: string; parentId?: string | null };

/** The tags in the order of their paths, each with the path that leads to it. */
export function flatTags<T extends TagNode>(tags: T[]): (T & { treeString: string })[] {
  const byId = new Map(tags.map(tag => [tag.id, tag]));
  const path = (tag: T) => {
    const names: string[] = [];
    const seen = new Set<string>();
    // A parent that is its own ancestor, in old data, would never end.
    for (let at: T | undefined = tag; at && !seen.has(at.id); at = byId.get(at.parentId ?? "")) {
      seen.add(at.id);
      names.unshift(at.name);
    }
    return names;
  };
  return tags
    .map(tag => ({ tag, names: path(tag) }))
    .sort((a, b) => {
      for (let i = 0; i < Math.min(a.names.length, b.names.length); i++) {
        const order = compareNames(a.names[i]!, b.names[i]!);
        if (order) return order;
      }
      return a.names.length - b.names.length;
    })
    .map(({ tag, names }) => ({ ...tag, treeString: joinPath(names) }));
}
