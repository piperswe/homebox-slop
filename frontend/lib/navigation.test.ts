import { readdirSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, test } from "vitest";
import en from "../locales/en.json";
import {
  ariaCurrent,
  collectionTabFor,
  collectionTabs,
  navigationGroups,
  quickAddSection,
  samePath,
  sectionFor,
  settingsSections,
} from "./navigation";

const listed = [...navigationGroups.flatMap(group => group.sections), quickAddSection, ...settingsSections];

describe("sectionFor", () => {
  test.each([
    ["/receipts", "receipts"],
    ["/home", "home"],
    ["/search", "search"],
    ["/item/1b2c", "search"],
    ["/item/1b2c/edit", "search"],
    ["/item/1b2c/maintenance", "search"],
    ["/assets/000-001", "search"],
    ["/attachment-search", "search"],
    ["/location/1b2c", "locations"],
    ["/location/1b2c/edit", "locations"],
    ["/tag/1b2c", "tags"],
    ["/template/1b2c", "templates"],
    ["/garage/1b2c", "garage"],
    ["/label-templates", "label-templates"],
    ["/label-templates/1b2c/edit", "label-templates"],
    ["/label-templates/queue", "label-templates"],
    ["/reports/label-generator", "label-templates"],
    ["/reports/search-index", "collection"],
    ["/collection/ai", "collection"],
    ["/collection/attachment-categories", "collection"],
    ["/profile", "profile"],
    ["/quick-add", "quick-add"],
  ])("%s belongs to %s", (path, id) => {
    expect(sectionFor(path)).toBe(id);
  });

  test("compares whole segments", () => {
    expect(sectionFor("/tagsoup")).toBeNull();
    expect(sectionFor("/homes")).toBeNull();
    expect(sectionFor("/")).toBeNull();
    expect(sectionFor("/no/such/page")).toBeNull();
  });
});

test("every page the sidebar used to list is still listed", () => {
  const targets = [...listed, ...collectionTabs].map(entry => entry.to);
  expect(targets).toEqual(
    expect.arrayContaining([
      "/home",
      "/quick-add",
      "/box-finder",
      "/value",
      "/locations",
      "/tags",
      "/search",
      "/templates",
      "/cables",
      "/garage",
      "/maintenance",
      "/warranties",
      "/insurance",
      "/profile",
      "/label-templates",
      "/collection/members",
      "/collection/invites",
      "/collection/notifiers",
      "/collection/settings",
      "/collection/entity-types",
      "/collection/tools",
    ])
  );
});

test("no destination is listed twice", () => {
  const targets = listed.map(entry => entry.to);
  expect(new Set(targets).size).toBe(targets.length);
});

test("each Collection page is a tab, or is opened from one", () => {
  const pages = readdirSync(resolve(__dirname, "../pages/collection/index")).map(
    file => `/collection/${file.replace(/\.vue$/, "")}`
  );
  expect(pages.length).toBeGreaterThan(0);
  for (const page of pages) expect(collectionTabFor(page), page).not.toBeNull();
  for (const tab of collectionTabs) expect(pages).toContain(tab.to);
});

test("pages opened from Tools keep Tools active", () => {
  expect(collectionTabFor("/collection/ai")).toBe("tools");
  expect(collectionTabFor("/reports/search-index")).toBe("tools");
  expect(collectionTabFor("/collection/members")).toBe("members");
});

test("every label exists", () => {
  const labels = [...listed, ...collectionTabs, ...navigationGroups].flatMap(entry => entry.label ?? []);
  for (const label of labels) {
    const text = label.split(".").reduce<unknown>((node, key) => (node as Record<string, unknown>)?.[key], en);
    expect(typeof text, label).toBe("string");
  }
});

test("aria-current tells the page itself from one below it", () => {
  expect(ariaCurrent(true, "/tags", "/tags")).toBe("page");
  expect(ariaCurrent(true, "/tags", "/tag/1b2c")).toBe("true");
  expect(ariaCurrent(true, "/tags", "/tags/")).toBe("page");
  expect(ariaCurrent(false, "/tags", "/home")).toBeUndefined();
});

test("a slash at the end or capitals do not make it another page", () => {
  expect(samePath("/Search/", "/search")).toBe(true);
  expect(sectionFor("/Search/")).toBe("search");
  expect(sectionFor("/Tag/1B2C")).toBe("tags");
  expect(collectionTabFor("/Collection/Members/")).toBe("members");
  expect(samePath("/search/", "/search")).toBe(true);
  expect(samePath("/", "/")).toBe(true);
  expect(samePath("/tags", "/tag")).toBe(false);
  expect(samePath("/", "/search")).toBe(false);
});
