import type { MaintenanceFilters } from "./api/classes/maintenance";
import type {
  HistoricalService,
  MaintenanceEntryWithDetails,
  ServiceHistoryPage,
  ServiceVisit,
} from "./api/types/data-contracts";
import { isDateOnlyString, toDateOnlyString } from "./datelib/dateOnly";
import { FINISHED_SERVICE_HISTORY_CURSOR } from "./garage-service";
import { dateOrEmpty } from "./overview/dates";
import { maintenanceUrgency } from "./overview/maintenance";

const PAGE_SIZE = 100;
const MAX_COLLECTS = 5;

/** Averages are over months, so fewer months than this say nothing about a typical one. */
export const MIN_AVERAGE_MONTHS = 3;

type Response<T> = { error: boolean; status: number; data: T; fromCache?: boolean };

export interface ServiceRecordSource {
  history(params: Record<string, string | number>): Promise<Response<ServiceHistoryPage>>;
  log(): Promise<Response<MaintenanceEntryWithDetails[]>>;
}

export interface ServiceRecords {
  log: MaintenanceEntryWithDetails[];
  visits: ServiceVisit[];
  historical: HistoricalService[];
  currency: string;
  currencyExponent: number;
  /** The collection's day, up to which its ledger counts costs. */
  today: string;
  /** False when some history could not be read, so counts and totals are not known. */
  complete: boolean;
}

type Collected = Omit<ServiceRecords, "complete" | "log"> & {
  log?: MaintenanceEntryWithDetails[];
  outcome: "read" | "moved" | "failed";
  visitsRead: boolean;
  paged: boolean;
};

async function settle<T>(request: Promise<Response<T>>): Promise<Response<T> | undefined> {
  try {
    return await request;
  } catch {
    return undefined;
  }
}

async function collect(source: ServiceRecordSource, scope: { groupId: string; itemId: string }): Promise<Collected> {
  const out: Collected = {
    visits: [],
    historical: [],
    currency: "",
    currencyExponent: 2,
    today: "",
    outcome: "read",
    visitsRead: false,
    paged: false,
  };

  async function stream<K extends "visits" | "historical">(kind: K) {
    const rows = new Map<string, ServiceHistoryPage[K][number]>();
    const seen = new Set<string>();
    let cursor: string | null | undefined;
    do {
      const own = kind === "visits" ? "cursor" : "historicalCursor";
      const other = kind === "visits" ? "historicalCursor" : "cursor";
      const page = await settle(
        source.history({
          limit: PAGE_SIZE,
          // An omitted cursor starts a stream again, so the other one is always marked finished.
          [other]: FINISHED_SERVICE_HISTORY_CURSOR,
          ...(cursor ? { [own]: cursor } : {}),
        })
      );
      if (
        !page ||
        page.error ||
        page.fromCache ||
        page.data.groupId !== scope.groupId ||
        page.data.itemId !== scope.itemId
      ) {
        // The record a cursor points at can be deleted or reconciled between pages.
        const moved = !!cursor && page?.status === 404;
        if (out.outcome !== "failed") out.outcome = moved ? "moved" : "failed";
        break;
      }
      out.currency = page.data.currency;
      out.currencyExponent = page.data.currencyExponent;
      out.today = page.data.today;
      for (const row of page.data[kind]) rows.set(row.id, row);
      cursor = kind === "visits" ? page.data.nextVisit : page.data.nextHistorical;
      if (cursor) {
        out.paged = true;
        if (seen.has(cursor)) {
          out.outcome = "failed";
          break;
        }
        seen.add(cursor);
      }
    } while (cursor);
    return [...rows.values()] as ServiceHistoryPage[K];
  }

  // Visits first: undoing the reconciliation of a visit that is not read yet turns it
  // into evidence, which the second stream then returns. Every other single change
  // leaves the visits different from the log read last.
  out.visits = await stream("visits");
  out.visitsRead = out.outcome === "read";
  out.historical = await stream("historical");
  const log = await settle(source.log());
  // A response that is cut short is read as an empty object.
  if (log && !log.error && !log.fromCache && Array.isArray(log.data)) out.log = log.data;
  return out;
}

