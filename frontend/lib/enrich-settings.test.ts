import { describe, it, expect, vi } from "vitest";
import { settingsEditor } from "./enrich-settings";
import type { EnrichSettings } from "./api/types/data-contracts";
import en from "../locales/en.json";

async function fixture() {
  const data: EnrichSettings = {
    version: 7,
    parallelism: 2,
    perItemMicros: 500000,
    perBatchMicros: 10000000,
    dailyMicros: 10000000,
    monthlyMicros: 100000000,
    disabledStages: [],
    conventions: "",
    retiredFields: [],
    searchBackend: "exa",
    sources: {},
    secretsSet: [],
    maxFileBytes: 200,
    maxItemBytes: 500,
    approvedArchives: [],
    trustedDomains: [],
    revaluationDays: 365,
    warrantyLeadDays: 30,
  };
  const api = {
    settings: vi.fn().mockImplementation(() => ({ data: structuredClone(data) })),
    sources: vi.fn().mockResolvedValue({ data: [] }),
    saveSettings: vi.fn().mockImplementation((_: string, draft: EnrichSettings) => {
      Object.assign(data, draft, { version: draft.version + 1 });
      return { data: { ...data } };
    }),
    setSecrets: vi.fn().mockResolvedValue({ status: 204 }),
    deleteSecrets: vi.fn().mockResolvedValue({ status: 204 }),
    setSecret: vi.fn().mockResolvedValue({ status: 204 }),
    clearCache: vi.fn().mockResolvedValue({ data: 0 }),
    deleteSecret: vi.fn().mockResolvedValue({ status: 204 }),
  };
  const controller = new AbortController();
  const forbidden = vi.fn();
  const editor = settingsEditor(api, "tenant", controller.signal, forbidden);
  await editor.load();
  return { ...editor, api, data, controller, forbidden };
}

