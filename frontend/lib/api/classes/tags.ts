import { BaseAPI, route } from "../base";
import type { TagCreate, TagOut, TagUpdate } from "../types/data-contracts";

export class TagsApi extends BaseAPI {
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
