import { describe, expect, it } from "vitest";
import { IntlMessageFormat } from "intl-messageformat";
import { formatLocale, localeCatalog, translationLocale } from "./format-locale";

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

  it("preserves regular locale choices and guards invalid overrides", () => {
    expect(translationLocale("fr-FR")).toBe("fr-FR");
    expect(formatLocale("de_DE")).toBe("de-DE");
    expect(formatLocale("not_a_locale_@@")).toBe("en-US");
  });
});
