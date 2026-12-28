import { BaseAPI, route } from "../base";
import type { CoverageReport, GarageWarrantyOverview } from "../types/data-contracts";

export class CoverageAPI extends BaseAPI {
  get(tenant?: string, signal?: AbortSignal) {
    return this.http.get<CoverageReport>({
      url: route("/coverage"),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
      signal,
    });
  }

  warranties(tenant: string, signal?: AbortSignal) {
    return this.http.get<GarageWarrantyOverview>({
      url: route("/garage/warranties"),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
}
