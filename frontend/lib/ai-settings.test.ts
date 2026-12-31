import { beforeAll, describe, expect, test, vi } from "vitest";
import en from "../locales/en.json";
import {
  describeBlocker,
  describeChange,
  describeOutcome,
  describeHistory,
  describeProblem,
  draftState,
  evidenceFeature,
  factKind,
  formatMicros,
  fromMicros,
  locate,
  toMicros,
} from "./ai-settings";
import type { AiAudit, AiChange, AiSettings } from "./api/types/data-contracts";

beforeAll(() => {
  vi.stubGlobal("useNuxtApp", () => ({ $i18nGlobal: { locale: { value: "en" } } }));
  vi.stubGlobal("useViewPreferences", () => ({ value: {} }));
  return () => vi.unstubAllGlobals();
});

// A small stand-in for vue-i18n that reads the real English messages.
function lookup(key: string): unknown {
  return key.split(".").reduce<unknown>((cur, part) => (cur as Record<string, unknown> | undefined)?.[part], en);
}
const te = (key: string) => typeof lookup(key) === "string";
const t = (key: string, named: Record<string, unknown> = {}) => {
  const text = lookup(key);
  if (typeof text !== "string") return key;
  return text.replace(/\{(\w+)\}/g, (_, name: string) => String(named[name] ?? ""));
};

const draft = {
  connections: [{ id: "c1", name: "Main" }],
  profiles: [{ id: "p1", name: "Reader", connection: "c1" }],
  assignments: {},
} as unknown as AiSettings;

describe("describeProblem", () => {
  test("names the connection, the tab, the card and the control", () => {
    const got = describeProblem(
      403,
      {
        error: "x",
        code: "connection.timeout",
        field: "connections[0].timeout",
        params: { min: "1", max: "60" },
      },
      draft,
      t,
      te
    );
    expect(got).toEqual({
      section: "connections",
      anchor: "ai-connection-c1",
      field: "timeout",
      message: "Main: Timeout must be between 1 and 60 seconds.",
    });
  });
  test("labels the option of a profile range", () => {
    const got = describeProblem(
      422,
      {
        code: "profile.range",
        field: "profiles[0].daily",
        params: { option: "daily", min: "0", max: "1000" },
      },
      draft,
      t,
      te
    );
    expect(got.message).toBe("Reader: Daily request limit must be between 0 and 1000.");
    expect(got.anchor).toBe("ai-profile-p1");
  });
  test("places assignment, limit and usage problems", () => {
    expect(locate("assignments.enrich.identify.profile", draft, t)).toMatchObject({
      anchor: "ai-assignment-enrich.identify",
      name: en.ai.features.enrich_identify,
      field: "profile",
    });
    expect(locate("assignments.enrich.profile", draft, t)).toMatchObject({
      anchor: "ai-assignment-enrich",
      field: "profile",
    });
    expect(locate("assignments.tags.profile", draft, t)).toMatchObject({
      section: "assignments",
      anchor: "ai-assignment-tags",
      field: "profile",
      name: "Tag suggestions",
    });
    expect(locate("warningMicros", draft, t)).toEqual({
      section: "usage",
      anchor: "ai-budget",
      field: "warningMicros",
    });
    expect(locate("from", draft, t).anchor).toBe("ai-usage");
    expect(locate("", draft, t)).toEqual({});
  });
  test("an unknown code falls back to the server's sentence", () => {
    expect(describeProblem(422, { error: "Server sentence.", code: "future.code" }, draft, t, te).message).toBe(
      "Server sentence."
    );
  });
  test("without a code, only 409 means somebody else saved", () => {
    expect(describeProblem(409, { error: "x" }, draft, t, te).message).toBe(en.ai.conflict);
    expect(describeProblem(409, { code: "connection.in_use", error: "x" }, draft, t, te).message).toBe(
      en.ai.problems.connection_in_use
    );
    expect(describeProblem(503, {}, draft, t, te).message).toContain("503");
    expect(describeProblem(0, null, draft, t, te).message).toBe(en.ai.failed);
  });
  test("every code the server can send has a message", () => {
    // Kept in step with backend/internal/ai/problem.go.
    const codes = [
      "settings.too_many",
      "limits.negative",
      "limits.warning_above_cap",
      "connection.id",
      "connection.name",
      "connection.timeout",
      "connection.attempts",
      "connection.concurrency",
      "connection.models",
      "connection.provider",
      "connection.endpoint",
      "connection.endpoint.scheme",
      "connection.endpoint.http",
      "connection.endpoint.slash",
      "connection.endpoint.query",
      "connection.endpoint.user",
      "connection.endpoint.host",
      "connection.endpoint.private",
      "connection.endpoint.public",
      "connection.account",
      "connection.source",
      "connection.local_unavailable",
      "connection.price",
      "connection.destination_locked",
      "connection.in_use",
      "profile.id",
      "profile.name",
      "profile.connection",
      "profile.model",
      "profile.model_not_allowed",
      "profile.model_unsupported",
      "profile.connection_disabled",
      "profile.operation",
      "profile.range",
      "profile.too_long",
      "profile.joint",
      "profile.reasoning",
      "profile.output_mode",
      "profile.unknown_option",
      "assignment.unknown_feature",
      "assignment.mode",
      "assignment.disabled_data",
      "assignment.profile",
      "assignment.alternatives",
      "assignment.duplicate_model",
      "assignment.operation",
      "assignment.provider",
      "assignment.data",
      "override.reason",
      "override.value",
      "credential.format",
      "usage.date",
      "usage.range",
      "usage.span",
      "usage.member",
      "compare.count",
      "test.consent",
      "test.timeout",
      "test.compare_too_long",
      "test.too_long",
    ];
    for (const code of codes) expect(te("ai.problems." + code.replaceAll(".", "_")), code).toBe(true);
  });
});

