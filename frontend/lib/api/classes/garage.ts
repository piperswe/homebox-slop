import { BaseAPI, route } from "../base";
import type { QueryValue } from "../base/urls";
import type {
  GarageVehicleDefinitions,
  VehicleDetail,
  VehiclePage,
  VehicleReview,
  VehicleUpdate,
} from "../types/data-contracts";

export class GarageAPI extends BaseAPI {
  list(tenant: string, params: Record<string, QueryValue>, signal?: AbortSignal) {
    return this.http.get<VehiclePage>({ url: route("/garage", params), headers: { "X-Tenant": tenant }, signal });
  }

  definitions(tenant: string, signal?: AbortSignal) {
    return this.http.get<GarageVehicleDefinitions>({
      url: route("/garage/definitions"),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  get(tenant: string, id: string, identifiers = false, signal?: AbortSignal) {
    return this.http.get<VehicleDetail>({
      url: route(`/entities/${id}/vehicle`, identifiers ? { identifiers: true } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  preview(tenant: string, id: string, body: VehicleUpdate, signal?: AbortSignal) {
    return this.http.post<VehicleUpdate, VehicleReview>({
      url: route(`/entities/${id}/vehicle/preview`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  save(tenant: string, id: string, body: VehicleUpdate, signal?: AbortSignal) {
    return this.http.put<VehicleUpdate, VehicleDetail>({
      url: route(`/entities/${id}/vehicle`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }
}
