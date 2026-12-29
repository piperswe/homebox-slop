import type { SectionId } from "~~/lib/navigation";

/**
 * Lets a page say which section it belongs to where its path cannot: a vehicle and
 * a cable both live at /item/{id}, but belong to Garage and Cable Library.
 */
export function useNavigationSection(section?: () => SectionId | null) {
  const published = useState<{ owner: string; id: SectionId } | null>("navigation-section", () => null);
  if (section) {
    const owner = useId();
    watch(
      section,
      id => {
        if (id) published.value = { owner, id };
        else if (published.value?.owner === owner) published.value = null;
      },
      { immediate: true }
    );
    // The next page is set up before this one is removed, so clear only our own.
    onScopeDispose(() => {
      if (published.value?.owner === owner) published.value = null;
    });
  }
  return computed(() => published.value?.id ?? null);
}
