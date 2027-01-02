import { IntlMessageFormat } from "intl-messageformat";
import { expect, test } from "vitest";
import english from "./en.json";
import messages from "./zh-TW.json";

// Partial catalogs fall back to English. Check the effective text, including
// nested errors, whether or not a translation has been supplied yet.
function labels(tree: unknown, prefix = ""): Record<string, string> {
  if (typeof tree === "string") return { [prefix]: tree };
  const out: Record<string, string> = {};
  if (tree && typeof tree === "object") {
    for (const [key, value] of Object.entries(tree)) {
      Object.assign(out, labels(value, prefix ? `${prefix}.${key}` : key));
    }
  }
  return out;
}

const catalog = labels(messages);
test.each(Object.entries(labels(english.reports.label_generator)))(
  "label generator message %s is valid ICU",
  (key, fallback) => {
    const message = catalog[`reports.label_generator.${key}`] ?? fallback;
    expect(() => new IntlMessageFormat(message, "zh-TW")).not.toThrow();
  },
);
