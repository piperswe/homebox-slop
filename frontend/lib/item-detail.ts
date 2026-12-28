import type { ItemDetailContext } from "./api/types/data-contracts";

const vehicleTabs = ["overview", "service", "issues", "equipment", "usage", "ownership", "files", "more"] as const;
const inventoryTabs = ["financial", "equipment", "ownership", "contents"] as const;
export type ItemTab =
  | (typeof vehicleTabs)[number]
  | (typeof inventoryTabs)[number]
  | "maintenance"
  | "attachments"
  | "specifications"
  | "testing"
  | "compatibility"
  | "stock";
export type DetailFeatures = {
  profile: ItemDetailContext["profile"];
  issues: boolean;
  inventory: readonly (typeof inventoryTabs)[number][];
  cable?: { spool: boolean; testing: boolean; compatibility: boolean };
};

export function itemTabs(features: DetailFeatures): ItemTab[] {
  if (features.profile === "vehicle") return [...vehicleTabs];
  if (features.profile === "conflict") return ["overview"];
  const tabs: ItemTab[] = ["overview"];
  const cable = features.profile === "cable";
  if (cable) {
    tabs.push("specifications");
    if (features.cable?.testing) tabs.push("testing");
    if (features.cable?.compatibility) tabs.push("compatibility");
    if (features.cable?.spool) tabs.push("stock");
    if (features.issues) tabs.push("issues");
  }
  tabs.push(cable ? "files" : "attachments");
  tabs.push(...inventoryTabs.filter(tab => features.inventory.includes(tab)));
  if (!cable && features.issues) tabs.push("issues");
  tabs.push("maintenance");
  return tabs;
}

const sections: Partial<Record<ItemTab, readonly string[]>> = {
  more: ["activity", "contents", "imports", "connections"],
  ownership: ["financial", "purchase", "valuation", "warranties", "costs", "transfer"],
  equipment: ["parts", "wheels", "components", "stored", "ports", "cable"],
  usage: ["readings", "energy"],
  issues: ["issues", "inspections", "projects"],
  service: ["upcoming", "history", "plans"],
};
type Destination = { tab: ItemTab; section?: string };
type RecordHint = { kind: "visit" | "appointment"; id: string };
const anchors: Record<string, Destination> = {
  "#purchase-details": { tab: "ownership", section: "purchase" },
  "#market-value-details": { tab: "ownership", section: "valuation" },
  "#garage-ownership": { tab: "ownership", section: "warranties" },
  "#cable-profile": { tab: "specifications" },
};

function alias(value: string, features: DetailFeatures, tabs: ItemTab[]): Destination | undefined {
  if (features.profile === "vehicle") {
    switch (value) {
      case "activity":
      case "imports":
      case "contents":
        return { tab: "more", section: value };
      case "financial":
        return { tab: "ownership", section: "financial" };
      case "maintenance":
        return { tab: "service" };
    }
  }
  if (value === "service" && tabs.includes("maintenance")) return { tab: "maintenance" };
  if (value === "equipment" && features.profile === "cable" && !tabs.includes("equipment"))
    return { tab: "specifications" };
  if (value === "attachments" || value === "files")
    return { tab: features.profile === "ordinary" ? "attachments" : "files" };
  const tab = tabs.find(t => t === value);
  return tab && { tab };
}

function parts(fullPath: string) {
  const [beforeHash, ...fragment] = fullPath.split("#");
  const [path, ...query] = beforeHash!.split("?");
  const raw = query.join("?");
  return { path: path!, raw, hash: fragment.length ? "#" + fragment.join("#") : "" };
}

