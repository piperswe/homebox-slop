/** Why a page has no record to show. */
export type RecordFailure = "missing" | "failed";

interface FailedResponse {
  status?: number;
  networkError?: boolean;
}

/** A load failure that keeps what the page needs to explain it or to recover. */
export class RecordError extends Error {
  readonly status: number;
  readonly networkError: boolean;

  constructor(message: string, response: FailedResponse) {
    super(message);
    this.name = "RecordError";
    this.status = response.status ?? 0;
    this.networkError = response.networkError === true;
  }
}

const canonical = /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i;

/** One spelling for the ways the server accepts an ID; anything else is left as it is. */
export function canonicalRecordId(id: string): string {
  const hyphenated =
    /^\{(.{36})\}$/.exec(id)?.[1] ??
    /^urn:uuid:(.{36})$/i.exec(id)?.[1] ??
    (id.length === 32 ? id.replace(/^(.{8})(.{4})(.{4})(.{4})/, "$1-$2-$3-$4-") : id);
  return canonical.test(hyphenated) ? hyphenated.toLowerCase() : id;
}

/** Entities, tags and templates: the server refuses any other id with a 400, not a 404. */
export function isRecordId(id: string): boolean {
  return canonical.test(canonicalRecordId(id));
}

/** The asset IDs the server can parse: digits, with at most one hyphen between them. */
export function isAssetId(id: string): boolean {
  return /^\d+(-\d+)?$/.test(id) && BigInt(id.replace("-", "")) < 2n ** 63n;
}

/**
 * Tells a record that is not there from one that could not be loaded. A refused
 * request (401, 403) is a failure: calling it "not found" would hide the reason.
 */
export function recordFailure(response: FailedResponse | null | undefined, validId: boolean): RecordFailure {
  if (!validId) return "missing";
  return !response?.networkError && response?.status === 404 ? "missing" : "failed";
}

/**
 * Whether the server no longer gives this record out, so that a copy on screen must
 * go too. An unreachable or failing server says nothing about the record.
 */
export function isRefusal(response: FailedResponse): boolean {
  return !response.networkError && [401, 403, 404].includes(response.status ?? 0);
}

/** The RecordError behind an error from useAsyncData, which wraps what its handler throws. */
export function asRecordError(error: unknown): RecordError | null {
  const cause = (error as { cause?: unknown } | null | undefined)?.cause;
  return [error, cause].find(e => e instanceof RecordError) ?? null;
}
