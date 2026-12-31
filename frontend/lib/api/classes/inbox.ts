import { BaseAPI, route } from "../base";
import type { InboxAct, InboxSnooze, InboxCount, InboxDismiss, InboxEntry } from "../types/data-contracts";

/** Member-specific views must never be served from a shared request cache. */
export class InboxAPI extends BaseAPI {
  list(tenant: string, signal?: AbortSignal, identifiers = false, duplicatesOnly = false) {
    return this.http.get<InboxEntry[]>({
      url: route("/inbox", { ...(identifiers ? { identifiers } : {}), ...(duplicatesOnly ? { duplicatesOnly } : {}) }),
      headers: { "X-Tenant": tenant },
      signal,
      cache: "no-store",
    });
  }

  count(tenant: string, signal?: AbortSignal) {
    return this.http.get<InboxCount>({
      url: route("/inbox/count"),
      headers: { "X-Tenant": tenant },
      signal,
      cache: "no-store",
    });
  }

  dismiss(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.post<InboxDismiss, void>({
      url: route("/inbox/dismiss"),
      body: { id },
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
  act(tenant: string, id: string, action: string, signal?: AbortSignal) {
    return this.http.post<InboxAct, void>({
      url: route("/inbox/act"),
      body: { id, action },
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
  snooze(tenant: string, id: string, days: number, signal?: AbortSignal) {
    return this.http.post<InboxSnooze, void>({
      url: route("/inbox/snooze"),
      body: { id, days },
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
}