describe("describeBlocker", () => {
  test("uses names, never IDs, and points at the tab that fixes it", () => {
    const probe = describeBlocker("tags/p1/probe", draft, t, te);
    expect(probe.message).toContain("Tag suggestions");
    expect(probe.message).toContain("“Reader”");
    expect(probe.message).not.toContain("p1");
    expect(probe).toMatchObject({ section: "profiles", anchor: "ai-test" });
    expect(describeBlocker("invoice/p1/key", draft, t, te)).toMatchObject({
      section: "connections",
      anchor: "ai-connection-c1",
    });
    expect(describeBlocker("invoice/p1/key", draft, t, te).message).toContain("“Main”");
    expect(describeBlocker("search/p1/data", draft, t, te)).toMatchObject({
      section: "assignments",
      anchor: "ai-assignment-search",
    });
    expect(describeBlocker("search/driver", draft, t, te).message).toContain("Text search");
    expect(describeBlocker("pending_build", draft, t, te).section).toBe("jobs");
    expect(describeBlocker("regions/crops", draft, t, te).message).toBe(en.ai.blockers.regions_crops);
    expect(describeBlocker("index/headroom", draft, t, te).message).toBe(en.ai.blockers.index_headroom);
    expect(describeBlocker("tags/gone/timeout", draft, t, te).message).toContain("a profile");
    expect(describeBlocker("???", draft, t, te).message).toBe(en.ai.blockers.unknown);
  });
});

describe("describeChange", () => {
  const change = (c: Partial<AiChange>) => ({ id: "", name: "", fields: [], ...c }) as AiChange;
  test("words each kind", () => {
    expect(describeChange(change({ section: "connection", kind: "added", name: "Main" }), t, te)).toBe(
      "New connection: Main"
    );
    expect(
      describeChange(
        change({ section: "connection", kind: "changed", name: "Main", fields: ["credentialVersion", "prices"] }),
        t,
        te
      )
    ).toBe("Connection Main: changed API key, prices");
    expect(describeChange(change({ section: "assignment", kind: "removed", name: "tags" }), t, te)).toBe(
      "Tag suggestions: turned off"
    );
    expect(describeChange(change({ section: "limits", kind: "changed", fields: ["monthlyMicros"] }), t, te)).toBe(
      "Spending: changed monthly spending limit"
    );
    expect(
      describeChange(change({ section: "profile", kind: "changed", name: "Reader", fields: ["batchSize"] }), t, te)
    ).toBe("Profile Reader: changed Batch size");
  });
});

