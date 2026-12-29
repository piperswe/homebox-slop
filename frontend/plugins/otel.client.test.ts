import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest";
import { PublicApi } from "../lib/api/public";
import { Requests } from "../lib/requests";

const { initializeOTel } = vi.hoisted(() => ({ initializeOTel: vi.fn() }));
vi.mock("../lib/otel", () => ({ initializeOTel }));
vi.mock("../composables/use-api", () => ({ usePublicApi: () => new PublicApi(new Requests("")) }));

let run: typeof import("./otel.client").default;
beforeAll(async () => {
  vi.stubGlobal("defineNuxtPlugin", (setup: unknown) => setup);
  run = (await import("./otel.client")).default;
});

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("useRuntimeConfig", () => ({ public: {} }));
  vi.stubGlobal("navigator", { onLine: true });
  vi.stubGlobal("sessionStorage", { getItem: () => "1" });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

const start = () => run({} as Parameters<typeof run>[0]);
const telemetry = true;
const status = () => Response.json({ telemetry: { enabled: telemetry } });

it("uses fresh server status even if the previous session recorded an outage", async () => {
  const request = vi.fn(async () => status());
  vi.stubGlobal("fetch", request);
  expect(await start()).toMatchObject({ provide: { otelEnabled: true } });
  expect(request).toHaveBeenCalledWith(
    "/api/v1/status",
    expect.objectContaining({ cache: "no-store", signal: expect.any(AbortSignal) })
  );
  expect(initializeOTel).toHaveBeenCalledWith(expect.objectContaining({ useBackendProxy: true }));
  expect(vi.getTimerCount()).toBe(0);
});

it("skips the request when the browser is offline", async () => {
  vi.stubGlobal("navigator", { onLine: false });
  const request = vi.fn();
  vi.stubGlobal("fetch", request);
  expect(await start()).toMatchObject({ provide: { otelEnabled: false } });
  expect(request).not.toHaveBeenCalled();
  expect(initializeOTel).not.toHaveBeenCalled();
});

it.each([
  [true, { status: 503 }],
  [true, { headers: { "X-HB-Cache": "hit" } }],
  ["true", {}],
  [false, {}],
] as const)("ignores invalid activation evidence %j with response options %j", async (enabled, options) => {
  vi.stubGlobal("fetch", async () => Response.json({ telemetry: { enabled } }, options));
  expect(await start()).toMatchObject({ provide: { otelEnabled: false } });
  expect(initializeOTel).not.toHaveBeenCalled();
  expect(vi.getTimerCount()).toBe(0);
});

it.each(["headers", "body"])("aborts a hung response waiting for %s", async stage => {
  let observed: AbortSignal | null | undefined;
  vi.stubGlobal("fetch", (_url: string, options: RequestInit) => {
    observed = options.signal;
    const signal = options.signal!;
    if (stage === "headers") {
      return new Promise<Response>((_, reject) => {
        signal.addEventListener("abort", () => reject(signal.reason), { once: true });
      });
    }
    const body = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode('{"telemetry":'));
        signal.addEventListener("abort", () => controller.error(signal.reason), { once: true });
      },
    });
    return Promise.resolve(new Response(body, { headers: { "Content-Type": "application/json" } }));
  });
  const result = start();
  await vi.advanceTimersByTimeAsync(2999);
  expect(observed?.aborted).toBe(false);
  await vi.advanceTimersByTimeAsync(1);
  expect(observed?.aborted).toBe(true);
  expect(await result).toMatchObject({ provide: { otelEnabled: false } });
  expect(initializeOTel).not.toHaveBeenCalled();
  expect(vi.getTimerCount()).toBe(0);
});
