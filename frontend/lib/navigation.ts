/**
 * The app's sections: what the sidebar lists, and which entry a page belongs to.
 * Labels are locale keys. Icons live in the layout.
 */
export type SectionId =
  | "home"
  | "inbox"
  | "search"
  | "locations"
  | "tags"
  | "templates"
  | "receipts"
  | "garage"
  | "cables"
  | "maintenance"
  | "warranties"
  | "insurance"
  | "value"
  | "box-finder"
  | "label-templates"
  | "quick-add"
  | "collection"
  | "profile";

export interface Section {
  id: SectionId;
  label: string;
  to: string;
  /** Other paths that belong to this section, besides `to` and what is below it. */
  covers?: string[];
}

export interface SectionGroup {
  id: string;
  /** Unlabelled groups need no heading of their own. */
  label?: string;
  sections: Section[];
}

export const quickAddSection: Section = { id: "quick-add", label: "menu.quick_add", to: "/quick-add" };

export const navigationGroups: SectionGroup[] = [
  {
    id: "start",
    sections: [
      { id: "home", label: "menu.home", to: "/home" },
      { id: "inbox", label: "inbox.title", to: "/inbox" },
      {
        id: "search",
        label: "menu.search",
        to: "/search",
        covers: ["/item", "/items", "/assets", "/a", "/attachment-search"],
      },
    ],
  },
  {
    id: "inventory",
    label: "menu.groups.inventory",
    sections: [
      { id: "locations", label: "menu.locations", to: "/locations", covers: ["/location"] },
      { id: "tags", label: "global.tags", to: "/tags", covers: ["/tag"] },
      { id: "templates", label: "menu.templates", to: "/templates", covers: ["/template"] },
      { id: "receipts", label: "receipts.title", to: "/receipts" },
      { id: "garage", label: "garage.title", to: "/garage" },
      { id: "cables", label: "cables.settings.title", to: "/cables" },
    ],
  },
  {
    id: "reports",
    label: "menu.groups.reports",
    sections: [
      { id: "maintenance", label: "menu.maintenance", to: "/maintenance" },
      { id: "warranties", label: "menu.warranties", to: "/warranties" },
      { id: "insurance", label: "menu.insurance", to: "/insurance" },
      { id: "value", label: "menu.value", to: "/value" },
    ],
  },
  {
    id: "tools",
    label: "menu.groups.tools",
    sections: [
      { id: "box-finder", label: "menu.box_finder", to: "/box-finder" },
      {
        id: "label-templates",
        label: "menu.label_templates",
        to: "/label-templates",
        covers: ["/reports/label-generator"],
      },
    ],
  },
];

export const settingsSections: Section[] = [
  {
    id: "collection",
    label: "menu.collection",
    to: "/collection/members",
    covers: ["/collection", "/reports/search-index"],
  },
  { id: "profile", label: "menu.profile", to: "/profile", covers: ["/diagnostics"] },
];

export interface CollectionTab {
  id: string;
  label: string;
  to: string;
  /** Pages opened from this tab. */
  covers?: string[];
}

/** The Collection page's tabs. The sidebar's submenu lists the same ones. */
export const collectionTabs: CollectionTab[] = [
  { id: "members", label: "collection.tabs.members", to: "/collection/members" },
  { id: "invites", label: "collection.tabs.invites", to: "/collection/invites" },
  { id: "notifiers", label: "collection.tabs.notifiers", to: "/collection/notifiers" },
  { id: "settings", label: "collection.tabs.settings", to: "/collection/settings" },
  { id: "entity-types", label: "collection.tabs.entity_types", to: "/collection/entity-types" },
  {
    id: "attachment-categories",
    label: "attachment_catalog.category_management",
    to: "/collection/attachment-categories",
  },
  {
    id: "tools",
    label: "collection.tabs.tools",
    to: "/collection/tools",
    covers: ["/collection/ai", "/collection/enrichment", "/reports/search-index"],
  },
];

/** The router also accepts a page's address with capitals or a slash at the end. */
const bare = (path: string) => path.replace(/(?!^)\/+$/, "").toLowerCase();

export function samePath(a: string, b: string) {
  return bare(a) === bare(b);
}

/** Compares whole path segments, so that /tag does not cover /tags. */
function within(path: string, base: string) {
  return samePath(path, base) || bare(path).startsWith(base + "/");
}

function covers(entry: { to: string; covers?: string[] }, path: string) {
  return [entry.to, ...(entry.covers ?? [])].some(base => within(path, base));
}

const allSections = [...navigationGroups.flatMap(group => group.sections), quickAddSection, ...settingsSections];

export function sectionFor(path: string): SectionId | null {
  return allSections.find(section => covers(section, path))?.id ?? null;
}

export function collectionTabFor(path: string): string | null {
  return collectionTabs.find(tab => covers(tab, path))?.id ?? null;
}

/** `page` on the entry's own page, `true` on a page below it. */
export function ariaCurrent(active: boolean, to: string, path: string): "page" | "true" | undefined {
  if (!active) return undefined;
  return samePath(to, path) ? "page" : "true";
}
