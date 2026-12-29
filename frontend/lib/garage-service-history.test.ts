import { describe, expect, test } from "vitest";
import {
  MaintenanceFilterStatus,
  type HistoricalService,
  type MaintenanceEntryWithDetails,
  type ServiceVisit,
} from "./api/types/data-contracts";
import { FINISHED_SERVICE_HISTORY_CURSOR } from "./garage-service";
import {
  loadServiceRecords,
  matchesServiceFilters,
  parseServiceFilters,
  serviceHistoryRecords,
  serviceHistoryStats,
  upcomingServiceTasks,
  type ServiceRecords,
  type ServiceRecordSource,
} from "./garage-service-history";

const today = "2026-06-01";
const scope = { groupId: "group", itemId: "item" };
const id = (number: number) => `00000000-0000-4000-8000-${String(number).padStart(12, "0")}`;
/** Day `index` before 2026, so that a larger index is older. */
const dayBefore = (index: number) => new Date(Date.UTC(2026, 0, 1 - index)).toISOString().slice(0, 10);

function visit(number: number, date: string, fields: Partial<ServiceVisit> = {}): ServiceVisit {
  return {
    id: id(number),
    entryId: `entry-${number}`,
    itemId: "item",
    title: `Visit ${number}`,
    date,
    payer: "current_owner",
    costKind: "unknown",
    currencyExponent: 2,
    lines: [],
    evidence: [],
    notes: "",
    revision: 1,
    ...fields,
  };
}

function event(number: number, dateFrom?: string, fields: Partial<HistoricalService> = {}): HistoricalService {
  return {
    id: id(number),
    itemId: "item",
    title: `Event ${number}`,
    dateFrom,
    dateTo: dateFrom,
    precision: dateFrom ? "day" : "unknown",
    confidence: "reported",
    provenance: "seller",
    payer: "unknown",
    costKind: "unknown",
    currencyExponent: 2,
    lines: [],
    evidence: [],
    notes: "",
    revision: 1,
    ...fields,
  };
}

function entry(
  key: string,
  completedDate: string,
  fields: Partial<MaintenanceEntryWithDetails> = {}
): MaintenanceEntryWithDetails {
  return {
    id: key,
    itemID: "item",
    itemName: "Car",
    name: key,
    description: "",
    completedDate,
    scheduledDate: "",
    cost: "0",
    countsAsSpend: false,
    legacyCostEligible: false,
    legacyCostOmitted: false,
    effectiveStatus: (completedDate ? "completed" : "scheduled") as MaintenanceEntryWithDetails["effectiveStatus"],
    timeZone: "UTC",
    today,
    ...fields,
  };
}

function visitEntry(row: ServiceVisit, fields: Partial<MaintenanceEntryWithDetails> = {}) {
  return entry(row.entryId, String(row.date), {
    name: row.title,
    serviceVisitId: row.id,
    providerId: row.providerId,
    serviceCost: {
      payer: row.payer,
      costKind: row.costKind,
      currency: row.currency,
      totalMinor: row.totalMinor,
    } as MaintenanceEntryWithDetails["serviceCost"],
    ...fields,
  });
}

/** Pages like the server: newest first, ids break ties, and a cursor must still exist. */
class Server implements ServiceRecordSource {
  requests: string[] = [];
  last: Record<string, unknown> | undefined;
  before: ((request: number, name: string) => void) | undefined;
  respond: ((request: number, name: string) => { status: number } | undefined) | undefined;
  constructor(
    public visits: ServiceVisit[] = [],
    public events: HistoricalService[] = []
  ) {}

  private page<T extends { id: string }>(rows: T[], day: (row: T) => string, cursor: unknown, limit: number) {
    if (cursor === FINISHED_SERVICE_HISTORY_CURSOR) return { rows: [] };
    const sorted = [...rows].sort((a, b) => day(b).localeCompare(day(a)) || a.id.localeCompare(b.id));
    const start = cursor ? sorted.findIndex(row => row.id === cursor) + 1 : 0;
    if (cursor && !start) return undefined;
    const page = sorted.slice(start, start + limit);
    return { rows: page, next: sorted.length > start + limit ? page.at(-1)!.id : undefined };
  }

