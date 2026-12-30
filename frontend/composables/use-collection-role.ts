import type { MaybeRefOrGetter } from "vue";

/**
 * Whether the signed-in user owns `collection`, as only owners can change its settings.
 * Null until a live answer says which, so that no role is claimed before.
 */
export function useCollectionRole(collection: MaybeRefOrGetter<string | null | undefined>) {
  const auth = useAuthContext();
  const nuxt = useNuxtApp();
  const role = ref<"owner" | "member" | null>(null);
  watch(
    [() => toValue(collection), () => auth.sessionVersion],
    async ([id], _, onCleanup) => {
      role.value = null;
      if (!id) return;
      const request = new AbortController();
      onCleanup(() => request.abort());
      try {
        const api = await nuxt.runWithContext(() => useUserApi(id));
        const response = await api.group.getMembers(id, request.signal);
        if (request.signal.aborted || response.error || response.fromCache || !Array.isArray(response.data)) return;
        const self = response.data.find(member => member.id === auth.user?.id);
        if (self?.role === "owner") role.value = "owner";
        else if (self?.role === "user") role.value = "member";
      } catch (error) {
        if (!request.signal.aborted) console.error("Role lookup failed", error);
      }
    },
    { immediate: true }
  );
  return role;
}
