import { BaseAPI, route } from "../base";
import type {
  AiAdministration,
  AiSetup,
  AiUsage,
  AiJobProgress,
  AiJobCommand,
  AiApproval,
  AiCatalog,
  AiImpact,
  AiEvidence,
  AIDraft,
  AIVersion,
  AICredential,
  AIProbe,
  AIRefresh,
  AIQueued,
  AIOverride,
  AIPlan,
} from "../types/data-contracts";
import type { QueryValue } from "../base/urls";

export class AISettingsAPI extends BaseAPI {
  private read<T>(suffix: string, tenant: string, signal: AbortSignal, params: Record<string, QueryValue> = {}) {
    return this.http.get<T>({
      url: route("/groups/ai" + suffix, params),
      headers: { "X-Tenant": tenant },
      signal,
      cache: "no-store",
    });
  }
  private write<I, O>(suffix: string, body: I, tenant: string, signal: AbortSignal, put = false) {
    const req = {
      url: route("/groups/ai" + suffix),
      body,
      headers: { "X-Tenant": tenant },
      signal,
    };
    return put ? this.http.put<I, O>(req) : this.http.post<I, O>(req);
  }
  forGroup(tenant: string, signal: AbortSignal) {
    const connection = (id: string) => "/connections/" + encodeURIComponent(id);
    const profile = (id: string) => "/profiles/" + encodeURIComponent(id);
    return {
      state: () => this.read<AiAdministration>("", tenant, signal),
      setup: () => this.read<AiSetup>("/providers", tenant, signal),
      usage: (from?: string, to?: string, principal?: string) =>
        this.read<AiUsage[]>("/usage", tenant, signal, { from, to, principal }),
      job: () => this.read<AiJobProgress>("/index/jobs", tenant, signal),
      command: (body: AiJobCommand) => this.write<AiJobCommand, AIVersion>("/index/jobs", body, tenant, signal),
      save: (body: AIDraft) => this.write<AIDraft, AIVersion>("/draft", body, tenant, signal, true),
      secret: (id: string, body: AICredential) =>
        this.write<AICredential, AIVersion>(connection(id) + "/credentials", body, tenant, signal),
      disable: (id: string, body: AIVersion) =>
        this.write<AIVersion, AIVersion>(connection(id) + "/disable", body, tenant, signal),
      models: (id: string, key: number, draft: boolean, offset = 0) =>
        this.read<AiCatalog>(connection(id) + "/models", tenant, signal, {
          key,
          draft,
          offset,
          limit: 200,
        }),
      refresh: (id: string, body: AIRefresh) =>
        this.write<AIRefresh, AIQueued>(connection(id) + "/models", body, tenant, signal),
      override: (id: string, body: AIOverride) =>
        this.write<AIOverride, AIVersion>(profile(id) + "/overrides", body, tenant, signal, true),
      probe: (id: string, body: AIProbe) =>
        this.write<AIProbe, AiEvidence>(profile(id) + "/probe", body, tenant, signal),
      compare: (body: AIProbe) => this.write<AIProbe, AiEvidence[]>("/compare", body, tenant, signal),
      plan: (body: AIPlan) => this.write<AIPlan, AiImpact>("/plan", body, tenant, signal),
      apply: (body: AiApproval, rollback: boolean) =>
        this.write<AiApproval, AIVersion>(rollback ? "/rollback" : "/apply", body, tenant, signal),
    };
  }
}
