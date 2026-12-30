import { fmtMoney } from "~/composables/use-formatters";
import { minorToDecimal } from "~~/lib/money";
import type {
  AiAnnotation,
  AiAudit,
  AiCatalogEntry,
  AiChange,
  AiEvidence,
  AiPrice,
  AiSettings,
} from "~/lib/api/types/data-contracts";

/** vue-i18n's `t` and `te`, passed in so that this file needs no component. */
export type Translate = (key: string, named?: Record<string, unknown>) => string;
export type Exists = (key: string) => boolean;

// Dotted feature IDs share a prefix with the enrichment default.
export const featureKey = (id: string) => id.replaceAll(".", "_");

// Stage assignments stay separate, but all use the same profile test.
export const evidenceFeature = (id: string) => (id.startsWith("enrich.") ? "enrich" : id);
export const testFeatureKey = (id: string) => (evidenceFeature(id) === "enrich" ? "enrich_test" : featureKey(id));

export const aiTabs = ["overview", "connections", "profiles", "assignments", "usage", "jobs"] as const;
export type AiTab = (typeof aiTabs)[number];

/** Where on the page a message belongs: the tab, the card's element ID and the control. */
export type Place = { section?: AiTab; anchor?: string; field?: string };
export type Described = Place & { message: string };

type ProblemBody = { error?: unknown; code?: unknown; field?: unknown; params?: unknown };

const optionLabel = (key: string, t: Translate, te: Exists) =>
  te("ai.fields." + key) ? t("ai.fields." + key) : te("ai." + key) ? t("ai." + key) : key;

/** Turns `connections[0].endpoint` into the card that holds it and the name the owner gave it. */
export function locate(path: string, draft: AiSettings | undefined, t: Translate): Place & { name?: string } {
  const row = /^(connections|profiles)\[(\d+)\](?:\.(.+))?$/.exec(path);
  if (row) {
    const list = row[1] === "connections" ? draft?.connections : draft?.profiles;
    const item = list?.[Number(row[2])];
    return {
      section: row[1] as AiTab,
      anchor: item ? `ai-${row[1] === "connections" ? "connection" : "profile"}-${item.id}` : undefined,
      field: row[3],
      name: item ? item.name.trim() || t(row[1] === "connections" ? "ai.unnamed" : "ai.new_profile_title") : undefined,
    };
  }
  const assignment = /^assignments\.([a-z]+(?:\.[a-z]+)??)(?:\.(mode|profile|alternatives|data))?$/.exec(path);
  if (assignment)
    return {
      section: "assignments",
      anchor: "ai-assignment-" + assignment[1],
      field: assignment[2],
      name: t("ai.features." + featureKey(assignment[1]!)),
    };
  if (path === "monthlyMicros" || path === "warningMicros")
    return { section: "usage", anchor: "ai-budget", field: path };
  if (path === "from" || path === "to" || path === "principal")
    return { section: "usage", anchor: "ai-usage", field: path };
  return {};
}

/**
 * Words a rejected request. A response with a code is one named setting. Without
 * one, 409 means that somebody else saved first, and anything else is general.
 */
export function describeProblem(
  status: number,
  body: unknown,
  draft: AiSettings | undefined,
  t: Translate,
  te: Exists
): Described {
  const b = (body && typeof body === "object" ? body : {}) as ProblemBody;
  const sentence = typeof b.error === "string" ? b.error : "";
  if (typeof b.code !== "string" || !b.code) {
    if (status === 409) return { message: t("ai.conflict") };
    if (status === 429) return { message: t("ai.busy_limit") };
    if (status === 403) return { message: t("ai.refused") };
    return { message: status > 0 ? t("ai.failed_status", { status }) : t("ai.failed") };
  }
  const place = locate(typeof b.field === "string" ? b.field : "", draft, t);
  const params: Record<string, string> = {};
  if (b.params && typeof b.params === "object")
    for (const [k, v] of Object.entries(b.params)) if (typeof v === "string") params[k] = v;
  if (params.option) params.option = optionLabel(params.option, t, te);
  if (params.expects) params.expects = t("ai.expects." + params.expects);
  // Message keys cannot contain dots, which separate levels.
  const key = "ai.problems." + b.code.replaceAll(".", "_");
  const { name, ...where } = place;
  // Some sentences depend on why, and then name their subject themselves.
  const reasoned = `${key}_${params.reason ?? ""}`;
  // Without a name to give, the general sentence reads better than a placeholder.
  if (params.reason && te(reasoned) && (name || !t(reasoned, { ...params, name: "\u0000" }).includes("\u0000")))
    return { ...where, message: t(reasoned, { ...params, name }) };
  const message = te(key) ? t(key, params) : sentence || t("ai.failed");
  return { ...where, message: name ? t("ai.problem_at", { name, message }) : message };
}

