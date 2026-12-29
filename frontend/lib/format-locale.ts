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

function canonicalLookupKey(locale: string): string | undefined {
  try {
    const normalized = translationLocale(locale.toLowerCase() === PIRATE_CATALOG ? PIRATE_CATALOG : locale);
    return Intl.getCanonicalLocales(normalized.replaceAll("_", "-"))[0]?.toLowerCase();
  } catch {
    return undefined;
  }
}

/** Selects a real catalog key while preserving explicit language preferences. */
export function selectTranslationLocale(
  catalogs: readonly string[],
  preference: string | null | undefined,
  browserLanguages: readonly string[]
): string {
  const exact = new Map<string, string>();
  const regions = new Map<string, string>();
  for (const name of catalogs) {
    const key = canonicalLookupKey(name);
    if (!key) continue;
    exact.set(key, name);
    const base = key.split("-")[0]!;
    if (!regions.has(base)) regions.set(base, name);
  }

  const fallbackLookup = (key: string) => {
    const base = key.split("-")[0]!;
    return exact.get(base) ?? regions.get(base);
  };
  const preferred = preference ? canonicalLookupKey(preference) : undefined;
  const explicit = preferred ? (exact.get(preferred) ?? fallbackLookup(preferred)) : undefined;
  if (explicit) return explicit;

  const browser = browserLanguages.map(canonicalLookupKey).filter((key): key is string => key !== undefined);
  for (const key of browser) {
    const name = exact.get(key);
    if (name) return name;
  }
  for (const key of browser) {
    const name = fallbackLookup(key);
    if (name) return name;
  }
  return "en";
}
