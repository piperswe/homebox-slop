/** The translation catalog predates Intl's BCP 47 locale requirement. */
const PIRATE_CATALOG = "en@pirate";
const PIRATE_LOCALE = "en-x-pirate";

// Keep legacy persisted settings compatible with the catalog but use a valid
// private-use tag within Vue I18n and at all Intl formatting boundaries.
export function translationLocale(locale: string): string {
  return locale === PIRATE_CATALOG ? PIRATE_LOCALE : locale;
}

export function localeCatalog(locale: string): string {
  return locale === PIRATE_LOCALE ? PIRATE_CATALOG : locale;
}

export function formatLocale(locale?: string | null): string {
  try {
    return Intl.getCanonicalLocales(translationLocale(locale || "en-US").replaceAll("_", "-"))[0] ?? "en-US";
  } catch {
    return "en-US";
  }
}

/** Older translations store the Pirate name under a flat, literal key.
 * Normalize it to the same nested key used for other language menu labels.
 */
export function normalizeLanguageCatalog<T extends Record<string, unknown>>(catalog: T): T {
  const pirate = catalog[`languages.${PIRATE_CATALOG}`];
  if (typeof pirate !== "string") return catalog;
  const languages = catalog.languages;
  return {
    ...catalog,
    languages: {
      ...(languages && typeof languages === "object" ? languages : {}),
      [PIRATE_LOCALE]: pirate,
    },
  };
}