/** Words one entry of a review's `blocked` list and says which tab fixes it. */
export function describeBlocker(code: string, draft: AiSettings | undefined, t: Translate, te: Exists): Described {
  const parts = code.split("/");
  const fixed: Record<string, Place> = {
    pending_build: { section: "jobs" },
    "regions/crops": { section: "assignments", anchor: "ai-assignment-photos" },
    "index/unavailable": {},
    "index/headroom": {},
  };
  if (fixed[code]) return { ...fixed[code], message: t("ai.blockers." + code.replace("/", "_")) };
  const feature = te("ai.features." + featureKey(parts[0]!))
    ? t("ai.features." + featureKey(parts[0]!))
    : (parts[0] ?? "");
  if (parts.length === 2 && parts[1] === "driver")
    return {
      message: t("ai.blockers.driver", { feature }),
      section: "assignments",
      anchor: "ai-assignment-" + parts[0],
    };
  if (parts.length === 3) {
    const profile = draft?.profiles.find(p => p.id === parts[1]);
    const connection = draft?.connections.find(c => c.id === profile?.connection);
    const named = { feature, profile: profile?.name || t("ai.a_profile"), connection: connection?.name ?? "" };
    const key = "ai.blockers." + parts[2];
    const places: Record<string, Place> = {
      connection_timeout: {
        section: "connections",
        anchor: connection && "ai-connection-" + connection.id,
        field: "timeout",
      },
      probe: { section: "profiles", anchor: profile && "ai-test" },
      key: { section: "connections", anchor: connection && "ai-connection-" + connection.id },
      data: { section: "assignments", anchor: "ai-assignment-" + parts[0] },
    };
    return {
      ...(places[parts[2]!] ?? { section: "profiles", anchor: profile && "ai-profile-" + profile.id }),
      message: te(key) ? t(key, named) : t("ai.blockers.other", named),
    };
  }
  return { message: t("ai.blockers.unknown") };
}

/** The settings object a change is about, in one version of the settings. */
function changed(change: AiChange, s: AiSettings | undefined): Record<string, unknown> | undefined {
  if (!s) return undefined;
  if (change.section === "limits") return s as unknown as Record<string, unknown>;
  if (change.section === "assignment") return s.assignments?.[change.id] as Record<string, unknown> | undefined;
  const list = change.section === "connection" ? s.connections : s.profiles;
  return list?.find(x => x.id === change.id) as Record<string, unknown> | undefined;
}

/** One setting's value in words. Keys are named only, never shown. */
function changedValue(field: string, v: unknown, s: AiSettings, t: Translate, te: Exists): string {
  const known = (prefix: string, x: string) => (te(prefix + x) ? t(prefix + x) : x);
  const profile = (id: unknown) => s.profiles?.find(p => p.id === id)?.name || t("ai.removed_profile");
  if (typeof v === "boolean") return t(v ? "ai.value_on" : "ai.value_off");
  if (field === "profile" && v) return profile(v);
  if (field === "connection" && v) return s.connections?.find(c => c.id === v)?.name || t("ai.removed_connection");
  if (Array.isArray(v)) {
    const words =
      field === "alternatives" ? v.map(profile) : v.map(x => (field === "data" ? known("ai.fields.", String(x)) : x));
    return words.length ? words.join(", ") : t("ai.value_none");
  }
  if (v === undefined || v === null || v === "") return t("ai.value_none");
  if (field.endsWith("Micros") && typeof v === "number") return formatMicros(v);
  if (field === "mode") return v === "default" ? t("ai.use_default") : known("ai.", String(v));
  if (field === "operation") return known("ai.operations_short.", String(v));
  if (field === "outputMode") return known("ai.output_modes.", String(v));
  if (field === "reasoning") return known("ai.effort.", String(v));
  return String(v);
}