function visitFields(record: {
  title: string;
  date: Date | string;
  providerId?: string | null;
  payer?: string;
  costKind?: string;
  currency?: string | null;
  totalMinor?: number | null;
  converted?: { amountMinor: number } | null;
}) {
  return JSON.stringify([
    record.title,
    toDateOnlyString(record.date),
    record.providerId ?? "",
    record.payer ?? "",
    record.costKind ?? "",
    record.currency ?? "",
    record.totalMinor ?? null,
    record.converted?.amountMinor ?? null,
  ]);
}

/** Whether the log and the history describe the same visits, although they are separate requests. */
function agrees({ log = [], visits }: Collected) {
  const logged = new Map(log.flatMap(entry => (entry.serviceVisitId ? [[entry.serviceVisitId, entry] as const] : [])));
  return (
    logged.size === visits.length &&
    visits.every(visit => {
      const entry = logged.get(visit.id);
      return (
        !!entry &&
        visitFields(visit) ===
          visitFields({
            title: entry.name,
            date: entry.completedDate,
            providerId: entry.providerId,
            ...entry.serviceCost,
          })
      );
    })
  );
}

function fingerprint({ log = [], visits, historical }: Collected) {
  return JSON.stringify([
    visits.map(row => [row.id, row.revision]),
    historical.map(row => [row.id, row.revision]),
    log.map(row => [row.id, row.completedDate, row.scheduledDate]),
  ]);
}

/**
 * Reads the whole service record of one item. The log is not paged, but visits and
 * historical evidence are, each on its own. A record that changes date between two
 * pages can be skipped, so a history of several pages counts as read only when two
 * reads in a row are the same. Returns undefined when the log itself could not be read.
 */
export async function loadServiceRecords(
  source: ServiceRecordSource,
  scope: { groupId: string; itemId: string },
  signal?: AbortSignal
): Promise<ServiceRecords | undefined> {
  let last: Collected | undefined;
  let previous: string | undefined;
  for (let attempt = 0; attempt < MAX_COLLECTS; attempt++) {
    const current = await collect(source, scope);
    if (signal?.aborted || !current.log) return undefined;
    last = current;
    const coherent = agrees(current);
    // With every visit read, a disagreement can be settled even if the evidence is cut short.
    if (current.outcome === "failed" && (coherent || !current.visitsRead)) break;
    if (current.outcome !== "read" || !coherent) {
      previous = undefined;
      continue;
    }
    const print = current.paged ? fingerprint(current) : undefined;
    if (!print || print === previous) return published(current, true);
    previous = print;
  }
  // Where the visits are not all known, evidence may be one of them already. Listing it
  // would show one service twice, so it is left out of what is then an incomplete history.
  return last && published(agrees(last) ? last : { ...last, historical: [] }, false);
}

function published({ log = [], ...read }: Collected, complete: boolean): ServiceRecords {
  const { visits, historical, currency, currencyExponent, today } = read;
  return { log, visits, historical, currency, currencyExponent, today, complete };
}

export type ServiceHistoryRecord = {
  id: string;
  title: string;
  /** Start of the known date range, or "" when the date is unknown. */
  day: string;
} & (
  | { kind: "visit"; entry: MaintenanceEntryWithDetails; visit?: ServiceVisit; evidence?: undefined }
  | { kind: "entry"; entry: MaintenanceEntryWithDetails; visit?: undefined; evidence?: undefined }
  | { kind: "evidence"; entry?: undefined; visit?: undefined; evidence: HistoricalService }
);

/** Work that is still to be done, soonest first. */
export function upcomingServiceTasks(log: MaintenanceEntryWithDetails[], today: string) {
  const day = (entry: MaintenanceEntryWithDetails) => dateOrEmpty(entry.scheduledDate) || "9999";
  return log
    .filter(entry => maintenanceUrgency(entry, today) !== "completed")
    .sort((a, b) => day(a).localeCompare(day(b)) || a.id.localeCompare(b.id));
}

