// Cached group data signals a possible outage, never permission to write.
export function useCachedGroupScope() {
  return useState<{ tenant: string; session: string } | null>("cached-group-scope", () => null);
}

// A tip can also be an ordinary inventory item. Its profile anchor resolves
// against the destination's own permissions and capabilities.
export function useCableDestination() {
  return (id: string, tab: "specifications" | "stock" | "compatibility" | "testing" | "tip" = "specifications") => {
    const base = "/item/" + id;
    return tab === "tip" ? base + "#cable-profile" : base + "?tab=" + tab;
  };
}
