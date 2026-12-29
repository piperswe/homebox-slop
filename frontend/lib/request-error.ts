/** What the server sends with a request that it refused. */
type Refusal = { error?: unknown; code?: unknown } | null | undefined;

// These say no more than the message of the page does.
const EMPTY_REASONS = new Set(["", "unknown error", "not found", "validation error", "unauthorized"]);

/**
 * Says what failed in the language of the page, and then why. The server gives
 * its reason in English and as a fragment, so it never stands on its own.
 */
export function withReason(message: string, refusal: unknown): string {
  const reason = (refusal as Refusal)?.error;
  const summary = message.trim();
  const detail = typeof reason === "string" ? reason.trim() : "";
  if (EMPTY_REASONS.has(detail.toLowerCase())) return summary;
  return `${sentence(summary)} ${sentence(detail.charAt(0).toUpperCase() + detail.slice(1))}`;
}

const sentence = (text: string) => (/[.!?…。！？]$/.test(text) ? text : text + ".");

const CABLE_HISTORY = ["cable_has_stock", "cable_has_tests", "cable_has_connections"];

/** The message for a part of a cable that its history keeps as it is. */
export function cableHistoryMessage(refusal: unknown): string | undefined {
  const code = (refusal as Refusal)?.code;
  return typeof code === "string" && CABLE_HISTORY.includes(code) ? "cables.history." + code : undefined;
}