/**
 * Completed work of both kinds, newest first. The log is the base, so every visit is
 * listed once. An approximate date sorts by its start, as the API orders it, and
 * unknown dates come last.
 */
export function serviceHistoryRecords(records: ServiceRecords, today: string): ServiceHistoryRecord[] {
  const visits = new Map(records.visits.map(visit => [visit.id, visit]));
  const sources = new Set(records.visits.map(visit => visit.sourceHistoryId));
  const completed = records.log
    .filter(entry => maintenanceUrgency(entry, today) === "completed")
    .map((entry): ServiceHistoryRecord => {
      const visit = entry.serviceVisitId ? visits.get(entry.serviceVisitId) : undefined;
      const day = toDateOnlyString(visit?.date ?? entry.completedDate);
      const base = {
        id: entry.id,
        title: visit?.title ?? entry.name,
        // Service dates start at the year 100. An earlier one means that there is no date.
        day: day < "0100" ? "" : day,
      };
      return entry.serviceVisitId ? { ...base, kind: "visit", entry, visit } : { ...base, kind: "entry", entry };
    });
  const evidence = records.historical
    .filter(event => !event.reconciledVisitId && !sources.has(event.id))
    .map((event): ServiceHistoryRecord => ({
      id: event.id,
      title: event.title,
      day: event.dateFrom ?? "",
      kind: "evidence",
      evidence: event,
    }));
  return [...completed, ...evidence].sort((a, b) => b.day.localeCompare(a.day) || a.id.localeCompare(b.id));
}

// The backend compares exact quantities. Six decimals is the most a reading can have.
const KILOMETRES_PER_UNIT: Record<string, bigint> = { mi: 1_609_344n, km: 1_000_000n };

function exactDistance(value: string, unit: string): bigint | undefined {
  const factor = KILOMETRES_PER_UNIT[unit];
  if (!factor || !/^\d{1,12}(\.\d{1,6})?$/.test(value)) return undefined;
  const [whole = "0", fraction = ""] = value.split(".");
  return BigInt(whole + fraction.padEnd(6, "0")) * factor;
}

const UUID = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;

/** Trims a filter form and drops empty fields. Undefined when a value or a range is not valid. */
export function parseServiceFilters(draft: Record<string, string>): MaintenanceFilters | undefined {
  const filters: MaintenanceFilters = Object.fromEntries(
    Object.entries(draft)
      .map(([key, value]) => [key, key === "providerId" ? value.trim().toLowerCase() : value.trim()])
      .filter(([, value]) => value)
  );
  const { providerId, dateFrom, dateTo, mileageMin, mileageMax } = filters;
  const minimum = mileageMin === undefined ? undefined : exactDistance(mileageMin, "mi");
  const maximum = mileageMax === undefined ? undefined : exactDistance(mileageMax, "mi");
  if (
    (providerId && (!UUID.test(providerId) || !/[1-9a-f]/.test(providerId))) ||
    [dateFrom, dateTo].some(day => day && (!isDateOnlyString(day) || day < "0100")) ||
    (dateFrom && dateTo && dateFrom > dateTo) ||
    (mileageMin !== undefined && minimum === undefined) ||
    (mileageMax !== undefined && maximum === undefined) ||
    (minimum !== undefined && maximum !== undefined && minimum > maximum)
  )
    return undefined;
  return filters;
}

