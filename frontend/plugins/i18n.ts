import { useEventListener } from "@vueuse/core";
import { createI18n, type DefineLocaleMessage, type MessageCompiler } from "vue-i18n";
import { normalizeLanguageCatalog, selectTranslationLocale, translationLocale } from "../lib/format-locale";
import english from "../locales/en.json";
import { messageCompiler } from "../lib/i18n-message";

type Catalog = DefineLocaleMessage;
const loaders = import.meta.glob<Catalog>(["../locales/*.json", "!../locales/en.json"], { import: "default" });
const catalogs = new Map(
  Object.entries(loaders).map(([path, load]) => [translationLocale(path.slice("../locales/".length, -5)), load])
);
export const translationLocales = ["en", ...catalogs.keys()].sort();

export default defineNuxtPlugin(async ({ vueApp }) => {
  const currentLocale = (preference: string | null | undefined) => {
    const browser = globalThis.navigator;
    const languages = [...(browser?.languages ?? [])];
    if (browser?.language) languages.push(browser.language);
    return selectTranslationLocale(translationLocales, preference, languages);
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
    locale: "en" as string,
    messageCompiler: messageCompiler as unknown as MessageCompiler,
    messages: { en: normalizeLanguageCatalog(english) } as Record<string, Catalog>,
    missing:
      typeof reportMissing === "function"
        ? (locale, key, _instance, type) => {
            if (type === "translate") {
              void reportMissing(locale, i18n.global.locale.value, key).catch(() => {});
            }
          }
        : undefined,
  });
  let revision = 0;
  async function activate(language: string | null | undefined) {
    const requested = ++revision;
    const locale = currentLocale(language);
    if (!i18n.global.availableLocales.includes(locale)) {
      try {
        const catalog = await catalogs.get(locale)?.();
        if (!catalog || requested !== revision) return;
        i18n.global.setLocaleMessage(locale, normalizeLanguageCatalog(catalog));
      } catch {
        // Keep the preference when the catalog is unavailable offline.
        return;
      }
    }
    if (requested === revision) i18n.global.locale.value = locale;
  }

  watch(() => preferences.value.language, activate);
  useEventListener("online", () => void activate(preferences.value.language));
  await activate(preferences.value.language);
  vueApp.use(i18n);

  return {
    provide: {
      i18nGlobal: i18n.global,
    },
  };
});
