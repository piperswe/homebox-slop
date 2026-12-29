// Shapes and formatting for an item's recorded changes. The server stores
// every value as JSON: a string for a plain field, an object for a value made
// of several parts, null for nothing.

export type HistoryActor = {
  kind: string;
  origin: string;
  label: string;
  userId?: string;
  runId?: string;
  attemptId?: string;
};

export type HistoryChange = {
  id: string;
  entityId: string;
  at: string | Date;
  changeSet: string;
  actor: HistoryActor;
  kind: string;
  field: string;
  old: unknown;
  new: unknown;
  refId?: string | null;
  refLabel: string;
  basis?: string;
  source?: unknown;
  imported?: boolean;
  masked?: boolean;
};

export type HistoryGroup = {
  id: string;
  at: string | Date;
  actor: HistoryActor;
  imported: boolean;
  changes: HistoryChange[];
};

/**
 * Groups changes that one operation wrote. The list is newest first and a
 * change set's rows are next to each other, so a group ends where the change
 * set changes. A group split across two pages is joined when the second page
 * is appended to the first.
 */
export function groupChanges(changes: readonly HistoryChange[]): HistoryGroup[] {
  const groups: HistoryGroup[] = [];
  for (const change of changes) {
    const last = groups[groups.length - 1];
    if (last && last.id === change.changeSet) {
      last.changes.push(change);
      continue;
    }
    groups.push({
      id: change.changeSet,
      at: change.at,
      actor: change.actor,
      imported: !!change.imported,
      changes: [change],
    });
  }
  // Within a group the rows were written oldest first.
  for (const group of groups) group.changes.reverse();
  return groups;
}

/** How the change reached the server, as a translation key suffix. */
export function actorKind(actor: HistoryActor): "web" | "api_key" | "mcp" | "enrichment" | "system" {
  if (actor.kind === "enrichment" || actor.origin === "enrichment") return "enrichment";
  if (actor.kind === "system") return "system";
  if (actor.origin === "mcp") return "mcp";
  if (actor.kind === "api_key" || actor.origin === "api") return "api_key";
  return "web";
}

const yesNo = new Set([
  "insured",
  "archived",
  "lifetimeWarranty",
  "notifyWarrantyExpiration",
  "syncChildEntityLocations",
  "valuesTransferred",
]);

export type HistoryText = { text: string } | { key: string } | null;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function text(value: unknown): string {
  return value === null || value === undefined ? "" : String(value);
}

/**
 * One side of a change as text to show, a translation key, or null when the
 * side is empty.
 */
export function historyValue(change: HistoryChange, side: "old" | "new"): HistoryText {
  const value = change[side];
  if (value === null || value === undefined || value === "") return null;
  if (!isRecord(value)) {
    const shown = text(value);
    if (change.kind === "field" && yesNo.has(change.field) && (shown === "true" || shown === "false"))
      return { key: shown === "true" ? "global.yes" : "global.no" };
    return { text: shown };
  }
  if (change.kind === "custom_field") {
    const shown = text(value.value);
    if (value.type === "boolean") return { key: shown === "true" ? "global.yes" : "global.no" };
    return shown ? { text: shown } : null;
  }
  if ("amount" in value) {
    // A price that is not known is no price, whatever amount is stored.
    return value.known === false ? null : { text: text(value.amount) };
  }
  if (change.field === "marketValue") {
    const shown = [text(value.value), text(value.date)].filter(Boolean).join(" · ");
    return shown ? { text: shown } : null;
  }
  const shown = Object.values(value)
    .filter(part => !isRecord(part))
    .map(text)
    .filter(part => part && part !== "true" && part !== "false")
    .join(" · ");
  return shown ? { text: shown } : null;
}

const profileKinds = new Set(["vehicle_profile", "cable_profile"]);

/** "paintCode" → "Paint code". */
export function humanize(name: string): string {
  const spaced = name.replace(/([a-z0-9])([A-Z])/g, "$1 $2").toLowerCase();
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

export type HistoryLabel = { key: string; fallback: string } | { text: string };

/** What changed, as a translation key with a fallback or as literal text. */
export function historyLabel(change: HistoryChange): HistoryLabel {
  switch (change.kind) {
    case "field":
    case "moved":
      return { key: "item_history.fields." + change.field, fallback: humanize(change.field) };
    case "custom_field":
      return { text: change.field || change.refLabel };
    default:
      if (profileKinds.has(change.kind))
        return { key: "item_history.profile_fields." + change.field, fallback: humanize(change.field) };
      return { key: "item_history.kinds." + change.kind, fallback: humanize(change.kind.replace(/_/g, " ")) };
  }
}

/** Kinds that are an event with a name, not a value replaced by another. */
export function isEvent(change: HistoryChange): boolean {
  return ["created", "tag_added", "tag_removed", "attachment_added", "attachment_removed", "merged"].includes(
    change.kind
  );
}
