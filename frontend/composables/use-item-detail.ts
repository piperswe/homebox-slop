// Cached group data signals a possible outage, never permission to write.
export function useCachedGroupScope() {
  return useState<{ tenant: string; session: string } | null>("cached-group-scope", () => null);
}

// A tip can also be an ordinary inventory item. Its profile anchor resolves
// against the destination's own permissions and capabilities.
export function useCableDestination() {
  return (id: string, part?: "stock" | "compatibility" | "tip") => {
    const base = "/item/" + id;
    if (part === "tip") return base + "#cable-profile";
    return base + "?tab=specifications" + (part ? "&section=" + part : "");
  };
}
