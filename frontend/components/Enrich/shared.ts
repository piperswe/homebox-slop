import type { TResponse } from "~/lib/requests";
import type { EnrichRun, EnrichStageRow } from "~/lib/api/types/data-contracts";

export function read<T>(reply: TResponse<T>): T {
  if (reply.error || reply.fromCache) throw new Error((reply.data as { code?: string } | null)?.code ?? "failed");
  return reply.data;
}
export function problem(e: unknown) {
  const code = e instanceof Error ? e.message : String(e);
  return (
    "enrich.problem." +
    (/^(no_model|unpriced|proposal_changed|invalid|seal_key|access_revoked|quota:ai|ceiling:(item|batch|day|month|ai_month))$/.test(
      code
    )
      ? code.replace(":", "_")
      : "failed")
  );
}
export function outcome(run: EnrichRun) {
  return run.Outcome as { agreed?: number; different?: number; applied: number; files: number; links: number } | null;
}
export async function isOwner(api: ReturnType<typeof useUserApi>, id: string, user?: string) {
  const members = await api.group.getMembers(id);
  return !members.error && !members.fromCache && members.data.some(m => m.id === user && m.role === "owner");
}
export function cost(row: { CostMicros: number; UnknownCosts: number }) {
  return fmtMoney(row.CostMicros / 1000000, "USD", row.CostMicros % 10000 ? 6 : 2);
}

type Progress = { ID?: string; State?: string; Stages?: { State?: string }[] } | null | undefined;

// progressed says whether a polled status shows the same run further along
// than before: a stage or the run itself changed state. Stages write to the
// item as they finish, so the page showing the item needs to read it again.
export function progressed(before: Progress, after: Progress) {
  if (!before || !after || before.ID !== after.ID) return false;
  const shape = (run: NonNullable<Progress>) => [run.State, ...(run.Stages ?? []).map(row => row.State)].join();
  return shape(before) !== shape(after);
}

type FileDecision = {
  files?: { link: boolean; skipped?: string; title?: string; url?: string; blocker?: string }[] | null;
  platforms?: { platform: string; architecture: string; version?: string; status: string }[] | null;
};

export function stageFiles({
  Stage,
  Decision,
  Reason,
}: Pick<EnrichStageRow, "Stage" | "Decision"> & { Reason?: string }) {
  if (
    !Decision ||
    Reason === "not_selected" ||
    Reason === "stage_off" ||
    !["documents", "drivers", "purchase", "warranty", "garage"].includes(Stage)
  )
    return;
  const decision = Decision as FileDecision;
  const additions = (decision.files ?? []).filter(file => !file.skipped);
  if (!additions.length && (Stage === "purchase" || Stage === "warranty" || Stage === "garage")) return;
  const links = additions.filter(file => file.link);
  return {
    counts: { files: additions.length - links.length, links: links.length },
    links,
    platforms: Stage === "drivers" ? (decision.platforms ?? []) : [],
  };
}
