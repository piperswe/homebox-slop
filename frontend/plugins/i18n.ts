/* eslint-disable @typescript-eslint/no-explicit-any */
import type { CompileError, MessageContext } from "vue-i18n";
import { createI18n } from "vue-i18n";
import { IntlMessageFormat } from "intl-messageformat";
import { formatLocale, normalizeLanguageCatalog, translationLocale } from "~~/lib/format-locale";

export default defineNuxtPlugin(({ vueApp }) => {
  function checkDefaultLanguage() {
    let matched = null;
    const languages = Object.getOwnPropertyNames(messages());
    const matching = navigator.languages.filter(lang => languages.some(l => l.toLowerCase() === lang.toLowerCase()));
    if (matching.length > 0) {
      matched = matching[0];
    }
    if (!matched) {
      languages.forEach(lang => {
        const languagePartials = navigator.language.split("-")[0];
        if (lang.toLowerCase() === languagePartials) {
          matched = lang;
        }
      });
    }
    return matched;
  }
  const preferences = useViewPreferences();
  const reportMissing = (
    globalThis as typeof globalThis & {
      __homeboxReportMissingTranslation?: (locale: string, activeLocale: string, key: string) => Promise<void>;
    }
  ).__homeboxReportMissingTranslation;
  const i18n = createI18n({
    fallbackLocale: "en",
    globalInjection: true,
    legacy: false,
    locale: translationLocale(preferences.value.language || checkDefaultLanguage() || "en"),
    messageCompiler,
    messages: messages(),
    missing:
      typeof reportMissing === "function"
        ? (locale, key, _instance, type) => {
            if (type === "translate") {
              void reportMissing(locale, i18n.global.locale.value, key).catch(() => {});
            }
          }
        : undefined,
  });
  vueApp.use(i18n);

  watch(
    () => preferences.value.language,
    language => {
      if (!language) {
        return;
      }

      i18n.global.locale.value = translationLocale(language);
    }
  );

  return {
    provide: {
      i18nGlobal: i18n.global,
    },
  };
});

export const messages = () => {
  const messages: Record<string, any> = {};
  const modules = import.meta.glob<Record<string, unknown>>("~//locales/**.json", {
    eager: true,
    import: "default",
  });
  for (const path in modules) {
    const key = translationLocale(path.slice(9, -5));
    messages[key] = normalizeLanguageCatalog(modules[path]!);
  }
  return messages;
};

export const messageCompiler: (
  message: string | any,
  {
    locale,
    key,
    onError,
  }: {
    locale: any;
    key: any;
    onError: any;
  }
) => (ctx: MessageContext) => unknown = (message, { locale, key, onError }) => {
  if (typeof message === "string") {
    /**
     * You can tune your message compiler performance more with your cache strategy or also memoization at here
     */
    const formatter = new IntlMessageFormat(message, formatLocale(locale));
    return (ctx: MessageContext) => {
      return formatter.format(ctx.values);
    };
  } else {
    /**
     * for AST.
     * If you would like to support it,
     * You need to transform locale messages such as `json`, `yaml`, etc. with the bundle plugin.
     */
    if (onError) {
      onError(new Error("not support for AST") as CompileError);
    }
    return () => key;
  }
};
