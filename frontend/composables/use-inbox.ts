import { computed, ref, watch } from "vue";
import type { InboxAction, InboxEntry } from "../lib/api/types/data-contracts";

type Action = InboxAction & { requiresNote?: boolean };

export function useInbox() {
  const { tenant, session, readOnly } = useGarageContext();
  const auth = useAuthContext();
  const app = useNuxtApp();
  const refreshCount = useRefreshInboxCount();
  const entries = ref<InboxEntry[]>();
  const failed = ref(false);
  const notice = ref("");
  const busy = ref(false);
  const draft = ref<{ id: string; action: Action; note: string }>();
  const validNote = computed(() => !!draft.value?.note.trim() && Array.from(draft.value.note).length <= 500);
  let scope: AbortController;

  watch(
    [tenant, session, () => auth.sessionVersion],
    ([group, user], _, onCleanup) => {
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
    if (busy.value) return;
    if (action.kind === "open" || action.kind === "rerun") {
      refreshCount();
      return navigateTo(action.kind === "rerun" ? `/item/${entry.itemId}?enrich=1` : action.href);
    }
    const group = tenant.value;
    if (!group || readOnly.value || (action.kind !== "answer" && action.kind !== "dismiss")) return;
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
          : await api.inbox.dismiss(group, entry.id, signal);
      if (signal.aborted) return;
      if (!result.error) {
        entries.value = entries.value?.filter(row => row.id !== entry.id);
        if (draft.value?.id === entry.id) draft.value = undefined;
      } else if (result.status === 409 && (result.data as { code?: string })?.code === "proposal_changed") {
        notice.value = "inbox.changed";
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
