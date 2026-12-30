import { useAuthContext } from "~/composables/use-auth-context";
import { useViewPreferences } from "~/composables/use-preferences";

/**
 * The ID of the collection the app works with. Until the list of collections is here, that is
 * the user's default one, so that it does not seem to change when the list arrives.
 */
export function useCurrentCollection() {
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  return computed(() => preferences.value.collectionId ?? auth.user?.defaultGroupId ?? null);
}
