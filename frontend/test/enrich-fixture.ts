import type { APIRequestContext } from "@playwright/test";
import type { AiImpact } from "../lib/api/types/data-contracts";

// Use page.request so the fresh login cookies also authenticate the browser.
export async function configureEnrichment(
  api: APIRequestContext,
  { files = false, value = false, receipts = false, profiles = false } = {}
) {
  const endpoint = process.env.E2E_ENRICH_URL;
  if (!process.env.E2E_ENRICH || !endpoint) throw Error("Run task test:e2e:enrich");
  const headers: Record<string, string> = { Origin: process.env.E2E_BASE_URL! };
  async function send(path: string, method = "GET", data?: object) {
    const response = await api.fetch("/api/v1/" + path, { method, data, headers });
    if (!response.ok()) throw Error(path + " " + response.status() + " " + (await response.text()));
    return response.status() === 204 ? undefined : response.json();
  }
  const session = await send("users/login", "POST", {
    username: "owner@example.com",
    password: process.env.E2E_ENRICH_PASSWORD,
  });
  headers.Authorization = session.token;
  headers["X-Tenant"] = (await send("users/self")).item.defaultGroupId;
  const { state } = await send("groups/ai");
  const { version } = await send("groups/ai/draft", "PUT", {
    version: state.version,
    draft: {
      connections: [
        {
          id: "local",
          name: "Scripted provider",
          provider: "openai",
          endpoint,
          enabled: true,
          local: true,
          source: "keyless",
          timeout: 120,
          attempts: 1,
          concurrency: 4,
          prices: {
            ...(receipts
              ? { reader: { request: 1000, inputPerMillion: 1000, outputPerMillion: 2000, imageTokens: 2048 } }
              : {}),
            fixture: { request: 1000, inputPerMillion: 1000, outputPerMillion: 2000, imageTokens: 2048 },
          },
        },
      ],
      profiles: [
        {
          id: "test",
          name: "Test model",
          connection: "local",
          model: "fixture",
          operation: "chat/completions",
          outputMode: "json_schema",
          outputLimit: 4096,
        },
        ...(receipts
          ? [
              {
                id: "reader",
                name: "Receipt reader",
                connection: "local",
                model: "reader",
                operation: "chat/completions",
                outputMode: "json_schema",
                outputLimit: 4096,
                vision: true,
              },
            ]
          : []),
      ],
      assignments: {
        ...(profiles
          ? {
              "enrich.garage": {
                mode: "assigned",
                profile: "test",
                data: ["name", "manufacturer", "modelNumber", "profile"],
              },
              "enrich.cable": {
                mode: "assigned",
                profile: "test",
                data: ["name", "manufacturer", "modelNumber", "profile"],
              },
            }
          : {}),
        ...(receipts
          ? {
              receipts: { mode: "assigned", profile: "reader", data: ["receipts", "documents"] },
              "enrich.purchase": {
                mode: "assigned",
                profile: "test",
                data: [
                  "name",
                  "manufacturer",
                  "modelNumber",
                  "receipts",
                  "purchaseDate",
                  "purchaseSeller",
                  "purchasePrice",
                ],
              },
            }
          : {}),
        enrich: {
          mode: "assigned",
          profile: "test",
          data: ["name", "description", "manufacturer", "modelNumber", "tags"],
        },
      },
    },
  });
  await send("groups/ai/profiles/test/probe", "POST", { version, feature: "enrich", consent: true });
  if (receipts) await send("groups/ai/profiles/reader/probe", "POST", { version, feature: "receipts", consent: true });
  const plan: AiImpact = await send("groups/ai/plan", "POST", { version });
  await send("groups/ai/apply", "POST", {
    version,
    digest: plan.digest,
    approve: (plan.flows ?? []).filter(f => f.changed).map(f => f.digest),
  });
  const settings = await send("enrichment/settings");
  await send("enrichment/settings", "PUT", {
    ...settings,
    // The provider consumes the two Documents turns once per server. Reserve them for the files spec.
    disabledStages: [...(files ? [] : ["documents", "drivers"]), ...(receipts ? [] : ["purchase", "warranty"])],
    searchBackend: value ? "testsearch" : "exa",
    sources: profiles
      ? {
          fetch: { enabled: true, stages: ["cable"], options: {} },
          nhtsa_recalls: { enabled: true, stages: ["garage"], options: {} },
        }
      : value
        ? { testsearch: { enabled: true, stages: ["value"], options: {} } }
        : {},
    perItemMicros: 500000,
    perBatchMicros: 10000000,
    dailyMicros: 10000000,
    monthlyMicros: 100000000,
  });
  return session as { token: string; attachmentToken: string };
}
