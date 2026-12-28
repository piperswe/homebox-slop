/** Live membership snapshots for the exact selected targets. Missing rows are unknown, not empty. */
export type TagMembership = Map<string, string[]>;

export async function loadTagMembership(
  ids: string[],
  get: (id: string) => Promise<{ error: boolean; fromCache?: boolean; data?: { tags?: { id: string }[] | null } }>,
  signal: AbortSignal,
  concurrency = 4
): Promise<TagMembership> {
  const membership: TagMembership = new Map();
  const targets = [...new Set(ids)];
  let next = 0;
  async function worker() {
    while (!signal.aborted && next < targets.length) {
      const id = targets[next++]!;
      try {
        const result = await get(id);
        if (!signal.aborted && !result.error && !result.fromCache && Array.isArray(result.data?.tags)) {
          membership.set(
            id,
            result.data.tags.map(tag => tag.id)
          );
        }
      } catch (error) {
        if (!signal.aborted) console.error("Could not load item tags", error);
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(targets.length, concurrency) }, worker));
  return membership;
}

export function tagChoices(ids: string[], membership: TagMembership) {
  const targets = [...new Set(ids)];
  const count = new Map<string, number>();
  for (const id of targets) {
    for (const tag of new Set(membership.get(id) ?? [])) count.set(tag, (count.get(tag) ?? 0) + 1);
  }
  return {
    alreadyOnEveryItem: [...count].filter(([, n]) => n === targets.length).map(([id]) => id),
    presentOnAnyItem: [...count.keys()],
    missing: targets.filter(id => !membership.has(id)).length,
  };
}

export function patchTagIds(current: string[], add: string[], remove: string[]): string[] {
  const removed = new Set(remove);
  return [...new Set([...current, ...add])].filter(id => !removed.has(id));
}
