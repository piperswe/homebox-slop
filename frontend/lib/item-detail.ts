import type { ItemDetailContext } from "./api/types/data-contracts";

// Every kind of item starts with the same tabs in the same order, and then has
// what only that kind has.
const vehicleTabs = [
  "overview",
  "files",
  "service",
  "issues",
  "ownership",
  "equipment",
  "usage",
  "more",
  "history",
] as const;
const inventoryTabs = ["ownership", "equipment", "contents"] as const;
export type ItemTab =
  (typeof vehicleTabs)[number] | (typeof inventoryTabs)[number] | "maintenance" | "attachments" | "specifications";
export type DetailFeatures = {
  profile: ItemDetailContext["profile"];
  issues: boolean;
  /** Sections of a shown tab that this item does not have. */
  missingSections?: readonly string[];
  inventory: readonly (typeof inventoryTabs)[number][];
};

export function itemTabs(features: DetailFeatures): ItemTab[] {
  if (features.profile === "vehicle") return [...vehicleTabs];
  if (features.profile === "conflict") return ["overview"];
  const cable = features.profile === "cable";
  const tabs: ItemTab[] = ["overview", cable ? "files" : "attachments", "maintenance"];
  if (features.issues) tabs.push("issues");
  tabs.push(...inventoryTabs.filter(tab => features.inventory.includes(tab)));
  if (cable) tabs.push("specifications");
  // What changed and who changed it comes last for every kind of item.
  tabs.push("history");
  return tabs;
}

const sections: Partial<Record<ItemTab, readonly string[]>> = {
  more: ["activity", "contents", "imports", "connections"],
  ownership: ["financial", "purchase", "valuation", "warranty", "warranties", "costs", "transfer"],
  equipment: ["parts", "wheels", "components", "stored", "ports", "cable"],
  usage: ["readings", "energy"],
  issues: ["issues", "inspections", "projects"],
  service: ["upcoming", "history", "plans"],
  maintenance: ["plans"],
  // The tab "Cable". Its parts were tabs of their own once.
  specifications: ["stock", "profile", "evidence", "compatibility"],
};
type Destination = { tab: ItemTab; section?: string };
type RecordHint = { kind: "visit" | "appointment"; id: string };
const anchors: Record<string, Destination> = {
  "#purchase-details": { tab: "ownership", section: "purchase" },
  "#market-value-details": { tab: "ownership", section: "valuation" },
  "#warranty-details": { tab: "ownership", section: "warranty" },
  "#garage-ownership": { tab: "ownership", section: "warranties" },
  "#cable-profile": { tab: "specifications" },
};
/** The part of the page that a section of the Ownership or Cable tab scrolls to. */
const sectionAnchors: Record<string, string> = {
  purchase: "#purchase-details",
  valuation: "#market-value-details",
  warranty: "#warranty-details",
  warranties: "#garage-ownership",
  stock: "#cable-stock",
  profile: "#cable-profile",
  evidence: "#cable-evidence",
  compatibility: "#cable-compatibility",
};
const anchoredTabs: readonly ItemTab[] = ["ownership", "specifications"];

function alias(value: string, features: DetailFeatures, tabs: ItemTab[]): Destination | undefined {
  if (features.profile === "vehicle") {
    switch (value) {
      case "activity":
      case "imports":
      case "contents":
        return { tab: "more", section: value };
      case "maintenance":
        return { tab: "service" };
    }
  }
  if (features.profile === "cable") {
    if (value === "testing") return { tab: "specifications", section: "evidence" };
    if (value === "compatibility" || value === "stock") return { tab: "specifications", section: value };
  }
  if (value === "financial") return { tab: "ownership", section: "financial" };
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
  const allowed = sections[tab]?.filter(name => !features.missingSections?.includes(name));
  const implied = target.section ?? (hint?.tab === tab ? hint.section : undefined);
  const section = supplied.length === 1 && allowed?.includes(supplied[0]!) ? supplied[0] : implied;
  const unavailable =
    (!!requested.length && !explicit) ||
    tab !== target.tab ||
    (!!records.length && (!record || tab !== service)) ||
    (!supplied.length && !!implied && tab === target.tab && !allowed?.includes(implied)) ||
    (!!supplied.length && (supplied.length !== 1 || !allowed?.includes(supplied[0]!)));
  const shown = section && allowed?.includes(section) ? section : undefined;
  return {
    tab,
    section: shown,
    record: tab === service ? record : undefined,
    unavailable,
    focus: hint?.tab === tab ? hash : undefined,
    /** Where to scroll: the anchor in the address, or that of the section. */
    anchor: hint?.tab === tab ? hash : anchoredTabs.includes(tab) && shown ? sectionAnchors[shown] : undefined,
  };
}

/** What an ordinary item keeps out of sight until it has records or a link asks for it. */
export type OptionalSection = "financial" | "equipment" | "ownership" | "issues" | "cable" | "wheels" | "plans";

/** What the "Set up this item as" dialog can offer. */
export type SetupChoice = "vehicle" | "cable" | "wheels" | "equipment" | "ownership" | "issues" | "plans";

export function requestedSections(fullPath: string): OptionalSection[] {
  const { path, raw, hash } = parts(fullPath);
  const query = new URLSearchParams(raw);
  const tabs = query.getAll("tab");
  const [tab] = tabs;
  const [section] = query.getAll("section");
  const asked: OptionalSection[] = [];
  if (tabs.length === 1 && (tab === "financial" || tab === "equipment" || tab === "issues")) asked.push(tab);
  if (tabs.length === 1 && tab === "ownership") {
    if (["financial", "purchase", "valuation", "warranty"].includes(section!)) asked.push("financial");
    // The app names the section when it means the money details alone.
    else asked.push("ownership");
  }
  if (!tabs.length && /\/garage\/[^/]+\/?$/.test(path)) asked.push("issues");
  if (tab === "equipment" && section === "wheels") asked.push("wheels");
  if ((tab === "maintenance" || tab === "service") && section === "plans") asked.push("plans");
  if (tab === "equipment" && section === "cable") asked.push("cable");
  if (hash === "#cable-profile") asked.push("equipment", "cable");
  if (hash === "#garage-ownership") asked.push("ownership");
  if (["#purchase-details", "#market-value-details", "#warranty-details"].includes(hash)) asked.push("financial");
  return asked;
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
