<script setup lang="ts">
  import { computed } from "vue";
  import { useI18n } from "vue-i18n";
  import * as Locales from "date-fns/locale";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Label } from "@/components/ui/label";
  import { fmtDate } from "~~/composables/use-formatters";
  import { DATE_FORMATS } from "~~/lib/datelib/dateFormat";
  import { localeMeasurementSystem, measurementLocale } from "~~/composables/use-measurement";
  import { formatLocale, localeCatalog } from "~~/lib/format-locale";
  import { translationLocales } from "~~/plugins/i18n";
  import nativeNames from "~~/lib/translation-names.json";
  import { useViewPreferences } from "~~/composables/use-preferences";

  const preferences = useViewPreferences();
  const { t } = useI18n();
  const dateFormats = DATE_FORMATS;

  function nativeLanguageName(locale: string) {
    return nativeNames[locale as keyof typeof nativeNames] ?? t("languages." + locale, 1, { locale: "en" });
  }

  const locales = computed(() =>
    Object.values(Locales).map(l => {
      return {
        code: l.code,
        name:
          new Intl.DisplayNames([formatLocale(preferences.value.language)], { type: "language" }).of(l.code) ?? l.code,
        localName: new Intl.DisplayNames([l.code], { type: "language" }).of(l.code) ?? l.code,
      };
    })
  );

  defineProps({
    expanded: {
      type: Boolean,
      default: true,
    },
  });

  function setLanguage(lang: string) {
    preferences.value.language = localeCatalog(lang);
  }

  function setOverrideLocale(locale: string | undefined) {
    if (locale === undefined || locale === preferences.value.overrideFormatLocale) {
      preferences.value.overrideFormatLocale = undefined;
    } else {
      preferences.value.overrideFormatLocale = locale;
    }
  }

  // "auto" stands in for a null preference, which follows the locale
  const measurementSystem = computed({
    get: () => preferences.value.measurementSystem ?? "auto",
    set: (value: string) => {
      preferences.value.measurementSystem = value === "metric" || value === "imperial" ? value : null;
    },
  });

  const localeSystem = computed(() => {
    // read the override so the label updates when it changes
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    const locale = preferences.value.overrideFormatLocale;
    return localeMeasurementSystem(measurementLocale());
  });

  const dateExample = computed(() => {
    // hack to force vue to update
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    const locale = preferences.value.overrideFormatLocale;
    return fmtDate(new Date(Date.now() - 15 * 60000), "relative");
  });
</script>

<template>
  <div class="w-full" :class="{ 'p-5 pt-0': expanded }">
    <Label v-if="expanded" for="language"> {{ $t("profile.language") }} </Label>
    <Select
      :model-value="$i18n.locale"
      @update:model-value="
        event => {
          setLanguage(event as string);
        }
      "
    >
      <SelectTrigger id="language" :aria-label="$t('profile.language')">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem v-for="lang in translationLocales" :key="lang" :value="lang">
          {{ $t(`languages.${lang}`) }} ({{ nativeLanguageName(lang) }})
        </SelectItem>
      </SelectContent>
    </Select>
    <template v-if="expanded">
      <Label for="overrideLocale"> {{ $t("profile.override_locale") }} </Label>
      <Select
        :model-value="preferences.overrideFormatLocale"
        @update:model-value="
          val => {
            setOverrideLocale(val?.toString());
          }
        "
      >
        <SelectTrigger id="overrideLocale">
          <SelectValue :placeholder="$t('profile.no_override')" />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="locale in locales" :key="locale.code" :value="locale.code">
            {{ locale.name }} - ({{ locale.localName }})
          </SelectItem>
        </SelectContent>
      </Select>
      <Label for="dateFormat"> {{ $t("profile.date_format") }} </Label>
      <Select v-model="preferences.dateFormat">
        <SelectTrigger id="dateFormat">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="option in dateFormats" :key="option" :value="option">
            {{ option === "locale-default" ? $t("profile.date_format_default") : option }}
          </SelectItem>
        </SelectContent>
      </Select>
      <p class="m-2 text-sm">{{ $t("profile.example") }}: {{ $t("global.created") }} {{ dateExample }}</p>
      <Label for="measurementSystem"> {{ $t("profile.measurement_system") }} </Label>
      <Select v-model="measurementSystem">
        <SelectTrigger id="measurementSystem">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="auto">
            {{ $t("profile.measurement_auto", { system: $t(`profile.measurement_${localeSystem}`) }) }}
          </SelectItem>
          <SelectItem value="metric">{{ $t("profile.measurement_metric") }}</SelectItem>
          <SelectItem value="imperial">{{ $t("profile.measurement_imperial") }}</SelectItem>
        </SelectContent>
      </Select>
    </template>
  </div>
</template>
