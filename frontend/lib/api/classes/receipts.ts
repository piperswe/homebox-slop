import { BaseAPI, route } from "../base";
import type {
  PaginationResultReceiptOut,
  ReceiptContains,
  ReceiptOut,
  ReceiptStatus,
  ReceiptUpload,
} from "../types/data-contracts";

function request(tenant: string, url: string, signal?: AbortSignal) {
  return { url, headers: { "X-Tenant": tenant }, signal, cache: "no-store" as const };
}

export class ReceiptsAPI extends BaseAPI {
  upload(tenant: string, file: File, signal?: AbortSignal) {
    const data = new FormData();
    data.append("file", file);
    return this.http.post<FormData, ReceiptUpload>({ ...request(tenant, route("/receipts"), signal), data });
  }

  list(tenant: string, query: { q?: string; page?: number; pageSize?: number } = {}, signal?: AbortSignal) {
    return this.http.get<PaginationResultReceiptOut>(request(tenant, route("/receipts", query), signal));
  }

  status(tenant: string, signal?: AbortSignal) {
    return this.http.get<ReceiptStatus>(request(tenant, route("/receipts/status"), signal));
  }

  contains(tenant: string, sha256: string, signal?: AbortSignal) {
    return this.http.get<ReceiptContains>(request(tenant, route("/receipts/contains", { sha256 }), signal));
  }

  get(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.get<ReceiptOut>(request(tenant, route(`/receipts/${id}`), signal));
  }

  async original(tenant: string, id: string, signal?: AbortSignal) {
    const result = await this.http.get<ReadableStream>(request(tenant, route(`/receipts/${id}/original`), signal));
    return { ...result, data: result.error ? null : await result.response.blob() };
  }

  reparse(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.post<null, void>(request(tenant, route(`/receipts/${id}/reparse`), signal));
  }

  delete(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.delete<void>(request(tenant, route(`/receipts/${id}`), signal));
  }
}
