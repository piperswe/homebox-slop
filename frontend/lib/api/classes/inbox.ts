import { BaseAPI, route } from "../base";
import type { InboxCount, InboxDismiss, InboxEntry } from "../types/data-contracts";

/** Member-specific views must never be served from a shared request cache. */
export class InboxAPI extends BaseAPI {
  list(tenant: string, signal?: AbortSignal, identifiers = false) {
    return this.http.get<InboxEntry[]>({
      url: route("/inbox", identifiers ? { identifiers } : {}),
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
}
