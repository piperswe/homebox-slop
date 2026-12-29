import type { InjectionKey, Ref } from "vue";
import type { GroupMemberSummary } from "~/lib/api/types/data-contracts";
import { withReason } from "~/lib/request-error";

export const collectionMembersKey: InjectionKey<{
  members: Readonly<Ref<GroupMemberSummary[]>>;
  loading: Readonly<Ref<boolean>>;
  error: Readonly<Ref<string | null>>;
  load: () => Promise<void>;
  canRemove: (id: string) => boolean;
  remove: (id: string) => Promise<void>;
}> = Symbol("collection-members");

export function collectionRequestError(response: { data: unknown; status: number }, fallback: string): string {
  return withReason(fallback, response.data);
}
