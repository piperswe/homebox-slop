const plain = (name: string) => name.trim().toLocaleLowerCase();

/** A record in the list, other than `self`, that is called the same, whatever the case and outer spaces. */
export function sameNameIn<T extends { id: string; name: string }>(
  records: T[],
  name: string | null | undefined,
  self?: string
): T | undefined {
  const wanted = plain(name ?? "");
  return wanted ? records.find(record => record.id !== self && plain(record.name) === wanted) : undefined;
}
