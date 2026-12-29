import { BaseAPI, route } from "../base";
import type { ConfigCaptureModel, TagCreate, TagOut, TagUpdate } from "../types/data-contracts";

export class TagsApi extends BaseAPI {
  suggestionModel(signal: AbortSignal) {
    return this.http.get<ConfigCaptureModel>({ url: route("/tags/suggestions"), signal });
  }

  suggest(data: FormData, tenant: string, signal: AbortSignal) {
    return this.http.post<FormData, string[]>({
      url: route("/tags/suggestions"),
      data,
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  getAll(live = false, signal?: AbortSignal) {
    return this.http.get<TagOut[]>({ url: route("/tags", live ? { live: 1 } : {}), signal });
  }

  create(body: TagCreate, signal?: AbortSignal) {
    return this.http.post<TagCreate, TagOut>({ url: route("/tags"), body, signal });
  }

  get(id: string) {
    return this.http.get<TagOut>({ url: route(`/tags/${id}`) });
  }

  delete(id: string) {
    return this.http.delete<void>({ url: route(`/tags/${id}`) });
  }

  update(id: string, body: Omit<TagUpdate, "id">) {
    return this.http.put<Omit<TagUpdate, "id">, TagOut>({
      url: route(`/tags/${id}`),
      body,
    });
  }
}