describe("money", () => {
  test("dollars convert to millionths exactly", () => {
    expect(toMicros("1")).toBe(1_000_000);
    expect(toMicros("0.000001")).toBe(1);
    expect(toMicros("12.5")).toBe(12_500_000);
    expect(toMicros("0.1")).toBe(100_000);
    expect(toMicros(".25")).toBe(250_000);
    expect(toMicros("3,5")).toBe(3_500_000);
    expect(toMicros("0")).toBe(0);
    expect(toMicros("999999999.999999")).toBe(999_999_999_999_999);
  });
  test("blank and malformed amounts are not numbers", () => {
    for (const text of ["", " ", ".", "abc", "-1", "1.0000001", "1e3", "$5"])
      expect(toMicros(text), text).toBeUndefined();
  });
  test("millionths show as plain dollars and round-trip", () => {
    expect(fromMicros(undefined)).toBe("");
    expect(fromMicros(0)).toBe("0");
    expect(fromMicros(1_000_000)).toBe("1");
    expect(fromMicros(12_500_000)).toBe("12.50");
    expect(fromMicros(1)).toBe("0.000001");
    expect(fromMicros(150)).toBe("0.00015");
    for (const n of [0, 1, 150, 999_999, 1_000_000, 12_345_678]) expect(toMicros(fromMicros(n))).toBe(n);
  });
});

test("millionths show as money, with cents and no more zeros than that", () => {
  expect(formatMicros(0)).toBe("$0.00");
  expect(formatMicros(12_500_000)).toBe("$12.50");
  expect(formatMicros(1_234_000_001)).toBe("$1,234.000001");
  expect(formatMicros(150)).toBe("$0.00015");
});

describe("draftState", () => {
  test("unsaved edits win, then the pending build, then what is unpublished", () => {
    expect(draftState({ dirty: true, version: 3, pending: 3, unpublished: 2 })).toBe("unsaved");
    expect(draftState({ dirty: false, version: 0, pending: 0, unpublished: 0 })).toBe("empty");
    expect(draftState({ dirty: false, version: 3, pending: 3, unpublished: 2 })).toBe("pending");
    expect(draftState({ dirty: false, version: 3, pending: 0, unpublished: 2 })).toBe("unpublished");
    expect(draftState({ dirty: false, version: 3, pending: 0, unpublished: 0 })).toBe("published");
  });
});

describe("describeHistory", () => {
  const row = (a: Partial<AiAudit>) =>
    ({ actor: "", at: 0, revision: 4, changes: "[]", result: "ok", ...a }) as AiAudit;
  test("words actions with names", () => {
    expect(describeHistory(row({ action: "apply" }), draft, t, te)).toEqual({
      what: "Published revision 4",
      rejected: false,
    });
    expect(describeHistory(row({ action: "credential", changes: '["c1"]' }), draft, t, te).what).toBe(
      "Stored a new key for Main"
    );
    expect(
      describeHistory(row({ action: "override", changes: '["p1","vision","seen in the docs"]' }), draft, t, te).what
    ).toBe("Corrected “Reads photos” on Reader — seen in the docs");
    expect(
      describeHistory(row({ action: "override_reset", changes: '["p1","vision","x"]' }), draft, t, te).what
    ).toContain("Removed the correction");
    expect(describeHistory(row({ action: "disable", changes: '["gone"]' }), draft, t, te).what).toContain(
      "a removed connection"
    );
    expect(describeHistory(row({ action: "index", changes: '["rebuild"]' }), draft, t, te).what).toBe(
      "Search index: Rebuild index"
    );
  });
  test("a refused attempt reads as one", () => {
    expect(describeHistory(row({ action: "draft", result: "invalid" }), draft, t, te)).toEqual({
      what: "Could not save the draft: a setting was not valid",
      rejected: true,
    });
    expect(describeHistory(row({ action: "apply", result: "weird", changes: "not json" }), draft, t, te).what).toBe(
      "Could not publish: it did not succeed"
    );
  });
});

test("every correctable field has a kind and a label", () => {
  expect(factKind("vision")).toBe("capability");
  expect(factKind("contextLength")).toBe("number");
  expect(factKind("effectiveDate")).toBe("date");
  for (const f of ["vision", "contextLength", "effectiveDate", "requestMicros"])
    expect(te("ai.facts_labels." + f)).toBe(true);
});

test("a refused request without a code does not blame the connection", () => {
  const t = (key: string) => key;
  expect(describeProblem(403, { error: "x" }, undefined, t, () => false).message).toBe("ai.refused");
});

