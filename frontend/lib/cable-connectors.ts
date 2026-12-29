type Named = { key: string; label: string; aliases?: readonly string[] };

const plain = (text: string) => text.toLocaleLowerCase().replace(/[^\p{L}\p{N}]+/gu, "");

/** Finds connectors by name, by another common name ("RJ45") or by key. */
export function filterConnectors<T extends Named>(connectors: readonly T[], search: string) {
  const query = plain(search);
  if (!query) return [...connectors];
  return connectors.filter(({ label, key, aliases }) =>
    [label, key, ...(aliases ?? [])].some(name => plain(name).includes(query))
  );
}
