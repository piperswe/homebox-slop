import { test as base } from "@playwright/test";

export * from "@playwright/test";

export const test = base.extend({
  locale: "en-US",
  context: async ({ context, browserName }, use, testInfo) => {
    // Without a graphics card WebKit takes most of a test to draw the shadows of cards.
    // Focus rings are drawn the same way, and stay.
    if (browserName === "webkit") {
      await context.addInitScript(() => {
        const style = document.createElement("style");
        style.textContent = ".shadow { --tw-shadow: 0 0 #0000 !important }";
        const add = () => document.documentElement.append(style);
        if (document.documentElement) add();
        else document.addEventListener("DOMContentLoaded", add);
      });
    }
    const misses = new Set<string>();
    await context.exposeBinding(
      "__homeboxReportMissingTranslation",
      ({ frame }, locale: string, activeLocale: string, key: string) => {
        // A fallback test may allow a specific English key or a specific secondary locale.
        const allowed = testInfo.annotations.some(({ type, description }) =>
          locale === "en"
            ? type === "allow-missing-english-translation" && description === key
            : type === "allow-locale-fallback" &&
              description === activeLocale &&
              locale.split("-")[0] === activeLocale.split("-")[0]
        );
        if (!allowed) {
          const path = URL.parse(frame.url())?.pathname ?? "(unknown page)";
          misses.add(`${path}: ${key} (${locale}, active locale ${activeLocale})`);
        }
      }
    );
    await use(context);

    // Give the binding time to deliver misses from the final render.
    if (testInfo.status !== "timedOut") {
      let timer: ReturnType<typeof setTimeout> | undefined;
      await Promise.race([
        Promise.allSettled(
          context
            .pages()
            .filter(page => !page.isClosed())
            .map(page => page.evaluate(() => undefined))
        ),
        new Promise<void>(resolve => {
          timer = setTimeout(resolve, 500);
        }),
      ]);
      clearTimeout(timer);
    }
    if (misses.size) {
      throw new Error(`Missing translations rendered during this test:\n${[...misses].sort().join("\n")}`);
    }
  },
});

export function allowLocaleFallback(locale: string) {
  test.info().annotations.push({ type: "allow-locale-fallback", description: locale });
}