test("an unnamed connection is still named in its message", () => {
  const t = (key: string, p?: Record<string, unknown>) => (p ? key + JSON.stringify(p) : key);
  const draft = { connections: [{ id: "c1", name: " " }], profiles: [] } as unknown as Parameters<typeof locate>[1];
  expect(locate("connections[0].endpoint", draft, t).name).toBe("ai.unnamed");
});

test("a changed setting shows its old and new value, but never a key", () => {
  const t = (key: string, p?: Record<string, unknown>) =>
    key === "ai.change_value" ? `${p!.field} ${p!.from}>${p!.to}` : p ? key + JSON.stringify(p) : key;
  const none = () => false;
  const base = { connections: [{ id: "c", name: "One", timeout: 25, enabled: true }], profiles: [], assignments: {} };
  const next = {
    ...base,
    connections: [{ id: "c", name: "One", timeout: 30, enabled: false }],
    monthlyMicros: 5000000,
  };
  const as = (x: unknown) => x as Parameters<typeof describeChange>[3];
  const change = { section: "connection", kind: "changed", id: "c", name: "One", fields: ["timeout", "enabled"] };
  expect(describeChange(change, t, none, as(base), as(next))).toContain(
    "timeout 25>30, enabled ai.value_on>ai.value_off"
  );
  const limits = { section: "limits", kind: "changed", id: "", name: "", fields: ["monthlyMicros"] };
  expect(describeChange(limits, t, none, as(base), as(next))).toMatch(/monthlyMicros ai\.value_none>\$5\.00/);
  const key = { ...change, fields: ["credentialVersion"] };
  expect(describeChange(key, t, none, as(base), as(next))).not.toContain(">");
  // Without both versions, as in a rollback, only the names are listed.
  expect(describeChange(change, t, none)).not.toContain(">");
});

test("a review names each changed price and correction with its values", () => {
  const as = (x: unknown) => x as AiSettings;
  const before = as({
    connections: [{ id: "c", name: "One", prices: { "": { request: 10000 }, m1: { request: 20000 } } }],
    profiles: [{ id: "p", name: "Reader" }],
    assignments: {},
    overrides: { p: { vision: { value: "unknown" } } },
  });
  const after = as({
    connections: [
      { id: "c", name: "One", prices: { "": { request: 10000 }, m1: { request: 50000 }, m2: { request: 0 } } },
    ],
    profiles: [{ id: "p", name: "Reader" }],
    assignments: {},
    overrides: { p: { vision: { value: "supported" }, inputMicros: { value: "2500000" } } },
  });
  const prices = { section: "connection", kind: "changed", id: "c", name: "One", fields: ["prices"] };
  expect(describeChange(prices, t, te, before, after)).toBe(
    "Connection One: changed price per request for m1 from $0.02 to $0.05, price per request for m2 from none to $0.00"
  );
  // An entry with token rates alone has no amount per request to show.
  const rates = (prices: unknown) =>
    as({ connections: [{ id: "c", name: "One", prices }], profiles: [], assignments: {} });
  const tokenOnly = rates({ m1: { inputPerMillion: 5 } });
  expect(describeChange(prices, t, te, tokenOnly, rates({ m1: { inputPerMillion: 5, request: 20000 } }))).toBe(
    "Connection One: changed price per request for m1 from none to $0.02"
  );
  expect(describeChange(prices, t, te, tokenOnly, rates({ m1: { inputPerMillion: 7 } }))).toBe(
    "Connection One: changed prices"
  );
  const fixes = { section: "profile", kind: "changed", id: "p", name: "Reader", fields: ["overrides"] };
  const said = describeChange(fixes, t, te, before, after);
  expect(said).toContain("correction of “Reads photos” from Unknown to Supported");
  expect(said).toContain("from not corrected to $2.50");
});

test("a refused rollback names the connection and why", () => {
  const body = (reason: string, field: string) => ({
    code: "rollback.connection",
    field,
    params: { revision: "4", reason },
  });
  const off = describeProblem(422, body("disabled", "connections[0]"), draft, t, te);
  expect(off.message).toContain("Revision 4 cannot be restored");
  expect(off.message).toContain("the connection “Main”, which was switched off");
  expect(off.anchor).toBe("ai-connection-c1");
  expect(describeProblem(422, body("removed", ""), draft, t, te).message).toContain("has since been removed");
  expect(describeProblem(422, body("changed", "connections[0]"), draft, t, te).message).toContain(
    "of the connection “Main” has changed"
  );
});

