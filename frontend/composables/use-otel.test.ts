import { SpanKind, SpanStatusCode } from "@opentelemetry/api";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { computed } from "vue";
import { useOTel } from "./use-otel";

const { startSpan, withSpan } = vi.hoisted(() => ({ startSpan: vi.fn(), withSpan: vi.fn() }));
vi.mock("../lib/otel", () => ({
  startSpan,
  withSpan,
  getCurrentTraceContext: vi.fn(),
  isOTelInitialized: vi.fn(),
}));

beforeEach(() => {
  vi.stubGlobal("computed", computed);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

it("provides real no-op spans and preserves callback results and failures when disabled", async () => {
  vi.stubGlobal("useNuxtApp", () => ({ $otelEnabled: false }));
  const otel = useOTel();
  expect(
    await otel.traced("operation", span => {
      span.setAttribute("key", "value").addEvent("event").setStatus({ code: SpanStatusCode.OK }).updateName("done");
      span.recordException("fixture");
      expect(span.isRecording()).toBe(false);
      return 42;
    })
  ).toBe(42);
  await expect(otel.traced("failure", () => Promise.reject(new Error("fixture")))).rejects.toThrow("fixture");
  for (const trace of [otel.trace("manual"), otel.tracePage("Home")]) {
    expect(trace.span.setAttribute("key", "value")).toBe(trace.span);
    expect(trace.span.isRecording()).toBe(false);
    expect(() => trace.end()).not.toThrow();
  }
  expect(startSpan).not.toHaveBeenCalled();
  expect(withSpan).not.toHaveBeenCalled();
});

it("continues to pass named page metadata and traced callbacks to the enabled tracer", async () => {
  vi.stubGlobal("useNuxtApp", () => ({ $otelEnabled: true }));
  const otel = useOTel();
  otel.tracePage("Home", { "page.section": "Inventory" });
  expect(startSpan).toHaveBeenCalledWith("page:Home", {
    kind: SpanKind.INTERNAL,
    attributes: { "page.name": "Home", "page.section": "Inventory" },
  });
  const operation = () => 42;
  withSpan.mockResolvedValueOnce(42);
  await expect(otel.traced("operation", operation)).resolves.toBe(42);
  expect(withSpan).toHaveBeenCalledWith("operation", operation, undefined);
});