  private answer(name: string) {
    this.requests.push(name);
    this.before?.(this.requests.length, name);
    return this.respond?.(this.requests.length, name);
  }

  history: ServiceRecordSource["history"] = async params => {
    const name = params.historicalCursor === FINISHED_SERVICE_HISTORY_CURSOR ? "visits" : "events";
    this.last = params;
    const failure = this.answer(name);
    const limit = Number(params.limit);
    const visits = this.page(this.visits, row => String(row.date), params.cursor, limit);
    const events = this.page(this.events, row => row.dateFrom ?? "", params.historicalCursor, limit);
    const data = {
      ...scope,
      currency: "USD",
      currencyExponent: 2,
      today,
      visits: visits?.rows,
      historical: events?.rows,
      nextVisit: visits?.next,
      nextHistorical: events?.next,
    };
    const status = failure?.status ?? (visits && events ? 200 : 404);
    return { error: status !== 200, status, data: data as never };
  };

  log: ServiceRecordSource["log"] = async () => {
    const failure = this.answer("log");
    return {
      error: !!failure,
      status: failure?.status ?? 200,
      data: this.visits.map(row => visitEntry(row)),
    };
  };

  reconcile(number: number) {
    const source = this.events.find(row => row.id === id(number))!;
    this.events = this.events.filter(row => row !== source);
    this.visits = [...this.visits, visit(number + 5000, source.dateFrom!, { sourceHistoryId: source.id })];
  }

  undo(number: number) {
    const row = this.visits.find(candidate => candidate.id === id(number))!;
    this.visits = this.visits.filter(candidate => candidate !== row);
    this.events = [...this.events, event(number + 6000, String(row.date))];
  }
}

const load = (server: ServiceRecordSource, signal?: AbortSignal) => loadServiceRecords(server, scope, signal);
const titles = (records?: ServiceRecords) => serviceHistoryRecords(records!, today).map(row => row.title);
const once = (server: Server, request: number, change: () => void) => {
  server.before = number => {
    if (number === request) change();
  };
};
const many = <T>(count: number, make: (number: number, day: string) => T) =>
  Array.from({ length: count }, (_, index) => make(index + 1, dayBefore(index)));

