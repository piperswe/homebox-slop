import { afterEach, describe, expect, test, vi } from "vitest";
import { BackupsAPI } from "../api/classes/backups";
import { ItemMaintenanceAPI } from "../api/classes/items";
import { MaintenanceAPI } from "../api/classes/maintenance";
import { GroupApi } from "../api/classes/group";
import { configureRequestHooks, Requests, type Exchange } from "./requests";

afterEach(() => {
  configureRequestHooks(null);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function listening() {
  const seen: Exchange[] = [];
  const requests = new Requests("", "secret-token");
  requests.addExchangeListener(x => seen.push(x));
  return { requests, seen };
}

describe("exchange listeners", () => {
  test("see the method, URL, duration and response", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("{}", { headers: { "Content-Type": "application/json" } }))
    );
    const { requests, seen } = listening();
    await requests.post({ url: "/api/v1/users/login", body: { password: "hunter2" } });

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({ method: "POST", url: "/api/v1/users/login" });
    expect(seen[0]?.response?.status).toBe(200);
    expect(seen[0]?.durationMs).toBeGreaterThanOrEqual(0);
    expect(Object.keys(seen[0]!).sort()).toEqual(["durationMs", "method", "response", "url"]);
  });

  test("see a request that never got a response, and the caller gets an error result", async () => {
    const failure = new TypeError("Failed to fetch");
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => Promise.reject(failure))
    );
    const { requests, seen } = listening();

    await expect(requests.get({ url: "/x" })).resolves.toMatchObject({ status: 0, error: true, networkError: true });
    expect(seen[0]?.error).toBe(failure);
    expect(seen[0]?.response).toBeUndefined();
  });

  test("cannot break a request by throwing", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(null, { status: 204 }))
    );
    vi.spyOn(console, "error").mockImplementation(() => {});
    const requests = new Requests("");
    requests.addExchangeListener(() => {
      throw new Error("listener");
    });

    await expect(requests.get({ url: "/x" })).resolves.toMatchObject({ status: 204 });
  });
});

describe("tenant headers", () => {
  test("sends one explicit tenant for group reads, JSON settings and multipart restore", async () => {
    const sent: Request[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init: RequestInit) => {
        sent.push(new Request("http://homebox.test" + url, init));
        return new Response(null, { status: 204 });
      })
    );
    const hooks = {
      isExempt: () => false,
      refuseWrite: vi.fn(async () => false),
      getHeaders: () => ({ "X-HB-Owner": "owner", "X-HB-Network-Only": "1" }),
      uploadStarted: vi.fn(),
      uploadFinished: vi.fn(),
      networkError: vi.fn(),
      response: vi.fn(),
    };
    configureRequestHooks(hooks);
    const requests = new Requests("", "session-token", { "x-tEnAnT": "stale" });
    const groups = new GroupApi(requests);
    const backups = new BackupsAPI(requests);
    const update = { name: "Garage", currency: "USD", garage: { enabled: true, timeZone: "UTC" } };

    await groups.get("current");
    await groups.update(update, "current");
    await backups.importZip(new Blob(["archive"]), "USD", "current");
    await requests.get({ url: "/mixed-case", headers: { "x-TeNaNt": "current", authorization: "ignored" } });
    await groups.get();
    await groups.update(update);

    for (const request of sent.slice(0, 4)) {
      expect([...request.headers].filter(([name]) => name === "x-tenant")).toEqual([["x-tenant", "current"]]);
      expect(request.headers.get("Authorization")).toBe("session-token");
    }
    expect(sent.slice(4).map(request => request.headers.get("X-Tenant"))).toEqual(["stale", "stale"]);
    expect(sent[0]?.headers.get("X-HB-Owner")).toBe("owner");
    expect(sent[0]?.headers.get("X-HB-Network-Only")).toBe("1");
    expect(await sent[1]?.json()).toEqual(update);
    const form = await sent[2]?.formData();
    expect(form?.get("confirmedCurrency")).toBe("USD");
    expect(await (form?.get("file") as File).text()).toBe("archive");
    expect(hooks.uploadStarted).toHaveBeenCalledOnce();
    expect(hooks.uploadFinished).toHaveBeenCalledOnce();
  });

  test("does not send a settings request canceled while the offline guard waits", async () => {
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    let release!: (value: boolean) => void;
    const guard = new Promise<boolean>(resolve => (release = resolve));
    configureRequestHooks({
      isExempt: () => false,
      refuseWrite: () => guard,
      getHeaders: () => ({}),
      uploadStarted: vi.fn(),
      uploadFinished: vi.fn(),
      networkError: vi.fn(),
      response: vi.fn(),
    });
    const scope = new AbortController();
    const groups = new GroupApi(new Requests(""));
    const requests = new Requests("");
    const update = {
      name: "Changed maintenance",
      scheduledDate: "2025-01-01",
      completedDate: "",
      description: "",
      cost: "2.50",
    };
    const writes = [
      groups.update({ name: "Garage", currency: "USD" }, "former", scope.signal),
      new ItemMaintenanceAPI(requests).create("item", update, "former", scope.signal),
      new MaintenanceAPI(requests).update("entry", update, "former", scope.signal),
    ];
    const expectations = writes.map(sending => expect(sending).rejects.toMatchObject({ name: "AbortError" }));
    scope.abort();
    release(false);
    await Promise.all(expectations);
    expect(fetch).not.toHaveBeenCalled();
  });
});

test("a client bound to an older account cannot send or return data", async () => {
  let current = true;
  const fetcher = vi.fn(async () => {
    current = false;
    return new Response(JSON.stringify({ private: "old account" }), {
      headers: { "Content-Type": "application/json" },
    });
  });
  vi.stubGlobal("fetch", fetcher);
  const requests = new Requests("", "", {}, () => current);
  const result = await requests.get({ url: "/api/v1/tags" });
  expect(result).toMatchObject({ refused: true, error: true, data: {} });
  await expect(requests.post({ url: "/api/v1/tags", body: { name: "must not send" } })).resolves.toMatchObject({
    refused: true,
  });
  expect(fetcher).toHaveBeenCalledTimes(1);
});
