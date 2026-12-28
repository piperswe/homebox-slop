/** How long a tab's claim is honoured; longer than a create request can take. */
const CLAIM_LIFETIME_MS = 90_000;
/** How long another tab's write gets to show up before a claim counts as won. */
const SETTLE_MS = 100;
/** A write takes no time, so a tab that closed during one must not hold the others up. */
const WRITE_CLAIM_LIFETIME_MS = 10_000;
const WRITE_TIMEOUT_MS = 15_000;

type Claim = { id: string; until: number };
type ClaimPolicy = { strict?: boolean; renew?: boolean };

function readClaim(name: string): Claim | null | undefined {
  try {
    return JSON.parse(localStorage.getItem(`${name}/claim`) ?? "null");
  } catch {
    return undefined;
  }
}

export async function claimInUse(name: string): Promise<boolean> {
  try {
    if (globalThis.navigator?.locks) {
      const state = await navigator.locks.query();
      return state.held?.some(lock => lock.name === name) ?? false;
    }
    const claim = readClaim(name);
    return claim === undefined || (claim?.until ?? 0) > Date.now();
  } catch {
    return true;
  }
}

/**
 * Runs `task` while no other tab runs one of the same name, telling it whether it got
 * that turn. Web Locks need a secure context, so a plain-HTTP server falls back to a
 * claim in localStorage: write it, wait, and go ahead only if it is still ours. Tabs
 * that both found it free then agree on the one that wrote last.
 */
export async function exclusively<T>(
  name: string,
  task: (granted: boolean) => Promise<T>,
  claimLifetimeMs = CLAIM_LIFETIME_MS,
  policy: ClaimPolicy = {}
): Promise<T> {
  const locks = globalThis.navigator?.locks;
  if (locks) return (await locks.request(name, { ifAvailable: true }, lock => task(lock !== null))) as T;

  const key = `${name}/claim`;
  const id = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
  const holder = () => readClaim(name);
  const current = holder();
  if ((current?.until ?? 0) > Date.now() || (policy.strict && current === undefined)) return task(false);
  const write = () => localStorage.setItem(key, JSON.stringify({ id, until: Date.now() + claimLifetimeMs }));
  try {
    write();
  } catch {
    return task(!policy.strict);
  }
  await new Promise(resolve => setTimeout(resolve, SETTLE_MS));
  if (holder()?.id !== id) return task(false);

  const renew = policy.renew
    ? setInterval(
        () => {
          if (holder()?.id !== id) return;
          try {
            write();
          } catch {
            // The last successful lease remains valid until its conservative deadline.
          }
        },
        Math.min(30_000, Math.floor(claimLifetimeMs / 2))
      )
    : undefined;
  try {
    return await task(true);
  } finally {
    clearInterval(renew);
    try {
      if (holder()?.id === id) localStorage.removeItem(key);
    } catch {
      // An inaccessible lease expires without another write.
    }
  }
}

/** Like `exclusively`, but waits for the turn. Rejects if it has not come in `timeoutMs`. */
export async function inTurn<T>(
  name: string,
  task: () => Promise<T>,
  timeoutMs: number,
  claimLifetimeMs?: number,
  policy?: ClaimPolicy
): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const turn = await exclusively(
      name,
      async granted => (granted && Date.now() < deadline ? { result: await task() } : null),
      claimLifetimeMs,
      policy
    );
    if (turn) return turn.result;
    const remaining = deadline - Date.now();
    if (remaining > 0) await new Promise(resolve => setTimeout(resolve, Math.min(remaining, SETTLE_MS)));
  }
  throw new Error("timed out waiting for another tab");
}

/**
 * Runs `write` when no other tab is running one of the same name, in the order asked.
 * If a turn never comes it runs anyway, so that a change is never lost.
 */
export async function serialized(name: string, write: () => void): Promise<void> {
  const locks = globalThis.navigator?.locks;
  if (locks) {
    await locks.request(name, async () => write());
    return;
  }

  let ran = false;
  const once = async () => {
    ran = true;
    write();
  };
  try {
    await inTurn(name, once, WRITE_TIMEOUT_MS, WRITE_CLAIM_LIFETIME_MS);
  } catch (error) {
    if (ran) throw error;
    write();
  }
}

/** A destructive reconciliation must never fall back to an uncoordinated write. */
export async function strictSessionWrite<T>(name: string, write: () => T): Promise<T> {
  if (globalThis.navigator?.locks) {
    return navigator.locks.request(name, { signal: AbortSignal.timeout(WRITE_TIMEOUT_MS) }, () => write());
  }
  return inTurn(name, async () => write(), WRITE_TIMEOUT_MS, WRITE_CLAIM_LIFETIME_MS, { strict: true });
}