describe("loadServiceRecords", () => {
  test("reads one page of each kind, then the log", async () => {
    const server = new Server([visit(1, "2025-01-01")], [event(2, "2025-02-01")]);
    const records = await load(server);
    expect(server.requests).toEqual(["visits", "events", "log"]);
    expect(records).toMatchObject({ complete: true, currency: "USD", today });
    expect(titles(records)).toEqual(["Event 2", "Visit 1"]);
  });

  test.each([
    ["more visits", 230, 3],
    ["more events", 2, 150],
  ])("reads every page of unequal streams: %s", async (_, visits, events) => {
    const server = new Server(
      many(visits, visit),
      many(events, (number, day) => event(number + 1000, day))
    );
    const records = await load(server);
    expect(records?.complete).toBe(true);
    expect(new Set(titles(records)).size).toBe(visits + events);
    expect(titles(records)).toHaveLength(visits + events);
  });

  test.each([1, 2, 3])("a reconciliation before request %i is listed once, as a visit", async request => {
    const server = new Server([visit(1, "2025-01-01")], [event(2, "2025-02-01"), event(3)]);
    once(server, request, () => server.reconcile(2));
    const records = await load(server);
    expect(records?.complete).toBe(true);
    expect(titles(records)).toEqual(["Visit 5002", "Visit 1", "Event 3"]);
  });

  test.each([1, 2, 3])("an undone reconciliation before request %i is listed once, as evidence", async request => {
    const server = new Server([visit(1, "2025-01-01"), visit(2, "2025-02-01")], [event(3)]);
    once(server, request, () => server.undo(2));
    const records = await load(server);
    expect(records?.complete).toBe(true);
    expect(titles(records)).toEqual(["Event 6002", "Visit 1", "Event 3"]);
  });

  test.each([1, 2, 3, 4, 5, 6])("undoing the oldest of 101 visits before request %i loses nothing", async request => {
    const server = new Server(many(101, visit));
    once(server, request, () => server.undo(101));
    const records = await load(server);
    expect(records).toMatchObject({ complete: true });
    expect(titles(records)).toHaveLength(101);
    expect(titles(records).at(-1)).toBe("Event 6101");
  });

  test.each([1, 2, 3, 4, 5, 6])(
    "reconciling the oldest of 101 events before request %i loses nothing",
    async request => {
      const server = new Server([], many(101, event));
      once(server, request, () => server.reconcile(101));
      const records = await load(server);
      expect(records).toMatchObject({ complete: true });
      expect(titles(records)).toHaveLength(101);
      expect(titles(records).at(-1)).toBe("Visit 5101");
    }
  );

  test("entries of one day in another order are not a change", async () => {
    const server = new Server([visit(1001, "2025-01-01"), visit(1002, "2025-01-01")], many(101, event));
    let reads = 0;
    const records = await load({
      history: server.history,
      log: async () => {
        const answer = await server.log();
        return { ...answer, data: reads++ % 2 ? [...answer.data].reverse() : answer.data };
      },
    });
    expect(records?.complete).toBe(true);
    expect(reads).toBe(2);
  });

  test("an event moved above the cursor between pages is read again", async () => {
    const server = new Server([], many(101, event));
    once(server, 3, () => {
      server.events = server.events.map(row =>
        row.id === id(101) ? event(101, "2026-02-01", { revision: 2, title: "Moved" }) : row
      );
    });
    const records = await load(server);
    expect(records?.complete).toBe(true);
    expect(titles(records)).toHaveLength(101);
    expect(titles(records)[0]).toBe("Moved");
  });

  test("a changed date of the cursor's own record is read again", async () => {
    const server = new Server([], many(150, event));
    once(server, 3, () => {
      server.events = server.events.map(row => (row.id === id(100) ? event(100, "2001-01-01", { revision: 2 }) : row));
    });
    const records = await load(server);
    expect(records?.complete).toBe(true);
    expect(titles(records)).toHaveLength(150);
    expect(titles(records).at(-1)).toBe("Event 100");
  });

  test("a deleted cursor starts again", async () => {
    const server = new Server([], many(150, event));
    once(server, 3, () => {
      server.events = server.events.filter(row => row.id !== id(100));
    });
    const records = await load(server);
    expect(records?.complete).toBe(true);
    expect(titles(records)).toHaveLength(149);
  });

  test("a visit edited between the requests is published in one version", async () => {
    const server = new Server([visit(1, "2025-01-01")]);
    once(server, 3, () => {
      server.visits = [visit(1, "2025-03-01", { title: "Edited", revision: 2 })];
    });
    const records = await load(server);
    expect(records).toMatchObject({ complete: true, visits: [{ title: "Edited", date: "2025-03-01" }] });
    expect(records?.log).toMatchObject([{ name: "Edited", completedDate: "2025-03-01" }]);
  });

  test("a store that never settles is not called complete", async () => {
    const server = new Server([visit(1, "2025-01-01")]);
    server.before = (request, name) => {
      if (name === "log") server.visits = [visit(1, "2025-01-01", { title: `Edit ${request}` })];
    };
    expect(await load(server)).toMatchObject({ complete: false });
    expect(server.requests.length).toBeLessThanOrEqual(15);
  });

  test("a failed later page keeps what was read and says so", async () => {
    const server = new Server([], many(101, event));
    server.respond = request => (request === 3 ? { status: 503 } : undefined);
    const records = await load(server);
    expect(records?.complete).toBe(false);
    expect(records?.historical).toHaveLength(100);
  });

  test("a reconciliation during a load whose later page fails is still listed once", async () => {
    const server = new Server([], many(102, event));
    once(server, 3, () => server.reconcile(1));
    server.respond = (_, name) => {
      const second = name === "events" && server.last?.historicalCursor;
      return second ? { status: 503 } : undefined;
    };
    const records = await load(server);
    expect(records?.complete).toBe(false);
    expect(titles(records).filter(title => ["Event 1", "Visit 5001"].includes(title))).toEqual(["Visit 5001"]);
    expect(records!.historical.length).toBeGreaterThan(90);
  });

  test("evidence is left out while the visits it may belong to are unknown", async () => {
    const server = new Server(
      many(101, (number, day) => visit(number + 200, day)),
      [event(1, "2025-02-01")]
    );
    once(server, 4, () => server.reconcile(1));
    server.respond = (_, name) => (name === "visits" && server.last?.cursor ? { status: 503 } : undefined);
    const records = await load(server);
    expect(records).toMatchObject({ complete: false, historical: [] });
    expect(titles(records)).toHaveLength(102);
  });

  test("nothing is published without the log", async () => {
    const server = new Server([visit(1, "2025-01-01")]);
    server.respond = (_, name) => (name === "log" ? { status: 500 } : undefined);
    expect(await load(server)).toBeUndefined();
    // The client reads a response that is cut short as an empty object.
    server.respond = undefined;
    server.log = async () => ({ error: false, status: 200, data: {} as never });
    expect(await load(server)).toBeUndefined();
  });

  test("a repeated cursor and another item's page are failures", async () => {
    const server = new Server([], many(101, event));
    const { history } = server;
    const repeated: ServiceRecordSource = {
      log: server.log,
      history: async params => {
        const result = await history(params);
        return { ...result, data: { ...result.data, nextHistorical: params.cursor && id(1) } as never };
      },
    };
    expect((await load(repeated))?.complete).toBe(false);
    const foreign: ServiceRecordSource = {
      log: server.log,
      history: async params => {
        const result = await history(params);
        return { ...result, data: { ...result.data, itemId: "other" } as never };
      },
    };
    expect(await load(foreign)).toMatchObject({ complete: false, historical: [] });
  });

  test.each(["history", "log"] as const)("a cached %s is not a current answer", async cached => {
    const server = new Server([visit(1, "2025-01-01")]);
    const read = server[cached] as (...args: never[]) => Promise<object>;
    const stale = {
      history: server.history,
      log: server.log,
      [cached]: async (...args: never[]) => ({
        ...(await read(...args)),
        fromCache: true,
      }),
    };
    expect((await load(stale))?.complete ?? false).toBe(false);
  });

  test("an aborted load publishes nothing", async () => {
    const abort = new AbortController();
    const server = new Server([visit(1, "2025-01-01")]);
    once(server, 2, () => abort.abort());
    expect(await load(server, abort.signal)).toBeUndefined();
  });
});