describe("enrichment settings", () => {
  it("saves with the version read and reloads the saved document", async () => {
    const { state, save, load, api } = await fixture();
    state.draft!.parallelism = 3;
    await save();
    expect(api.saveSettings).toHaveBeenCalledWith(
      "tenant",
      expect.objectContaining({ version: 7, perItemMicros: 500000 }),
      expect.any(AbortSignal)
    );
    expect(state.saved).toBe(true);
    await load();
    expect(state.draft).toMatchObject({ parallelism: 3, version: 8 });
  });
  it("retains edits on conflict until the owner reloads", async () => {
    const { state, api, data, save, load } = await fixture();
    state.draft!.conventions = "local";
    data.conventions = "remote";
    api.saveSettings.mockResolvedValueOnce({ error: true, status: 409 });
    await save();
    expect(state.conflict).toBe(true);
    expect(state.draft?.conventions).toBe("local");
    await load();
    expect(state.conflict).toBe(false);
    expect(state.draft?.conventions).toBe("remote");
  });
  it("clears the rendered input on set, replace and remove and retains only status", async () => {
    const { state, secret, api } = await fixture();
    for (const value of ["private-key-one", "private-key-two"]) {
      const input = { value } as HTMLInputElement;
      await secret("exa", input);
      expect(input.value).toBe("");
      expect(api.setSecret).toHaveBeenLastCalledWith("tenant", "exa", value, expect.any(AbortSignal));
      expect(state.draft?.secretsSet).toEqual(["exa"]);
      expect(JSON.stringify(state)).not.toContain(value);
    }
    await secret("exa");
    expect(api.deleteSecret).toHaveBeenCalledWith("tenant", "exa", expect.any(AbortSignal));
    expect(state.draft?.secretsSet).toEqual([]);
  });
  it("explains the missing server seal key at the credential", async () => {
    const { state, secret, api } = await fixture();
    api.setSecret.mockResolvedValueOnce({ error: true, status: 422, data: { code: "seal_key" } });
    await secret("browser_run", { value: "sensitive" } as HTMLInputElement);
    expect(state).toMatchObject({ field: "browser_run", reason: "seal_key" });
    expect(en.enrich_settings.seal_key).toContain("seal key");
    expect(JSON.stringify(state)).not.toContain("sensitive");
  });
  it.each([
    ['source "exa" is enabled without its key', "exa", "missing_key"],
    ["parallelism must be between 1 and 8", "parallelism", "invalid_parallelism"],
    ["an approved archive must be a lower-case host name", "approvedArchives", "invalid_approvedArchives"],
    ["trusted domain must be a lower-case host name", "trustedDomains", "invalid_trustedDomains"],
    ["at most 100 retired fields", "retiredFields", "invalid_retiredFields"],
  ])("places %s beside its field", async (error, field, reason) => {
    const { state, api, save } = await fixture();
    api.saveSettings.mockResolvedValueOnce({
      error: true,
      status: 422,
      data: { error: "invalid enrichment settings: " + error },
    });
    await save();
    expect(state).toMatchObject({ field, reason });
  });
  it("enables appropriate stages and preserves existing restrictions", async () => {
    const { state, toggle } = await fixture();
    toggle("nhtsa", true);
    toggle("kagi", true);
    expect(state.draft?.searchBackend).toBe("kagi");
    expect(state.draft?.sources.nhtsa?.stages).toEqual(["identify"]);
    expect(state.draft?.sources.kagi?.stages).toEqual([
      "identify",
      "record",
      "documents",
      "drivers",
      "warranty",
      "value",
      "garage",
    ]);
    state.draft!.sources.kagi!.stages = ["record"];
    toggle("kagi", false);
    toggle("kagi", true);
    expect(state.draft?.sources.kagi?.stages).toEqual(["record"]);
  });
  it.each([
    ...["exa", "kagi", "fetch", "browser_run"].map(name => ({
      name,
      expected: [
        "identify",
        "record",
        "documents",
        "drivers",
        "warranty",
        "value",
        ...(["fetch", "browser_run"].includes(name) ? ["cable"] : []),
        "garage",
      ],
    })),
    { name: "download", expected: ["documents", "drivers", "warranty", "garage"] },
    { name: "nhtsa_recalls", expected: ["garage"] },
    { name: "wayback", expected: ["documents", "drivers"] },
    ...["ebay", "pricecharting", "discogs_market"].map(name => ({ name, expected: ["value"] })),
    ...["icecat", "nhtsa", "upcitemdb", "barcodespider", "openfacts", "discogs"].map(name => ({
      name,
      expected: ["identify"],
    })),
  ])("enables every supported stage for $name", async ({ name, expected }) => {
    const { state, toggle } = await fixture();
    toggle(name, true);
    expect(state.draft!.sources[name]!.stages).toEqual(expected);
  });
  it("keeps existing page permissions until the owner changes them", async () => {
    const { data, load, state, setStage, save } = await fixture();
    data.sources.fetch = { enabled: true, options: {}, stages: ["identify", "record"] };
    await load();
    expect(state.draft!.sources.fetch!.stages).toEqual(["identify", "record"]);
    setStage("fetch", "documents", true);
    setStage("fetch", "record", false);
    await save();
    expect(data.sources.fetch!.stages).toEqual(["identify", "documents"]);
  });
  it("trims trusted sites and ignores blank lines", async () => {
    const { state, save, data } = await fixture();
    state.draft!.trustedDomains = [" example.com ", "", "files.example.org"];
    await save();
    expect(data.trustedDomains).toEqual(["example.com", "files.example.org"]);
  });
  it.each([
    "https://example.com",
    "example.com/path",
    "example.com:80",
    "EXAMPLE.com",
    "127.0.0.1",
    "a..com",
    "*.example.com",
    "-bad.com",
    "a".repeat(64) + ".com",
  ])("rejects %s as a trusted site", async site => {
    const { state, save, api } = await fixture();
    state.draft!.trustedDomains = [site];
    await save();
    expect(api.saveSettings).not.toHaveBeenCalled();
    expect(state).toMatchObject({ field: "trustedDomains", reason: "invalid_trustedDomains" });
  });
  it("accepts up to 50 trusted sites", async () => {
    const { state, save, api } = await fixture();
    state.draft!.trustedDomains = Array.from({ length: 50 }, (_, i) => i + ".example.org");
    await save();
    state.draft!.trustedDomains.push("extra.example.org");
    await save();
    expect(api.saveSettings).toHaveBeenCalledTimes(1);
    expect(state.field).toBe("trustedDomains");
  });
  it.each([0, 3])("reports %i removed cache entries without saving edits", async count => {
    const { state, clearCache, api, controller, dirty } = await fixture();
    state.draft!.conventions = "pending";
    api.clearCache.mockResolvedValueOnce({ data: count });
    await clearCache();
    expect(api.clearCache).toHaveBeenCalledWith("tenant", controller.signal);
    expect(state.removed).toBe(count);
    expect(dirty.value).toBe(true);
    expect(api.saveSettings).not.toHaveBeenCalled();
  });
  it("clears stale counts on failure and leaves on lost ownership", async () => {
    const { state, clearCache, api, forbidden } = await fixture();
    await clearCache();
    api.clearCache.mockResolvedValueOnce({ error: true, status: 500 });
    await clearCache();
    expect(state).toMatchObject({ field: "cache", reason: "failed", removed: undefined });
    api.clearCache.mockResolvedValueOnce({ error: true, status: 403 });
    await clearCache();
    expect(forbidden).toHaveBeenCalledOnce();
  });
});

it.each([0, 60])("persists the warranty lead of %i days", async days => {
  const { state, save, load } = await fixture();
  state.draft!.warrantyLeadDays = days;
  await save();
  await load();
  expect(state.draft!.warrantyLeadDays).toBe(days);
});

it("saves and removes both keys together without putting them in the draft", async () => {
  const { state, secret, api } = await fixture();
  state.catalog.push({
    name: "ebay",
    credentials: ["ebay_client_id", "ebay_client_secret"],
    needsSecret: true,
    pricing: "",
    priceMicros: 0,
    perSecond: 0,
    receives: [],
  });
  const inputs = [{ value: "first-private" }, { value: "" }] as HTMLInputElement[];
  await secret("ebay", inputs);
  expect(state.reason).toBe("key_pair");
  expect(api.setSecrets).not.toHaveBeenCalled();
  expect(inputs[0]!.value).toBe("");
  inputs[0]!.value = "first-private";
  inputs[1]!.value = "second-private";
  await secret("ebay", inputs);
  expect(api.setSecrets).toHaveBeenCalledWith(
    "tenant",
    "ebay",
    { ebay_client_id: "first-private", ebay_client_secret: "second-private" },
    expect.any(AbortSignal)
  );
  expect(state.draft?.secretsSet).toEqual(["ebay_client_id", "ebay_client_secret"]);
  expect(JSON.stringify(state)).not.toContain("-private");
  await secret("ebay");
  expect(api.deleteSecrets).toHaveBeenCalled();
  expect(state.draft?.secretsSet).toEqual([]);
});
