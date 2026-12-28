import { BaseAPI, route } from "../base";
import type { ExportOut, ResultsRepoExportOut } from "../types/data-contracts";

/**
 * Re-export so consumers only need to import from this module. The shape is
 * generated from the Go `repo.ExportOut` struct via swagger.
 */
export type CollectionExport = ExportOut;

/**
 * Client for the collection backup/restore endpoints. Always group-scoped:
 * the server checks the authenticated user can access the requested tenant.
 */
export class BackupsAPI extends BaseAPI {
  /** Kick off a new export. Returns the pending job row. */
  startExport(collectionId?: string, signal?: AbortSignal) {
    return this.http.post<null, ExportOut>({
      url: route("/group/exports"),
      headers: collectionId ? { "X-Tenant": collectionId } : undefined,
      signal,
    });
  }

  /** List every export job for the current group, newest first. */
  list(collectionId?: string, signal?: AbortSignal) {
    return this.http.get<ResultsRepoExportOut>({
      url: route("/group/exports"),
      headers: collectionId ? { "X-Tenant": collectionId } : undefined,
      signal,
    });
  }

  /** Fetch a single export job. */
  get(id: string, collectionId?: string, signal?: AbortSignal) {
    return this.http.get<ExportOut>({
      url: route(`/group/exports/${id}`),
      headers: collectionId ? { "X-Tenant": collectionId } : undefined,
      signal,
    });
  }

  /** Delete a job row and its blob artifact. */
  delete(id: string, collectionId?: string, signal?: AbortSignal) {
    return this.http.delete<void>({
      url: route(`/group/exports/${id}`),
      headers: collectionId ? { "X-Tenant": collectionId } : undefined,
      signal,
    });
  }

  /** Returns the URL to download the artifact directly. */
  downloadURL(id: string, tenant?: string) {
    if (tenant) {
      return route(`/group/exports/${id}/download`, { tenant });
    }

    return route(`/group/exports/${id}/download`);
  }

  /**
   * Upload a previously-produced export zip and enqueue an import job. The
   * destination group must be empty; the server returns 409 otherwise.
   */
  importZip(file: File | Blob, confirmedCurrency?: string, collectionId?: string, signal?: AbortSignal) {
    const formData = new FormData();
    formData.append("file", file);
    if (confirmedCurrency) {
      formData.append("confirmedCurrency", confirmedCurrency);
    }
    return this.http.post<FormData, void>({
      url: route("/group/import"),
      headers: collectionId ? { "X-Tenant": collectionId } : undefined,
      data: formData,
      signal,
    });
  }
}