function records(fields: Partial<ServiceRecords>): ServiceRecords {
  return {
    log: [],
    visits: [],
    historical: [],
    currency: "USD",
    currencyExponent: 2,
    today,
    complete: true,
    ...fields,
  };
}

describe("serviceHistoryRecords", () => {
  test("interleaves both kinds, newest first, with unknown dates last", () => {
    const oil = visit(5, "2025-05-01");
    const list = serviceHistoryRecords(
      records({
        visits: [oil],
        log: [visitEntry(oil), entry("wash", "2024-01-01"), entry("todo", "", { scheduledDate: "2026-07-01" })],
        historical: [
          event(1, undefined, { title: "undated" }),
          event(2, "2024-08-01", { title: "month", dateTo: "2024-08-31", precision: "month" }),
          event(4, "2025-05-01", { title: "same day" }),
        ],
      }),
      today
    );
    expect(list.map(row => [row.kind, row.title])).toEqual([
      ["evidence", "same day"],
      ["visit", "Visit 5"],
      ["evidence", "month"],
      ["entry", "wash"],
      ["evidence", "undated"],
    ]);
  });

  test("reconciled evidence is only its visit", () => {
    const row = visit(1, "2025-01-01", { sourceHistoryId: id(2) });
    const list = serviceHistoryRecords(
      records({
        visits: [row],
        log: [visitEntry(row)],
        historical: [event(2, "2025-01-01"), event(3, "2025-01-01", { reconciledVisitId: id(9) })],
      }),
      today
    );
    expect(list).toHaveLength(1);
    expect(list[0]).toMatchObject({ kind: "visit", visit: { sourceHistoryId: id(2) } });
  });

  test("open tasks come soonest first and undated ones last", () => {
    const log = [
      entry("undated", ""),
      entry("later", "", { scheduledDate: "2026-09-01" }),
      entry("overdue", "", { scheduledDate: "2026-01-01" }),
      entry("done", "2026-01-01"),
    ];
    expect(upcomingServiceTasks(log, today).map(row => row.id)).toEqual(["overdue", "later", "undated"]);
  });
});