test("a test that was never sent says so, apart from a provider's limit", () => {
  const unsent = (status: string) =>
    describeOutcome({ status, attempts: 0 } as Parameters<typeof describeOutcome>[0], t, te);
  expect(unsent("unpriced")).toMatch(/^Not sent: a monthly spending limit is set, and this model has no price/);
  expect(unsent("budget")).toMatch(/^Not sent: this month’s spending limit has been reached/);
  expect(unsent("quota")).toMatch(/^Failed: the provider’s rate limit was reached/);
  // A daily limit is named, and only a limit that applies is mentioned.
  expect(unsent("daily_profile")).toMatch(/^Not sent: this profile’s daily request limit has been reached/);
  expect(unsent("daily_profile")).not.toMatch(/server|member/);
  expect(unsent("daily_server")).toMatch(/^Not sent: the server’s daily request limit/);
  // HomeBox's own records failing is not a limit and promises no reset.
  for (const status of ["rollover", "reservation", "contention", "accounting", "unrecorded"]) {
    expect(unsent(status)).toMatch(/^Not sent: /);
    expect(unsent(status)).not.toMatch(/limit|midnight/);
  }
  // Once a request went out, the test is not described as unsent.
  const partly = (status: string) =>
    describeOutcome({ status, attempts: 1 } as Parameters<typeof describeOutcome>[0], t, te);
  for (const status of ["unpriced", "budget", "daily", "daily_profile", "accounting", "unrecorded"])
    expect(partly(status)).toMatch(/^Stopped part-way: /);
  expect(partly("supported")).toBe("Passed");
});

test("a status shown without its attempts does not claim that nothing was sent", () => {
  // Index jobs and model lists show the code alone.
  const said = (status: string) => describeOutcome({ status } as Parameters<typeof describeOutcome>[0], t, te);
  for (const status of [
    "unpriced",
    "budget",
    "daily",
    "daily_profile",
    "daily_server",
    "daily_collection",
    "daily_member",
    "rollover",
    "reservation",
    "contention",
    "accounting",
    "unrecorded",
  ]) {
    expect(said(status)).not.toBe(status);
    expect(said(status)).not.toMatch(/Not sent/);
  }
  // A code stored by an earlier version cannot say which limit it was, or whether it was one.
  expect(said("daily")).toMatch(/cause is uncertain/);
  expect(said("daily")).not.toMatch(/midnight/);
  expect(t("ai.status.retrying")).not.toBe("ai.status.retrying");
  expect(t("ai.status.reconciling")).not.toBe("ai.status.reconciling");
});

test("a refusal without a name to give falls back to the general sentence", () => {
  const body = { code: "rollback.connection", field: "", params: { revision: "4", reason: "disabled" } };
  const said = describeProblem(422, body, draft, t, te).message;
  expect(said).toContain("Revision 4 cannot be restored");
  expect(said).not.toContain("“”");
  expect(said).not.toContain("{name}");
});

test("removing a connection says where it is still used", () => {
  const said = (reason: string) =>
    describeProblem(409, { code: "connection.in_use", field: "", params: { reason } }, draft, t, te).message;
  expect(said("published")).toContain("still has a profile in the published settings");
  expect(said("previous")).toContain("kept for “Roll back”");
  expect(said("pending")).toContain("waiting for its search index");
});

test("enrichment stages share a test while other features keep their own", () => {
  expect(evidenceFeature("enrich")).toBe("enrich");
  expect(evidenceFeature("enrich.identify")).toBe("enrich");
  expect(evidenceFeature("enrich.documents")).toBe("enrich");
  expect(evidenceFeature("invoice")).toBe("invoice");
  expect(evidenceFeature("enrichment")).toBe("enrichment");
});

test("receipt features use independent probes and grant instructions", () => {
  for (const feature of ["receipts", "receipts.index"]) {
    expect(evidenceFeature(feature)).toBe(feature);
    const key = feature.replaceAll(".", "_");
    expect(te("ai.features." + key)).toBe(true);
    expect(te("ai.feature_help." + key)).toBe(true);
    expect(te("ai.data_rules." + key)).toBe(true);
  }
});