export function resolveItemLink(fullPath: string, features: DetailFeatures) {
  const { path, raw, hash } = parts(fullPath);
  const tabs = itemTabs(features);
  const query = new URLSearchParams(raw);
  const requested = query.getAll("tab");
  const explicit = requested.length === 1 ? alias(requested[0]!, features, tabs) : undefined;
  const records = (["appointment", "visit"] as const).flatMap(kind => query.getAll(kind).map(id => ({ kind, id })));
  const record: RecordHint | undefined =
    records.length === 1 && /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/i.test(records[0]!.id) ? records[0] : undefined;
  const service = features.profile === "vehicle" ? "service" : "maintenance";
  let hint = anchors[hash];
  if (hash === "#cable-profile" && features.profile === "ordinary") hint = { tab: "equipment", section: "cable" };
  if (features.profile !== "vehicle" && ["#purchase-details", "#market-value-details"].includes(hash))
    hint = { tab: "financial" };
  const fallback: Destination = {
    tab:
      /\/garage\/[^/]+\/?$/.test(path) && features.profile === "ordinary" && features.issues && !requested.length
        ? "issues"
        : "overview",
  };
  const target: Destination =
    explicit ?? (record || /\/maintenance\/?$/.test(path) ? { tab: service } : (hint ?? fallback));
  const tab = tabs.includes(target.tab) ? target.tab : "overview";
  const supplied = query.getAll("section");
  const allowed = sections[tab];
  const section =
    supplied.length === 1 && allowed?.includes(supplied[0]!)
      ? supplied[0]
      : (target.section ?? (hint?.tab === tab ? hint.section : undefined));
  const unavailable =
    (!!requested.length && !explicit) ||
    tab !== target.tab ||
    (!!records.length && (!record || tab !== service)) ||
    (!!supplied.length && (supplied.length !== 1 || !allowed?.includes(supplied[0]!)));
  return {
    tab,
    section: section && allowed?.includes(section) ? section : undefined,
    record: tab === service ? record : undefined,
    unavailable,
    focus: hint?.tab === tab ? hash : undefined,
  };
}

// Keep unrelated query segments byte-for-byte. Router query objects normalize
// spaces, repeated keys and bare QR parameters.
export function itemPath(
  fullPath: string,
  id: string,
  destination: Destination = { tab: "overview" },
  record?: RecordHint
) {
  const { raw, hash } = parts(fullPath);
  const consumed = new Set([
    "tab",
    "section",
    "visit",
    "appointment",
    "edit",
    "setup",
    "focus",
    "record",
    "token",
    "access_token",
    "vin",
    "serialnumber",
    "framenumber",
    "identifiers",
  ]);
  const keep = raw
    ? raw.split("&").filter(segment => {
        const key = new URLSearchParams(segment).keys().next().value;
        return !key || !consumed.has(key.toLowerCase());
      })
    : [];
  if (destination.tab !== "overview") keep.push("tab=" + destination.tab);
  if (destination.section && sections[destination.tab]?.includes(destination.section))
    keep.push("section=" + destination.section);
  if (record) keep.push(record.kind + "=" + encodeURIComponent(record.id));
  return "/item/" + encodeURIComponent(id) + (keep.length ? "?" + keep.join("&") : "") + (anchors[hash] ? "" : hash);
}

// Translate links shared during the pilot without rewriting legacy inventory tabs.
export function legacyItemPath(fullPath: string, id: string, vehicle: boolean) {
  const { path, raw } = parts(fullPath);
  if (path !== "/item/" + id) return;
  const query = new URLSearchParams(raw);
  if (query.getAll("tab").length !== 1) return;
  const tab = query.get("tab");
  const section = query.get("section");
  if (tab === "files") return itemPath(fullPath, id, { tab: "attachments" });
  if (["specifications", "compatibility", "stock", "testing"].includes(tab ?? ""))
    return itemPath(fullPath, id, { tab: "equipment" }).split("#")[0] + "#cable-profile";
  if (tab === "more" && section === "contents") return itemPath(fullPath, id, { tab: "contents" });
  if (tab === "ownership" && ["purchase", "financial", "valuation"].includes(section ?? ""))
    return itemPath(fullPath, id, { tab: "financial" });
  if (!vehicle && (tab === "service" || tab === "maintenance")) {
    const { record } = resolveItemLink(fullPath, { profile: "ordinary", issues: true, inventory: [] });
    return itemPath(fullPath, id, { tab: "overview" }, record).replace(path, path + "/maintenance");
  }
  if (!vehicle && tab !== "issues") return;
  const dest = tab === "more" ? (section === "imports" || section === "connections" ? "imports" : "activity") : tab;
  if (
    !["issues", "service", "usage", "imports", "activity"].includes(dest ?? "") &&
    !(section && (tab === "ownership" || tab === "equipment"))
  )
    return;
  const record = resolveItemLink(fullPath, { profile: "vehicle", issues: true, inventory: [] }).record;
  return itemPath(fullPath, id, { tab: dest as ItemTab }, record).replace("/item/", "/garage/");
}
