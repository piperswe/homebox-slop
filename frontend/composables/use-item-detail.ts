type Presentation = "legacy" | "adaptive" | "failed";

// Only the layout resolves presentation. Routes consume the same result so a
// direct Garage link cannot race a second request from the inventory page.
export function useDetailPresentation() {
  const { tenant, session, readOnly } = useGarageContext();
  const result = useState<{ tenant: string; session: string; mode: Presentation; cached?: boolean } | null>(
    "item-detail-presentation",
    () => null
  );
  const attempt = useState("item-detail-attempt", () => 0);
  const mode = computed(() => {
    const value = result.value;
    if (value && value.tenant === tenant.value && value.session === session.value && value.mode !== "failed")
      return value.mode;
    if (readOnly.value) return "legacy";
    return value && value.tenant === tenant.value && value.session === session.value ? value.mode : "loading";
  });
  return { mode, attempt, result, retry: () => attempt.value++ };
}

// A tip can also be an ordinary inventory item. Its profile anchor resolves
// against the destination's own permissions and capabilities.
export function useCableDestination() {
  const { mode } = useDetailPresentation();
  return (id: string, tab: "specifications" | "stock" | "compatibility" | "testing" | "tip" = "specifications") => {
    const base = "/item/" + id;
    if (mode.value !== "adaptive") return base + "?tab=equipment";
    return tab === "tip" ? base + "#cable-profile" : base + "?tab=" + tab;
  };
}
