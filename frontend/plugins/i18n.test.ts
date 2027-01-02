import { afterEach, expect, it, vi } from "vitest";
import { createApp, effectScope, nextTick, ref, watch } from "vue";

afterEach(() => vi.unstubAllGlobals());

it("follows browser languages after clearing the stored language in the running plugin", async () => {
  const preferences = ref<{ language: string | null }>({ language: "fr-CA" });
  vi.stubGlobal("defineNuxtPlugin", (setup: unknown) => setup);
  vi.stubGlobal("useViewPreferences", () => preferences);
  vi.stubGlobal("watch", watch);
  vi.stubGlobal("navigator", {
    languages: ["unsupported", "NB_no"],
    language: "unsupported",
  });
  const { default: plugin } = await import("./i18n");
  const scope = effectScope();

  try {
    const app = createApp({});
    const result = await scope.run(() => plugin({ vueApp: app } as unknown as Parameters<typeof plugin>[0]));
    const global = result?.provide?.i18nGlobal;
    if (!global) throw new Error("The i18n plugin did not provide a composer");
    expect(global.locale.value).toBe("fr");
    expect(global.availableLocales).toEqual(["en", "fr"]);

    preferences.value.language = null;
    await nextTick();
    await vi.waitFor(() => expect(global.locale.value).toBe("nb-NO"));

    preferences.value.language = "en@pirate";
    await nextTick();
    await vi.waitFor(() => expect(global.locale.value).toBe("en-x-pirate"));
    expect(global.t("languages.en-x-pirate")).toBe("English (Pirate)");
  } finally {
    scope.stop();
  }
});
