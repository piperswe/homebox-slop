import { BaseAPI, route } from "../base";
import type {
  AnswerInput,
  EnrichAnswerAll,
  EnrichBatch,
  EnrichQuestion,
  EnrichRun,
  EnrichSecret,
  EnrichSecrets,
  EnrichSettings,
  EnrichTranscriptEvent,
  EnrichUndoReport,
  Estimate,
  ItemStatus,
  PaginationResultEnrichAttempt,
  PaginationResultEnrichBatch,
  PaginationResultEnrichRun,
  SourcesSourceInfo,
  StartInput,
  RevalueInput,
  RevaluePreview,
} from "../types/data-contracts";

type Page = { page?: number; pageSize?: number };
type View = { identifiers?: boolean };
type Questions = View & { state?: string; batch?: string; item?: string; key?: string };

function request(tenant: string, url: string, signal?: AbortSignal) {
  return { url, headers: { "X-Tenant": tenant }, signal, cache: "no-store" as const };
}

export class EnrichAPI extends BaseAPI {
  revaluePreview(tenant: string, signal?: AbortSignal) {
    return this.http.get<RevaluePreview>(request(tenant, route("/enrichment/revalue"), signal));
  }

  revalue(tenant: string, body: RevalueInput, signal?: AbortSignal) {
    return this.http.post<RevalueInput, EnrichBatch>({
      ...request(tenant, route("/enrichment/revalue"), signal),
      body,
    });
  }

  estimate(tenant: string, body: StartInput, signal?: AbortSignal) {
    return this.http.post<StartInput, Estimate>({ ...request(tenant, route("/enrichment/estimate"), signal), body });
  }

  start(tenant: string, body: StartInput, view: View = {}, signal?: AbortSignal) {
    return this.http.post<StartInput, EnrichBatch>({
      ...request(tenant, route("/enrichment/batches", view), signal),
      body,
    });
  }

  batches(tenant: string, page: Page = {}, signal?: AbortSignal) {
    return this.http.get<PaginationResultEnrichBatch>(request(tenant, route("/enrichment/batches", page), signal));
  }

  batch(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.get<EnrichBatch>(request(tenant, route(`/enrichment/batches/${id}`), signal));
  }

  runs(tenant: string, id: string, query: Page & View = {}, signal?: AbortSignal) {
    return this.http.get<PaginationResultEnrichRun>(
      request(tenant, route(`/enrichment/batches/${id}/runs`, query), signal)
    );
  }

  run(tenant: string, id: string, view: View = {}, signal?: AbortSignal) {
    return this.http.get<EnrichRun>(request(tenant, route(`/enrichment/runs/${id}`, view), signal));
  }

  attempts(tenant: string, id: string, page: Page = {}, signal?: AbortSignal) {
    return this.http.get<PaginationResultEnrichAttempt>(
      request(tenant, route(`/enrichment/runs/${id}/attempts`, page), signal)
    );
  }

  transcript(tenant: string, id: string, view: View = {}, signal?: AbortSignal) {
    return this.http.get<EnrichTranscriptEvent[]>(
      request(tenant, route(`/enrichment/attempts/${id}/transcript`, view), signal)
    );
  }

  pause(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.post<void, void>(request(tenant, route(`/enrichment/batches/${id}/pause`), signal));
  }

  resume(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.post<void, void>(request(tenant, route(`/enrichment/batches/${id}/resume`), signal));
  }

  cancel(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.post<void, void>(request(tenant, route(`/enrichment/batches/${id}/cancel`), signal));
  }

  undo(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.post<void, EnrichUndoReport>(request(tenant, route(`/enrichment/runs/${id}/undo`), signal));
  }

  questions(tenant: string, query: Questions = {}, signal?: AbortSignal) {
    return this.http.get<EnrichQuestion[]>(request(tenant, route("/enrichment/questions", query), signal));
  }

  answer(tenant: string, id: string, body: AnswerInput, view: View = {}, signal?: AbortSignal) {
    return this.http.post<AnswerInput, EnrichQuestion>({
      ...request(tenant, route(`/enrichment/questions/${id}/answer`, view), signal),
      body,
    });
  }

  answerAll(tenant: string, id: string, body: EnrichAnswerAll, signal?: AbortSignal) {
    return this.http.post<EnrichAnswerAll, number>({
      ...request(tenant, route(`/enrichment/batches/${id}/answer-all`), signal),
      body,
    });
  }

  itemStatus(tenant: string, id: string, view: View = {}, signal?: AbortSignal) {
    return this.http.get<ItemStatus>(request(tenant, route(`/entities/${id}/enrichment`, view), signal));
  }

  itemRuns(tenant: string, id: string, query: Page & View = {}, signal?: AbortSignal) {
    return this.http.get<PaginationResultEnrichRun>(
      request(tenant, route(`/entities/${id}/enrichment/runs`, query), signal)
    );
  }

  sources(tenant: string, signal?: AbortSignal) {
    return this.http.get<SourcesSourceInfo[]>(request(tenant, route("/enrichment/sources"), signal));
  }

  setSecret(tenant: string, name: string, value: string, signal?: AbortSignal) {
    return this.http.put<EnrichSecret, void>({
      ...request(tenant, route(`/enrichment/secrets/${encodeURIComponent(name)}`), signal),
      body: { value },
    });
  }

  deleteSecret(tenant: string, name: string, signal?: AbortSignal) {
    return this.http.delete<void>(request(tenant, route(`/enrichment/secrets/${encodeURIComponent(name)}`), signal));
  }

  setSecrets(tenant: string, name: string, values: Record<string, string>, signal?: AbortSignal) {
    return this.http.put<EnrichSecrets, void>({
      ...request(tenant, route(`/enrichment/sources/${encodeURIComponent(name)}/secrets`), signal),
      body: { values },
    });
  }

  deleteSecrets(tenant: string, name: string, signal?: AbortSignal) {
    return this.http.delete<void>(
      request(tenant, route(`/enrichment/sources/${encodeURIComponent(name)}/secrets`), signal)
    );
  }

  clearCache(tenant: string, signal?: AbortSignal) {
    return this.http.delete<number>(request(tenant, route("/enrichment/cache"), signal));
  }

  settings(tenant: string, signal?: AbortSignal) {
    return this.http.get<EnrichSettings>(request(tenant, route("/enrichment/settings"), signal));
  }

  /** Sends back the version that was read; a 409 means someone saved in between. */
  saveSettings(tenant: string, body: EnrichSettings, signal?: AbortSignal) {
    return this.http.put<EnrichSettings, EnrichSettings>({
      ...request(tenant, route("/enrichment/settings"), signal),
      body,
    });
  }
}
