import { BaseAPI, route } from "../base";
import type {
  MaintenanceCompletion,
  MaintenanceEntry,
  MaintenanceEntryUpdate,
  MaintenanceEntryWithDetails,
  MaintenanceFilterStatus,
} from "../types/data-contracts";

export interface MaintenanceFilters {
  status?: MaintenanceFilterStatus;
  localDate?: string;
  operation?: string;
  providerId?: string;
  dateFrom?: string;
  dateTo?: string;
  mileageMin?: string;
  mileageMax?: string;
}

export class MaintenanceAPI extends BaseAPI {
  getAll(filters: MaintenanceFilters, tenant?: string, signal?: AbortSignal) {
    return this.http.get<MaintenanceEntryWithDetails[]>({
      url: route("/maintenance", maintenanceQuery(filters)),
      signal,
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
  }

  delete(id: string, tenant?: string) {
    return this.http.delete<void>({
      url: route("/maintenance/" + id),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
    });
  }

  complete(id: string, body: MaintenanceCompletion, tenant?: string, timeZone?: string) {
    return this.http.post<MaintenanceCompletion, MaintenanceCompletion>({
      url: route(`/maintenance/${id}/complete`, timeZone ? { timeZone } : {}),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
      body,
    });
  }

  update(id: string, data: MaintenanceEntryUpdate, tenant?: string, signal?: AbortSignal) {
    return this.http.put<MaintenanceEntryUpdate, MaintenanceEntry>({
      url: route("/maintenance/" + id),
      headers: tenant ? { "X-Tenant": tenant } : undefined,
      body: data,
      signal,
    });
  }
}

export function maintenanceQuery(filters: MaintenanceFilters): Record<string, string> {
  return Object.fromEntries(Object.entries(filters).filter(([, value]) => value !== undefined && value !== ""));
}
