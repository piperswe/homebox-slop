import type { InjectionKey, Ref } from "vue";
import type { GroupMemberSummary } from "~/lib/api/types/data-contracts";

export const collectionMembersKey: InjectionKey<{
  members: Readonly<Ref<GroupMemberSummary[]>>;
  loading: Readonly<Ref<boolean>>;
  error: Readonly<Ref<string | null>>;
  load: () => Promise<void>;
  canRemove: (id: string) => boolean;
  remove: (id: string) => Promise<void>;
}> = Symbol("collection-members");

export function collectionRequestError(response: { data: unknown; status: number }, fallback: string): string {
  const body = response.data;
  if (body && typeof body === "object" && "error" in body && typeof body.error === "string" && body.error) {
    return body.error;
  }
  return response.status > 0 ? `${fallback.trimEnd()} ${response.status}` : fallback.trimEnd();
}