describe("filters", () => {
  const provider = id(77);
  const line = { operationKey: "engine_oil.replace" } as ServiceVisit["lines"][number];
  const reading = (value: string, unit: string) =>
    ({ value, unit, id: "r", meterId: "m", dimension: "distance" }) as ServiceVisit["reading"];
  const one = (row: ServiceVisit) =>
    serviceHistoryRecords(records({ visits: [row], log: [visitEntry(row)] }), today)[0]!;
  const evidence = (row: HistoricalService) => serviceHistoryRecords(records({ historical: [row] }), today)[0]!;
  const matches = (record: ReturnType<typeof one>, draft: Record<string, string>) =>
    matchesServiceFilters(record, parseServiceFilters(draft)!);

  test("trims, drops empty values and refuses invalid ones", () => {
    expect(parseServiceFilters({ operation: " a ", dateFrom: "", providerId: provider.toUpperCase() })).toEqual({
      operation: "a",
      providerId: provider,
    });
    for (const draft of [
      { mileageMin: "many" },
      { mileageMax: "-1" },
      { mileageMin: "1.1234567" },
      { mileageMin: "20", mileageMax: "10" },
      { providerId: "Garage" },
      { providerId: "00000000-0000-0000-0000-000000000000" },
      { dateTo: "0099-12-31" },
      { dateFrom: "12025-01-01" },
      { dateFrom: "2025-02-01", dateTo: "2025-01-01" },
    ] as Record<string, string>[])
      expect(parseServiceFilters(draft)).toBeUndefined();
  });

  test("operation and provider apply to both kinds, and a plain task has neither", () => {
    const fields = { lines: [line], providerId: provider };
    const task = serviceHistoryRecords(records({ log: [entry("task", "2025-01-01")] }), today)[0]!;
    for (const draft of [{ operation: "engine_oil.replace" }, { providerId: provider }] as Record<string, string>[]) {
      expect(matches(one(visit(1, "2025-01-01", fields)), draft)).toBe(true);
      expect(matches(evidence(event(1, "2025-01-01", fields)), draft)).toBe(true);
      expect(matches(task, draft)).toBe(false);
      expect(matches(evidence(event(1, "2025-01-01")), draft)).toBe(false);
    }
  });

  test("date bounds are inclusive, approximate dates overlap, and an unknown date matches none", () => {
    const record = one(visit(1, "2025-03-15"));
    expect(matches(record, { dateFrom: "2025-03-15", dateTo: "2025-03-15" })).toBe(true);
    expect(matches(record, { dateFrom: "2025-03-16" })).toBe(false);
    expect(matches(record, { dateTo: "2025-03-14" })).toBe(false);
    const month = evidence(event(1, "2024-08-01", { dateTo: "2024-08-31", precision: "month" }));
    expect(matches(month, { dateFrom: "2024-08-20" })).toBe(true);
    expect(matches(month, { dateTo: "2024-08-01" })).toBe(true);
    expect(matches(month, { dateFrom: "2024-09-01" })).toBe(false);
    expect(matches(evidence(event(1)), { dateFrom: "1900-01-01" })).toBe(false);
    expect(matches(evidence(event(1)), { dateTo: "2100-01-01" })).toBe(false);
  });

  test("miles compare exactly with kilometres, and other readings match none", () => {
    const miles = one(visit(1, "2025-01-01", { reading: reading("1000", "mi") }));
    expect(matches(miles, { mileageMin: "1000", mileageMax: "1000" })).toBe(true);
    expect(matches(miles, { mileageMin: "1000.000001" })).toBe(false);
    const kilometres = evidence(event(1, "2025-01-01", { reportedReading: "1609.344", readingUnit: "km" }));
    expect(matches(kilometres, { mileageMin: "1000", mileageMax: "1000" })).toBe(true);
    expect(matches(kilometres, { mileageMax: "999.999999" })).toBe(false);
    expect(matches(one(visit(1, "2025-01-01", { reading: reading("1000", "h") })), { mileageMin: "0" })).toBe(false);
    expect(matches(one(visit(1, "2025-01-01")), { mileageMin: "0" })).toBe(false);
  });
});

