export function sharedConditions(evidence: readonly { conditions: string }[]) {
  const first = evidence[0]?.conditions;
  return evidence.length > 1 && first?.trim() && evidence.every(e => e.conditions === first) ? first : "";
}