/** The maintenance API's filter rules, applied to both kinds. An unknown value matches no filter on it. */
export function matchesServiceFilters(record: ServiceHistoryRecord, filters: MaintenanceFilters): boolean {
  const source = record.visit ?? record.evidence;
  if (filters.operation && !source?.lines.some(line => line.operationKey === filters.operation)) return false;
  if (filters.providerId && (source ?? record.entry)?.providerId?.toLowerCase() !== filters.providerId) return false;
  const last = record.evidence ? (record.evidence.dateTo ?? record.day) : record.day;
  if (filters.dateFrom && (!last || last < filters.dateFrom)) return false;
  if (filters.dateTo && (!record.day || record.day > filters.dateTo)) return false;
  if (filters.mileageMin || filters.mileageMax) {
    const distance = record.evidence
      ? exactDistance(record.evidence.reportedReading ?? "", record.evidence.readingUnit ?? "")
      : record.visit?.reading && exactDistance(record.visit.reading.value, record.visit.reading.unit);
    if (distance === undefined || distance === null) return false;
    if (filters.mileageMin && distance < exactDistance(filters.mileageMin, "mi")!) return false;
    if (filters.mileageMax && distance > exactDistance(filters.mileageMax, "mi")!) return false;
  }
  return true;
}

/**
 * What the owner is known to have spent on one record, by the rules the ownership
 * ledger uses. Undefined when nothing is known or somebody else paid.
 */
function knownSpend(
  record: ServiceHistoryRecord,
  currency: string,
  today: string
): { amount: number; month: string } | undefined {
  if (record.entry) {
    const { countsAsSpend, spendAmount, cost } = record.entry;
    return countsAsSpend ? { amount: spendAmount ?? parseFloat(cost), month: record.day.slice(0, 7) } : undefined;
  }
  const { payer, costKind, totalMinor, currencyExponent, dateFrom, dateTo } = record.evidence;
  if (
    payer !== "current_owner" ||
    !["actual", "no_charge"].includes(costKind) ||
    totalMinor == null ||
    // After a time zone change, evidence can be dated tomorrow.
    (dateFrom ?? "") > today ||
    record.evidence.currency?.toLowerCase() !== currency.toLowerCase()
  )
    return undefined;
  const month = dateFrom?.slice(0, 7) ?? "";
  return { amount: totalMinor / 10 ** currencyExponent, month: month === dateTo?.slice(0, 7) ? month : "" };
}

// Far more than a currency has.
const DECIMALS = 20;

/** An amount as a whole number of its smallest unit. Intl reads it as it is written, 0.1 as 0.1. */
function units(amount: number): bigint {
  const text = amount.toLocaleString("en-US", { useGrouping: false, maximumFractionDigits: DECIMALS });
  const [whole = "0", fraction = ""] = text.split(".");
  return BigInt(whole + fraction.padEnd(DECIMALS, "0"));
}

/**
 * The sum of the amounts, or that divided by a count, with the given number of decimals.
 * It is exact until it is rounded once, because neither the order of the records nor the
 * precision of a number must change the last digit.
 */
function sumOf(rows: { amount: number }[], decimals: number, count = 1): number {
  const sum = rows.reduce((total, row) => total + units(row.amount), BigInt(0));
  const divisor = BigInt(count) * BigInt(10) ** BigInt(DECIMALS - decimals);
  // The maintenance API accepts costs below zero.
  const size = sum < BigInt(0) ? -sum : sum;
  const digits = String((size * BigInt(2) + divisor) / (divisor * BigInt(2)));
  const amount = Number(`${digits}e-${decimals}`);
  return size === sum ? amount : -amount;
}

/** The amounts are rounded to the currency's decimals. */
export function serviceHistoryStats(records: ServiceHistoryRecord[], currency: string, today: string, decimals = 2) {
  const spend = records.flatMap(record => knownSpend(record, currency, today) ?? []);
  const dated = spend.filter(row => row.month);
  const months = new Set(dated.map(row => row.month)).size;
  const evidence = records.filter(record => record.kind === "evidence").length;
  return {
    records: records.length,
    completed: records.length - evidence,
    evidence,
    /** Records with a cost that counts. The rest are unknown, estimates, or paid by others. */
    priced: spend.length,
    total: spend.length ? sumOf(spend, decimals) : null,
    average: months >= MIN_AVERAGE_MONTHS ? sumOf(dated, decimals, months) : null,
  };
}