test("sorts and filters a visit before the year 1000 by its date", () => {
  const visits = [visit(1, "0999-06-01")];
  const effectiveStatus = MaintenanceFilterStatus.MaintenanceFilterStatusCompleted;
  const log = [entry("old", "0999-06-01", { serviceVisitId: id(1), effectiveStatus, today })];
  const list = serviceHistoryRecords(records({ log, visits, historical: [event(2, "0900-01-01")] }), today);
  expect(list.map(record => record.day)).toEqual(["0999-06-01", "0900-01-01"]);
  expect(list.filter(record => matchesServiceFilters(record, { dateTo: "2025-12-31" }))).toHaveLength(2);
});

describe("serviceHistoryStats", () => {
  const paid = (key: string, day: string, amount: number) =>
    entry(key, day, { countsAsSpend: true, spendAmount: amount });
  const stats = (fields: Partial<ServiceRecords>, decimals = 8) =>
    serviceHistoryStats(serviceHistoryRecords(records(fields), today), "USD", today, decimals);
  const priced = (number: number, day: string | undefined, fields: Partial<HistoricalService> = {}) =>
    event(number, day, { payer: "current_owner", costKind: "actual", currency: "usd", totalMinor: 5000, ...fields });

  test("counts both kinds, and an unknown cost is not zero", () => {
    expect(stats({ log: [entry("a", "2025-01-01")], historical: [event(1), event(2)] })).toEqual({
      records: 3,
      completed: 1,
      evidence: 2,
      priced: 0,
      total: null,
      average: null,
    });
  });

  test("adds only evidence with a known cost that the owner paid", () => {
    const result = stats({
      log: [paid("a", "2025-01-01", 100)],
      historical: [
        priced(1, "2024-01-01"),
        priced(2, "2024-01-01", { payer: "previous_owner" }),
        priced(3, "2024-01-01", { payer: "unknown" }),
        priced(4, "2024-01-01", { costKind: "estimate" }),
        priced(5, "2024-01-01", { currency: "eur" }),
        priced(6, "2024-01-01", { costKind: "no_charge", totalMinor: 0 }),
        priced(7, "2026-06-02"),
      ],
    });
    expect(result).toMatchObject({ records: 8, priced: 3, total: 150 });
  });

  test.each([
    [[1.004999999], 1, null],
    [[1.005], 1.01, null],
    [[99999999.99, 1.004999999], 100000000.99, null],
    [[1, 1, 1.01499999], 3.01, 1],
    [[-1, -1, -1.015], -3.02, -1.01],
  ])("rounds once, to the decimals of the currency: %j", (costs, total, average) => {
    const log = costs.map((cost, index) => paid(String(index), `2025-0${index + 1}-01`, cost));
    expect(stats({ log }, 2)).toMatchObject({ total, average });
  });

  test("averages only from three months with a known cost", () => {
    const two = [paid("a", "2025-01-01", 100), paid("b", "2025-02-01", 200), paid("c", "2025-02-11", 30)];
    expect(stats({ log: two }).average).toBeNull();
    expect(stats({ log: two, historical: [priced(1, "2024-01-05")] }).average).toBeCloseTo(380 / 3);
    // A year or an unknown date has no month to average over.
    const vague = [priced(1, "2024-01-01", { dateTo: "2024-12-31", precision: "year" }), priced(2, undefined)];
    expect(stats({ log: two, historical: vague })).toMatchObject({ total: 430, average: null });
  });

  test.each([
    [[10.2, 21.9, 1.3, 6.9], 40.3, 10.075],
    [[1e9, 1e9, 4000000000.01, 1000000000.01], 7000000000.02, 1750000000.005],
    [[1e22, 0.1, 0.2, 0], 1e22, 2.5e21],
    [[-0.01, 0, 0, 0], -0.01, -0.0025],
    [[-100.5, 20.25, 0.25, 0], -80, -20],
  ])("the order of the records does not change the sums: %j", (costs, total, average) => {
    const inOrder = (month: (index: number) => number) =>
      costs.map((cost, index) => paid(String(index), `2025-0${month(index)}-01`, cost));
    for (const log of [inOrder(index => index + 1), inOrder(index => 4 - index)])
      expect(stats({ log })).toMatchObject({ total, average });
  });
});
