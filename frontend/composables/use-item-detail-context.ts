import type { Ref } from "vue";

/** A mounted item page owns its initial auth/collection context and each route
 * generation. Never let a late confirmation or response adopt a new route. */
export function useItemDetailContext(itemId: Ref<string>) {
  const auth = useAuthContext();
  const preferences = useViewPreferences();
  const tenant = () => preferences.value.collectionId || auth.user?.defaultGroupId || null;
  const initialTenant = ref(tenant());
  const session = auth.sessionVersion;
  const scopeKey = `${session}:${initialTenant.value ?? "default"}`;
  const scopeInvalidated = ref(false);
  let active = true;
  let generation = 0;

  const sameScope = () =>
    !scopeInvalidated.value && auth.sessionVersion === session && tenant() === initialTenant.value;
  const scopeCurrent = computed(sameScope);
  watch(itemId, () => generation++, { flush: "sync" });
  watch(
    [tenant, () => auth.sessionVersion],
    ([selected, currentSession]) => {
      // On initial hydration the implicit server default may become known.
      // The API client already uses that same default if no tenant was selected.
      if (initialTenant.value === null && currentSession === session && selected === auth.user?.defaultGroupId) {
        initialTenant.value = selected;
        return;
      }
      if (selected !== initialTenant.value || currentSession !== session) {
        generation++;
        scopeInvalidated.value = true;
      }
    },
    { flush: "sync" }
  );
  onBeforeUnmount(() => {
    active = false;
    generation++;
  });

  function capture(id: string) {
    const ticket = generation;
    return {
      id,
      current: () => active && sameScope() && generation === ticket && itemId.value === id,
      sameScope,
    };
  }
  return { capture, sameScope, scopeKey, scopeCurrent };
}