/** Each price that differs, with the model it is for. Only the amount an admin enters is compared. */
function changedPrices(was: unknown, now: unknown, t: Translate): string {
  const a = (was ?? {}) as Record<string, AiPrice | undefined>;
  const b = (now ?? {}) as Record<string, AiPrice | undefined>;
  // An entry can hold token rates alone, with no amount per request.
  const amount = (p: Partial<AiPrice> | undefined) =>
    typeof p?.request === "number" ? formatMicros(p.request) : t("ai.value_none");
  return [...new Set([...Object.keys(a), ...Object.keys(b)])]
    .sort()
    .filter(model => amount(a[model]) !== amount(b[model]))
    .map(model =>
      t("ai.change_value", {
        field: model ? t("ai.change_price", { model }) : t("ai.change_price_other"),
        from: amount(a[model]),
        to: amount(b[model]),
      })
    )
    .join(", ");
}

/** Each corrected detail of a profile that differs, with its old and new value. */
function changedCorrections(
  was: Record<string, AiAnnotation> | undefined,
  now: Record<string, AiAnnotation> | undefined,
  t: Translate,
  te: Exists
): string {
  const shown = (k: string, v: string | undefined) => {
    if (v === undefined || v === "") return t("ai.value_auto");
    if (te("ai.capability." + v) && factKind(k) === "capability") return t("ai.capability." + v);
    if (k.endsWith("Micros") && /^\d+$/.test(v)) return formatMicros(Number(v));
    return v;
  };
  return [...new Set([...Object.keys(was ?? {}), ...Object.keys(now ?? {})])]
    .sort()
    .filter(k => was?.[k]?.value !== now?.[k]?.value)
    .map(k =>
      t("ai.change_value", {
        field: t("ai.change_correction", { fact: te("ai.facts_labels." + k) ? t("ai.facts_labels." + k) : k }),
        from: shown(k, was?.[k]?.value),
        to: shown(k, now?.[k]?.value),
      })
    )
    .join(", ");
}

/**
 * Words one changed item of a review. With the published settings and the
 * ones being published, each field also shows its old and new value.
 */
export function describeChange(
  change: AiChange,
  t: Translate,
  te: Exists,
  before?: AiSettings,
  after?: AiSettings
): string {
  const name = change.section === "assignment" ? t("ai.features." + featureKey(change.name)) : change.name;
  if (change.section === "limits" || change.kind === "changed") {
    const was = changed(change, before);
    const now = changed(change, after);
    const fields = (change.fields ?? [])
      .map(f => {
        const label = te("ai.change_fields." + f) ? t("ai.change_fields." + f) : optionLabel(f, t, te);
        if (!was || !now || !before || !after || f === "credentialVersion") return label;
        if (f === "prices") return changedPrices(was.prices, now.prices, t) || label;
        if (f === "overrides")
          return changedCorrections(before.overrides?.[change.id], after.overrides?.[change.id], t, te) || label;
        return t("ai.change_value", {
          field: label,
          from: changedValue(f, was[f], before, t, te),
          to: changedValue(f, now[f], after, t, te),
        });
      })
      .join(", ");
    return t("ai.changes." + change.section + "_changed", { name, fields });
  }
  return t(`ai.changes.${change.section}_${change.kind}`, { name });
}

/** Whole dollars and cents to millionths of a dollar, exactly. Blank or malformed gives undefined. */
export function toMicros(text: string): number | undefined {
  const m = /^\s*(\d{1,9})?(?:[.,](\d{0,6}))?\s*$/.exec(text);
  if (!m || (m[1] === undefined && !m[2])) return undefined;
  return Number(m[1] ?? "0") * 1_000_000 + Number((m[2] ?? "").padEnd(6, "0"));
}

/** Millionths of a dollar as a plain decimal for an input, without trailing zeros. */
export function fromMicros(micros: number | undefined | null): string {
  if (micros === undefined || micros === null || !Number.isFinite(micros)) return "";
  const whole = Math.trunc(micros / 1_000_000);
  const rest = String(Math.abs(micros % 1_000_000))
    .padStart(6, "0")
    .replace(/0+$/, "");
  return rest ? `${whole}.${rest.padEnd(2, "0")}` : String(whole);
}

export type DraftState = "unsaved" | "empty" | "pending" | "unpublished" | "published";

/** The single status the page shows. It reads only what the server last reported. */
export function draftState(s: { dirty: boolean; version: number; pending: number; unpublished: number }): DraftState {
  if (s.dirty) return "unsaved";
  if (!s.version) return "empty";
  if (s.pending) return "pending";
  return s.unpublished ? "unpublished" : "published";
}

export type HistoryLine = { what: string; rejected: boolean };

