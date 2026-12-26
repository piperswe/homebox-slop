import { BaseAPI, route } from "../base";
import type { QueryValue } from "../base/urls";
import type {
  GarageVehicleDefinitions,
  MeterList,
  MeterSummary,
  MeterUpdate,
  ReadingCorrectionPage,
  ReadingUpdate,
  ReadingView,
  UsagePage,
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

  meters(tenant: string, id: string, cursor?: string | null, signal?: AbortSignal) {
    return this.http.get<MeterList>({
      url: route(`/entities/${id}/meters`, cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  meterHistory(tenant: string, id: string, meterId: string, cursor?: string | null, signal?: AbortSignal) {
    return this.http.get<UsagePage>({
      url: route(`/entities/${id}/meters/${meterId}`, cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveMeter(tenant: string, id: string, meterId: string | undefined, body: MeterUpdate, signal?: AbortSignal) {
    const headers = { "X-Tenant": tenant };
    if (meterId) {
      return this.http.put<MeterUpdate, MeterSummary>({
        url: route(`/entities/${id}/meters/${meterId}`),
        headers,
        body,
        signal,
      });
    }
    return this.http.post<MeterUpdate, MeterSummary>({
      url: route(`/entities/${id}/meters`),
      headers,
      body,
      signal,
    });
  }

  saveReading(
    tenant: string,
    id: string,
    meterId: string,
    readingId: string | undefined,
    body: ReadingUpdate,
    preview: boolean,
    signal?: AbortSignal
  ) {
    const path = `/entities/${id}/meters/${meterId}/readings` + (readingId ? `/${readingId}` : "");
    const headers = { "X-Tenant": tenant };
    if (readingId && !preview) {
      return this.http.put<ReadingUpdate, ReadingView>({ url: route(path), headers, body, signal });
    }
    const url = route(preview ? `${path}/preview` : path);
    return this.http.post<ReadingUpdate, ReadingView>({ url, headers, body, signal });
  }

  readingCorrections(
    tenant: string,
    id: string,
    meterId: string,
    readingId: string,
    cursor?: string | null,
    signal?: AbortSignal
  ) {
    return this.http.get<ReadingCorrectionPage>({
      url: route(`/entities/${id}/meters/${meterId}/readings/${readingId}/corrections`, cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
}
