import { describe, expect, it } from "vitest";
import { IntlMessageFormat } from "intl-messageformat";
import { createI18n } from "vue-i18n";
import english from "../locales/en.json";
import pirate from "../locales/en@pirate.json";
import {
  formatLocale,
  localeCatalog,
  normalizeLanguageCatalog,
  selectTranslationLocale,
  translationLocale,
} from "./format-locale";

describe("Pirate language selection", () => {
  it("uses a valid Intl tag without changing saved legacy settings or translation keys", () => {
    const selected = translationLocale("en@pirate");
    expect(selected).toBe("en-x-pirate");
    expect(localeCatalog(selected)).toBe("en@pirate");
    expect(Intl.getCanonicalLocales(selected)).toEqual([selected]);
    expect(new Intl.NumberFormat(selected).format(1234)).toBe("1,234");
    expect(new Intl.DisplayNames([formatLocale("en@pirate")], { type: "language" }).of("en")).toBe("English");
    expect(new IntlMessageFormat("{count, plural, one {# item} other {# items}}", selected).format({ count: 2 })).toBe(
      "2 items"
    );
  });

  it("resolves the localized Pirate language label from the real legacy catalogs", () => {
    const i18n = createI18n({
      legacy: false,
      locale: translationLocale("en@pirate"),
      fallbackLocale: "en",
      messages: { en: normalizeLanguageCatalog(english), "en-x-pirate": normalizeLanguageCatalog(pirate) },
    });
    expect(i18n.global.t("languages.en-x-pirate")).toBe("English (Pirate)");
    i18n.global.locale.value = "en";
    expect(i18n.global.t("languages.en-x-pirate")).toBe("English (Pirate)");
    expect(i18n.global.t("languages.en")).toBe("English");
  });

  it("preserves regular locale choices and guards invalid overrides", () => {
    expect(translationLocale("fr-FR")).toBe("fr-FR");
    expect(formatLocale("de_DE")).toBe("de-DE");
    expect(formatLocale("not_a_locale_@@")).toBe("en-US");
  });
});

it.each([
  [null, ["NB_no"], "nb-NO"],
  [null, ["None", "NB-sj"], "nb-NO"],
  [null, ["de-DE", "fR"], "fr"],
  ["fr-CA", ["en"], "fr"],
  ["en@PIRATE", ["fr"], "en-x-pirate"],
  [null, ["bad_locale!"], "en"],
] as const)("selects the catalog key for preference %s and browser languages %j", (preferred, browser, expected) => {
  expect(selectTranslationLocale(["en", "en-x-pirate", "fr", "de", "nb-NO"], preferred, browser)).toBe(expected);
});
