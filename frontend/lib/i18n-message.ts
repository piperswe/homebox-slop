import { IntlMessageFormat } from "intl-messageformat";
import type { CompileError, MessageCompilerContext, MessageContext } from "vue-i18n";
import { formatLocale } from "./format-locale";

/** Vue's pipe choices can surround ICU expressions or apostrophe-quoted literals. */
function pluralChoices(source: string): string[] {
  const choices: string[] = [];
  let begin = 0;
  let depth = 0;
  let quoted = false;
  for (let i = 0; i < source.length; i++) {
    const char = source[i];
    const next = source[i + 1];
    if (char === "'") {
      if (next === "'") {
        i++;
      } else if (quoted || next === "{" || next === "}" || (next === "#" && depth > 0)) {
        quoted = !quoted;
      }
    } else if (!quoted) {
      if (char === "{") depth++;
      else if (char === "}") depth--;
      else if (char === "|" && depth === 0) {
        choices.push(source.slice(begin, i).trim());
        begin = i + 1;
      }
    }
  }
  return choices.length === 0 ? [source] : [...choices, source.slice(begin).trim()];
}

export function messageCompiler(message: unknown, { locale, key, onError }: MessageCompilerContext) {
  if (typeof message !== "string") {
    // If this calls Vue's onError, it returns the AST itself to a text caller.
    console.warn("Unsupported translation AST", key);
    return () => key;
  }
  try {
    const formatters = pluralChoices(message).map(
      choice =>
        new IntlMessageFormat(choice, formatLocale(locale), undefined, {
          ignoreTag: true,
        })
    );
    if (formatters.length === 1) return (ctx: MessageContext) => formatters[0]!.format(ctx.values);

    const choices = formatters.map((_, i) => String(i));
    return (ctx: MessageContext) => {
      const selected = Number(ctx.plural(choices));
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
