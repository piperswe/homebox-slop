import { computed, ref, watch } from "vue";
import type { InboxAction, InboxEntry } from "../lib/api/types/data-contracts";

type Action = InboxAction & { requiresNote?: boolean };

export function useInbox() {
  const { tenant, session, readOnly } = useGarageContext();
  const auth = useAuthContext();
  const app = useNuxtApp();
  const refreshCount = useRefreshInboxCount();
  const entries = ref<InboxEntry[]>();
  const sources = ["all", "enrichment", "maintenance", "garage", "warranty", "capture"] as const;
  const filter = ref<(typeof sources)[number]>("all");
  const groupOf = (row: InboxEntry) => (row.source === "enrichment_failed" ? "enrichment" : row.source);
  const counts = computed(() =>
    Object.fromEntries(
      sources.map(key => [key, entries.value?.filter(row => key === "all" || groupOf(row) === key).length ?? 0])
    )
  );
  const filtered = computed(
    () => entries.value?.filter(row => filter.value === "all" || groupOf(row) === filter.value) ?? []
  );
  const failed = ref(false);
  const notice = ref("");
  const busy = ref(false);
  const draft = ref<{ id: string; action: Action; note: string }>();
  const validNote = computed(() => !!draft.value?.note.trim() && Array.from(draft.value.note).length <= 500);
  let scope: AbortController;

  watch(
    [tenant, session, () => auth.sessionVersion],
    ([group, user], _, onCleanup) => {
      filter.value = "all";
      scope = new AbortController();
      const request = scope;
      onCleanup(() => request.abort());
      entries.value = undefined;
      draft.value = undefined;
      failed.value = false;
      busy.value = false;
      notice.value = "";
      if (group && user) void load();
    },
    { immediate: true }
  );

  async function load() {
    const group = tenant.value;
    if (!group) return;
    const { signal } = scope;
    failed.value = false;
    entries.value = undefined;
    try {
      const response = await app.runWithContext(() => useUserApi(group).inbox.list(group, signal));
      if (signal.aborted) return;
      if (response.error) failed.value = true;
      else entries.value = response.data ?? [];
    } catch {
      if (!signal.aborted) failed.value = true;
    }
  }

  async function act(entry: InboxEntry, action: Action) {
    if (busy.value || (readOnly.value && action.kind !== "open")) return;
    if (action.kind === "open" || action.kind === "rerun") {
      refreshCount();
      return navigateTo(action.kind === "rerun" ? `/item/${entry.itemId}?enrich=1` : action.href);
    }
    const group = tenant.value;
    if (!group || readOnly.value || !["answer", "dismiss", "complete", "discard", "snooze"].includes(action.kind))
      return;
    notice.value = "";
    let note = "";
    if (action.kind === "answer" && (action.requiresNote ?? entry.requiresNote)) {
      if (draft.value?.id !== entry.id || draft.value.action.id !== action.id) {
        draft.value = { id: entry.id, action, note: "" };
        return;
      }
      if (!validNote.value) return;
      note = draft.value.note.trim();
    }
    const { signal } = scope;
    busy.value = true;
    try {
      const api = await app.runWithContext(() => useUserApi(group));
      if (signal.aborted) return;
      const result =
        action.kind === "answer"
          ? await api.enrich.answer(
              group,
              entry.id.slice(entry.source.length + 1),
              { choice: action.id, note },
              {},
              signal
            )
          : action.kind === "dismiss"
            ? await api.inbox.dismiss(group, entry.id, signal)
            : action.kind === "snooze"
              ? await api.inbox.snooze(group, entry.id, 7, signal)
              : await api.inbox.act(group, entry.id, action.id, signal);
      if (signal.aborted) return;
      if (!result.error) {
        entries.value = entries.value?.filter(row => row.id !== entry.id);
        if (draft.value?.id === entry.id) draft.value = undefined;
      } else if (result.status === 409) {
        notice.value =
          (result.data as { code?: string })?.code === "proposal_changed" ? "inbox.changed" : "inbox.stale";
        draft.value = undefined;
        await load();
      } else notice.value = "inbox.action_failed";
    } catch {
      if (!signal.aborted) notice.value = "inbox.action_failed";
    } finally {
      if (!signal.aborted) {
        busy.value = false;
        refreshCount();
      }
    }
  }
  return {
    sources,
    filter,
    filtered,
    counts,
    entries,
    failed,
    notice,
    busy,
    draft,
    validNote,
    readOnly,
    act,
    load,
  };
}
