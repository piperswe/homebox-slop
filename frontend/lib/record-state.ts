/** Why a page has no record to show. */
export type RecordFailure = "missing" | "failed";

interface FailedResponse {
  status?: number;
  networkError?: boolean;
}

interface RecordResponse extends FailedResponse {
  error: boolean;
  fromCache?: boolean;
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

/** Whether the server itself has just said what this record is, or that it is not to be had. */
export function isLiveAnswer(response: RecordResponse): boolean {
  return isRefusal(response) || (!response.error && !response.fromCache);
}

/**
 * Remembers that the server refused a record. The copy that the service worker kept
 * from before must not bring it back; only the server itself can.
 */
export function createRefusalMemory() {
  let refused: { key: string; status?: number } | null = null;
  return {
    /** The answer to go by for `key`, which names the record, its collection and the session. */
    check<T extends RecordResponse>(key: string, response: T): T {
      if (isRefusal(response)) refused = { key, status: response.status };
      else if (refused?.key === key) {
        if (response.fromCache) return { ...response, error: true, networkError: true };
        if (!response.error) refused = null;
      }
      return response;
    },
    /** How the server refused `key`, if that is the last thing it said about it. */
    last(key: string): FailedResponse | null {
      return refused?.key === key ? { status: refused.status } : null;
    },
  };
}

/** The RecordError behind an error from useAsyncData, which wraps what its handler throws. */
export function asRecordError(error: unknown): RecordError | null {
  const cause = (error as { cause?: unknown } | null | undefined)?.cause;
  return [error, cause].find(e => e instanceof RecordError) ?? null;
}
