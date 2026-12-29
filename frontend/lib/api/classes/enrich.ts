import { BaseAPI, route } from "../base";
import type { EnrichSettings } from "../types/data-contracts";

/** Per-collection enrichment configuration. Owners only. */
export class EnrichAPI extends BaseAPI {
  settings(tenant: string, signal?: AbortSignal) {
    return this.http.get<EnrichSettings>({
      url: route("/enrichment/settings"),
      headers: { "X-Tenant": tenant },
      signal,
      cache: "no-store",
    });
  }

  /** Sends back the version that was read; a 409 means someone saved in between. */
  saveSettings(tenant: string, body: EnrichSettings, signal?: AbortSignal) {
    return this.http.put<EnrichSettings, EnrichSettings>({
      url: route("/enrichment/settings"),
      body,
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
}
