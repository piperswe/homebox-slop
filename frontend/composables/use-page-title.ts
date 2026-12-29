import { toValue, type MaybeRefOrGetter } from "vue";

/**
 * Names the browser tab "HomeBox | <title>". A nested page's title is used instead of its parent's. Without a
 * title, for a record that is not loaded yet, whatever is outside or beside this one decides.
 */
export function usePageTitle(title: MaybeRefOrGetter<string | null | undefined>) {
  useHead({
    title: () => {
      const text = toValue(title)?.trim();
      return text ? `HomeBox | ${text}` : undefined;
    },
  });
}
