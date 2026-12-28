import { BaseAPI, route } from "../base";
import type { EntitySummary } from "../types/data-contracts";
import type { PaginationResult } from "../types/non-generated";

export class AssetsApi extends BaseAPI {
  async get(id: string, page?: number, pageSize?: number, options?: { live?: 1; signal?: AbortSignal }) {
    return await this.http.get<PaginationResult<EntitySummary>>({
      signal: options?.signal,
      url: route(`/assets/${id}`, {
        ...(page === undefined ? {} : { page }),
        ...(pageSize === undefined ? {} : { pageSize }),
        ...(options?.live ? { live: options.live } : {}),
      }),
    });
  }
}
