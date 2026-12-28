import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { createI18n } from "vue-i18n";
import { normalizeLanguageCatalog, translationLocale } from "../lib/format-locale";
import english from "./en.json";

const { global: i18n } = createI18n({
  legacy: false,
  locale: "en",
  messages: { en: normalizeLanguageCatalog(english) },
});

test.each([
  ["global.overview", "Overview"],
  ["global.retry", "Retry"],
  ["capture.more_documents", "Load more documents"],
])("renders %s in English", (key, label) => {
  expect(i18n.t(key)).toBe(label);
});

test("every bundled locale has an English name", () => {
  const catalogs = import.meta.glob("./*.json");
  const missingNames = Object.keys(catalogs)
    .map(path => translationLocale(path.slice(2, -5)))
    .filter(locale => !i18n.te(`languages.${locale}`));
  expect(missingNames).toEqual([]);
});

test("every built-in service operation has an English label", () => {
  const catalogPath = new URL("../../backend/internal/core/garage/operations.json", import.meta.url);
  const { operations } = JSON.parse(readFileSync(catalogPath, "utf8")) as { operations: { key: string }[] };
  const missingLabels = operations.map(({ key }) => key).filter(key => !i18n.te(`service_log.catalog.${key}`));
  expect(missingLabels).toEqual([]);
});
