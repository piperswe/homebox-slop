import { ref, watch } from "vue";

// The layout owns the only timer. Pages invalidate its count after an action.
export function useRefreshInboxCount() {
  const revision = useState("inbox-revision", () => 0);
  return () => revision.value++;
}

export function useInboxCount() {
  const { tenant, session, readOnly } = useGarageContext();
  const auth = useAuthContext();
  const app = useNuxtApp();
  const revision = useState("inbox-revision", () => 0);
  const count = ref(0);
  watch(
    [tenant, session, () => auth.sessionVersion, readOnly],
    ([group, user, , offline], _, onCleanup) => {
      count.value = 0;
      if (!group || !user || offline) return;
      const groupId = group;
      let pending: AbortController | undefined;
      async function refresh() {
        pending?.abort();
        pending = new AbortController();
        const { signal } = pending;
        try {
          const response = await app.runWithContext(() => useUserApi(groupId).inbox.count(groupId, signal));
          if (!signal.aborted && !response.error) count.value = response.data.count;
        } catch {
          // Keep the last successful count until the next poll.
        }
      }
      void refresh();
      const stop = watch(revision, refresh);
      const timer = setInterval(refresh, 60_000);
      onCleanup(() => {
        pending?.abort();
        stop();
        clearInterval(timer);
      });
    },
    { immediate: true }
  );
  return count;
}
