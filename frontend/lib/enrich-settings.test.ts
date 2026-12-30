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
    setSecret: vi.fn().mockResolvedValue({ status: 204 }),
    deleteSecret: vi.fn().mockResolvedValue({ status: 204 }),
  };
  const controller = new AbortController();
  const editor = settingsEditor(api, "tenant", controller.signal, vi.fn());
  await editor.load();
  return { ...editor, api, data, controller };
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
    expect(state.draft?.sources.kagi?.stages).toEqual(["identify", "record"]);
    state.draft!.sources.kagi!.stages = ["record"];
    toggle("kagi", false);
    toggle("kagi", true);
    expect(state.draft?.sources.kagi?.stages).toEqual(["record"]);
  });
});
