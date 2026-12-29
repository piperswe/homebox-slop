/* eslint-disable @typescript-eslint/no-explicit-any */
import { createI18n } from "vue-i18n";
import { normalizeLanguageCatalog, selectTranslationLocale, translationLocale } from "../lib/format-locale";
import { messageCompiler } from "../lib/i18n-message";

export default defineNuxtPlugin(({ vueApp }) => {
  const catalogs = messages();
  const catalogNames = Object.keys(catalogs);
  const currentLocale = (preference: string | null | undefined) => {
    const browser = globalThis.navigator;
    const languages = [...(browser?.languages ?? [])];
    if (browser?.language) languages.push(browser.language);
    return selectTranslationLocale(catalogNames, preference, languages);
  };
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
    locale: currentLocale(preferences.value.language),
    messageCompiler,
    messages: catalogs,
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
      i18n.global.locale.value = currentLocale(language);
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
  const modules = import.meta.glob<Record<string, unknown>>("../locales/*.json", {
    eager: true,
    import: "default",
  });
  for (const path in modules) {
    const key = translationLocale(path.slice("../locales/".length, -5));
    messages[key] = normalizeLanguageCatalog(modules[path]!);
  }
  return messages;
};
