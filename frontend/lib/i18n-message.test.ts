import { afterEach, expect, it, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { messageCompiler } from "./i18n-message";

afterEach(() => vi.restoreAllMocks());

it("selects Vue plural choices before formatting ICU values", () => {
  const {
    global: { t },
  } = createI18n({
    legacy: false,
    locale: "en",
    messageCompiler,
    messages: {
      en: {
        days: "{count} day | {count} days",
        choices: "no items | one item | {count} items",
        quoted: "'{|}' | {count} items",
        quotedTag: "'<|>' | {count} items",
        selectPound: "{kind, select, other {'# plain}} | {count} items",
        nestedSelect: "{count, plural, other {{kind, select, other {'# plain | nested}}}} | {count} items",
        nested: "{count, plural, one {Literal | pair} other {# choices}}",
        greeting: "Hello {name}; <unknown> text",
        unused: "One choice | {missing} choices",
      },
    },
  });
  expect(t("days", 1)).toBe("1 day");
  expect(t("days", 2)).toBe("2 days");
  expect(t("choices", 0)).toBe("no items");
  expect(t("choices", 1)).toBe("one item");
  expect(t("choices", 5)).toBe("5 items");
  expect(t("quoted", 1)).toBe("{|}");
  expect(t("quoted", 3)).toBe("3 items");
  expect(t("quotedTag", 1)).toBe("<|>");
  expect(t("quotedTag", 2)).toBe("2 items");
  expect(t("selectPound", { kind: "x", count: 1 }, 1)).toBe("'# plain");
  expect(t("selectPound", { kind: "x", count: 2 }, 2)).toBe("2 items");
  expect(t("nestedSelect", { kind: "x", count: 1 }, 1)).toBe("'# plain | nested");
  expect(t("nested", 1)).toBe("Literal | pair");
  expect(t("nested", 2)).toBe("2 choices");
  expect(t("greeting", { name: "Piper" })).toBe("Hello Piper; <unknown> text");
  expect(t("unused", 1)).toBe("One choice");
});

it("reports string failures and keeps invalid messages safe for text translation", () => {
  const malformed = "{missing";
  const fail = vi.fn(() => {
    throw new SyntaxError("compile failure");
  });
  expect(() => messageCompiler(malformed, { locale: "en", key: "bad", onError: fail })).not.toThrow();
  expect(fail).toHaveBeenCalledOnce();

  const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
  const {
    global: { t },
  } = createI18n({
    legacy: false,
    locale: "en",
    messageCompiler,
    messages: { en: { bad: malformed, ast: { type: 0, body: {} } } },
  });
  expect(t("bad")).toBe(malformed);
  expect(t("ast")).toBe("ast");
  expect(warn).toHaveBeenCalledWith("Unsupported translation AST", "ast");
});
