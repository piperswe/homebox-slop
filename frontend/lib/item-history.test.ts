import { describe, expect, it } from "vitest";
import {
  actorKind,
  groupChanges,
  historyLabel,
  historyValue,
  humanize,
  isEvent,
  type HistoryChange,
} from "./item-history";

const user = { kind: "user", origin: "web", label: "Ada" };

function change(over: Partial<HistoryChange>): HistoryChange {
  return {
    id: "1",
    entityId: "e",
    at: "2026-12-29T10:00:00Z",
    changeSet: "a",
    actor: user,
    kind: "field",
    field: "manufacturer",
    old: "",
    new: "Northwind",
    refLabel: "",
    ...over,
  };
}

describe("item history", () => {
  it("groups neighbouring rows of one change set, oldest row first", () => {
    const groups = groupChanges([
      change({ id: "3", changeSet: "b", field: "notes" }),
      change({ id: "2", changeSet: "b", field: "name" }),
      change({ id: "1", changeSet: "a" }),
    ]);
    expect(groups.map(group => group.id)).toEqual(["b", "a"]);
    expect(groups[0]!.changes.map(row => row.id)).toEqual(["2", "3"]);
    expect(groups[1]!.changes).toHaveLength(1);
  });

  it("names how a change arrived", () => {
    expect(actorKind(user)).toBe("web");
    expect(actorKind({ kind: "api_key", origin: "api", label: "Sync key" })).toBe("api_key");
    expect(actorKind({ kind: "api_key", origin: "mcp", label: "Sync key" })).toBe("mcp");
    expect(actorKind({ kind: "user", origin: "mcp", label: "Ada" })).toBe("mcp");
    expect(actorKind({ kind: "enrichment", origin: "enrichment", label: "Enrichment" })).toBe("enrichment");
    expect(actorKind({ kind: "system", origin: "system", label: "System" })).toBe("system");
  });

  it("shows plain values and leaves empty sides empty", () => {
    expect(historyValue(change({}), "new")).toEqual({ text: "Northwind" });
    expect(historyValue(change({}), "old")).toBeNull();
    expect(historyValue(change({ new: null }), "new")).toBeNull();
  });

  it("shows switches as yes and no", () => {
    expect(historyValue(change({ field: "insured", old: "false", new: "true" }), "new")).toEqual({
      key: "global.yes",
    });
    expect(historyValue(change({ field: "insured", old: "false", new: "true" }), "old")).toEqual({
      key: "global.no",
    });
    // A text field that happens to hold the word is left alone.
    expect(historyValue(change({ field: "notes", new: "true" }), "new")).toEqual({ text: "true" });
  });

  it("shows the value of a custom field, not its wrapper", () => {
    const row = change({
      kind: "custom_field",
      field: "UPC",
      old: { name: "UPC", type: "text", value: "0123" },
      new: { name: "UPC", type: "text", value: "0456" },
    });
    expect(historyValue(row, "old")).toEqual({ text: "0123" });
    expect(historyValue(row, "new")).toEqual({ text: "0456" });
    expect(historyLabel(row)).toEqual({ text: "UPC" });
    const flag = change({
      kind: "custom_field",
      field: "Boxed",
      new: { name: "Boxed", type: "boolean", value: "true" },
    });
    expect(historyValue(flag, "new")).toEqual({ key: "global.yes" });
  });

  it("shows a price only when it is known", () => {
    const row = change({
      field: "purchasePrice",
      old: { amount: "0", known: false },
      new: { amount: "12.5", known: true },
    });
    expect(historyValue(row, "old")).toBeNull();
    expect(historyValue(row, "new")).toEqual({ text: "12.5" });
    expect(historyValue(change({ field: "purchasePrice", new: { amount: "0", known: true } }), "new")).toEqual({
      text: "0",
    });
  });

  it("shows a market value with its date", () => {
    const row = change({
      field: "marketValue",
      new: { value: "40", date: "2026-01-02", justification: "Two sold listings" },
    });
    expect(historyValue(row, "new")).toEqual({ text: "40 · 2026-01-02" });
  });

  it("labels fields, profile fields and events", () => {
    expect(historyLabel(change({}))).toEqual({ key: "item_history.fields.manufacturer", fallback: "Manufacturer" });
    expect(historyLabel(change({ kind: "moved", field: "parent" }))).toEqual({
      key: "item_history.fields.parent",
      fallback: "Parent",
    });
    expect(historyLabel(change({ kind: "vehicle_profile", field: "paintCode" }))).toEqual({
      key: "item_history.profile_fields.paintCode",
      fallback: "Paint code",
    });
    expect(historyLabel(change({ kind: "tag_added", field: "" }))).toEqual({
      key: "item_history.kinds.tag_added",
      fallback: "Tag added",
    });
    expect(isEvent(change({ kind: "tag_added" }))).toBe(true);
    expect(isEvent(change({}))).toBe(false);
    expect(humanize("syncChildEntityLocations")).toBe("Sync child entity locations");
  });
});
