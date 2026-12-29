import { BaseAPI, route } from "../base";
import type { AiJobProgress, GroupStatistics, TotalsByOrganizer, ValueOverTime } from "../types/data-contracts";

export interface IndexWorkerProgress {
  state: "idle" | "queued" | "working" | "backing_off" | "blocked";
  failure?:
    | "provider_access"
    | "rate_limited"
    | "provider_unavailable"
    | "provider_rejected"
    | "timeout"
    | "index_limit"
    | "index_error";
  lastAttemptAt?: string;
  lastSuccessAt?: string;
  nextRetryAt?: string;
}

export interface IndexCounts {
  enabled: boolean;
  total: number;
  indexed: number;
  stale: number;
  noSignal: number;
  ready: boolean;
  worker?: IndexWorkerProgress;
}

export interface SearchIndexProgress {
  build?: AiJobProgress;
  enabled: boolean;
  experimental: boolean;
  text: IndexCounts;
  photos: IndexCounts;
}

function YYYY_MM_DD(date?: Date): string {
  if (!date) {
    return "";
  }
  // with leading zeros
  const year = date.getFullYear();
  const month = (date.getMonth() + 1).toString().padStart(2, "0");
  const day = date.getDate().toString().padStart(2, "0");
  return `${year}-${month}-${day}`;
}
export class StatsAPI extends BaseAPI {
  totalPriceOverTime(start?: Date, end?: Date) {
    return this.http.get<ValueOverTime>({
      url: route("/groups/statistics/purchase-price", { start: YYYY_MM_DD(start), end: YYYY_MM_DD(end) }),
    });
  }

  /**
   * Returns ths general statistics for the group. This mostly just
   * includes the totals for various group properties.
   */
  group() {
    return this.http.get<GroupStatistics>({
      url: route("/groups/statistics"),
    });
  }

  searchIndex(tenant?: string | null) {
    return this.http.get<SearchIndexProgress>({
      url: route("/groups/statistics/search-index"),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
  }

  tags() {
    return this.http.get<TotalsByOrganizer[]>({
      url: route("/groups/statistics/tags"),
    });
  }

  locations() {
    return this.http.get<TotalsByOrganizer[]>({
      url: route("/groups/statistics/locations"),
    });
  }
}
