import { isLiteralElement, parse } from "@formatjs/icu-messageformat-parser";
import { IntlMessageFormat } from "intl-messageformat";
import type { CompileError, MessageCompilerContext, MessageContext } from "vue-i18n";
import { formatLocale } from "./format-locale";

/** Vue's pipe choices can surround ICU expressions or apostrophe-quoted literals. */
function pluralChoices(source: string, ast: ReturnType<typeof parse>): string[] {
  const choices: string[] = [];
  let begin = 0;
  for (const element of ast) {
    if (!isLiteralElement(element) || !element.location) continue;
    const { start, end } = element.location;
    let quoted = false;
    for (let i = start.offset; i < end.offset; i++) {
      const char = source[i];
      const next = source[i + 1];
      if (char === "'") {
        if (next === "'") {
          i++;
        } else if (quoted || next === "{" || next === "}" || next === "<" || next === ">") {
          quoted = !quoted;
        }
      } else if (!quoted && char === "|") {
        choices.push(source.slice(begin, i).trim());
        begin = i + 1;
      }
    }
  }
  return choices.length === 0 ? [] : [...choices, source.slice(begin).trim()];
}

export function messageCompiler(message: unknown, { locale, key, onError }: MessageCompilerContext) {
  if (typeof message !== "string") {
    // If this calls Vue's onError, it returns the AST itself to a text caller.
    console.warn("Unsupported translation AST", key);
    return () => key;
  }
  try {
    const language = formatLocale(locale);
    const ast = parse(message, { captureLocation: true, ignoreTag: true, locale: new Intl.Locale(language) });
    const choices = pluralChoices(message, ast);
    if (choices.length === 0) {
      const formatter = new IntlMessageFormat(ast, language);
      return (ctx: MessageContext) => formatter.format(ctx.values);
    }
    const formatters = choices.map(choice => new IntlMessageFormat(choice, language, undefined, { ignoreTag: true }));
    const indices = formatters.map((_, i) => String(i));
    return (ctx: MessageContext) => {
      const selected = Number(ctx.plural(indices));
      return (formatters[selected] ?? formatters[0]!).format(ctx.values);
    };
  } catch (err) {
    try {
      onError?.(err as CompileError);
    } catch {
      // Vue reports failure by throwing from its diagnostic callback.
    }
    return () => message;
  }
}