/** Words one audit row. `changes` is a JSON list whose meaning depends on the action. */
export function describeHistory(a: AiAudit, draft: AiSettings | undefined, t: Translate, te: Exists): HistoryLine {
  let parts: string[] = [];
  try {
    const parsed: unknown = JSON.parse(a.changes || "[]");
    if (Array.isArray(parsed)) parts = parsed.filter(x => typeof x === "string");
  } catch {
    /* An unreadable row still shows its action. */
  }
  const connection = (id?: string) => draft?.connections.find(c => c.id === id)?.name ?? t("ai.removed_connection");
  const profile = (id?: string) => draft?.profiles.find(p => p.id === id)?.name ?? t("ai.removed_profile");
  const named: Record<string, unknown> = { revision: a.revision };
  if (a.action === "credential" || a.action === "disable") named.name = connection(parts[0]);
  if (a.action === "index")
    named.command = te("ai.job_actions." + parts[0]) ? t("ai.job_actions." + parts[0]) : (parts[0] ?? "");
  if (a.action === "override" || a.action === "override_reset") {
    named.name = profile(parts[0]);
    named.field = te("ai.facts_labels." + parts[1]) ? t("ai.facts_labels." + parts[1]) : (parts[1] ?? "");
    named.reason = parts[2] ?? "";
  }
  const rejected = a.result !== "ok";
  const key = (rejected ? "ai.attempts." : "ai.actions.") + a.action;
  const what = te(key) ? t(key, named) : a.action;
  if (!rejected) return { what, rejected };
  const why = te("ai.rejections." + a.result) ? t("ai.rejections." + a.result) : t("ai.rejections.other");
  return { what: t("ai.rejected", { what, why }), rejected };
}

/** Millionths of a dollar as money. Zeros beyond the cents are left out. */
export function formatMicros(micros: number): string {
  return fmtMoney(minorToDecimal(micros, 6).replace(/0+$/, ""), "USD");
}

/**
 * What a test cost: the provider's own figure, an estimate from a price, or
 * unknown. Unknown is never worded as free.
 */
export function describeCost(e: AiEvidence, t: Translate): string {
  if (e.unknownCost && !e.costMicros) return t("ai.test.no_price");
  const source = e.reportedCost ? "reported" : "estimated";
  return t(`ai.cost_${e.unknownCost ? "partial_" : ""}${source}`, { amount: formatMicros(e.costMicros) });
}

/** How a test went, in fixed words. The provider's own error text is never shown. */
export function describeOutcome(e: AiEvidence, t: Translate, te: Exists): string {
  // A limit can stop a test after its first request went out, and that request may be charged.
  // Only a test that reports no attempt at all is known to have sent nothing.
  let key = "ai.status.";
  if (e.attempts && te("ai.status_partial." + e.status)) key = "ai.status_partial.";
  else if (e.attempts === 0 && te("ai.status_unsent." + e.status)) key = "ai.status_unsent.";
  const parts = [te(key + e.status) ? t(key + e.status) : e.status];
  if (e.httpStatus) parts.push(t("ai.http_status", { status: e.httpStatus }));
  if (e.detail && te("ai.detail." + e.detail)) parts.push(t("ai.detail." + e.detail));
  return parts.join(" · ");
}

/** The price a provider lists for a model, with a note when other charges can apply. */
export function describeListedPrice(m: AiCatalogEntry, t: Translate): string {
  const p = m.price;
  if (!p) return "";
  const parts = (
    [
      ["rate_input", p.inputPerMillion],
      ["rate_output", p.outputPerMillion],
      ["rate_request", p.request],
    ] as const
  )
    .filter(([, rate]) => rate)
    .map(([key, rate]) => t("ai." + key, { amount: formatMicros(rate!) }));
  if (!parts.length) parts.push(t("ai.rate_free"));
  if (p.imageInput || p.generation || p.opaque) parts.push(t("ai.rate_unmetered"));
  return parts.join(" · ");
}

export function formatDuration(ms: number): string {
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`;
}

/** Fields an owner may correct, by the kind of value each takes. */
export const factFields = {
  capability: ["vision", "binary", "tools", "reasoning", "structuredOutput", "deprecated"],
  number: [
    "contextLength",
    "inputLimit",
    "outputLimit",
    "inputPerMillionMicros",
    "outputPerMillionMicros",
    "requestMicros",
  ],
  date: ["effectiveDate"],
} as const;

export function factKind(field: string): keyof typeof factFields {
  return (Object.keys(factFields) as (keyof typeof factFields)[]).find(k =>
    (factFields[k] as readonly string[]).includes(field)
  )!;
}
