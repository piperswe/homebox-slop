import { beforeEach, describe, expect, it, vi } from "vitest";
import { overrideParts } from "../base";
import type { CaptureConfirmation, CaptureRun } from "../types/data-contracts";
import { GarageAPI } from "./garage";
import type { Requests } from "~~/lib/requests";
import { isGarageRequest } from "~~/lib/offline/garage";

describe("Garage capture client", () => {
  beforeEach(() => {
    overrideParts("http://localhost.com", "/api/v1", "/homebox/");
  });

  it("sends the exact reviewed destination and pages under the selected collection", () => {
    const post = vi.fn();
    const api = new GarageAPI({ post } as unknown as Requests);
    const signal = new AbortController().signal;
    const body: CaptureRun = {
      attachmentId: "source",
      model: "openai/gpt-4.1-mini",
      provider: "openrouter",
      pages: [2],
      task: "invoice",
      token: "preview-token",
      consent: true,
    };
    api.capturePrepare("collection", "vehicle", body, signal);
    expect(post).toHaveBeenCalledWith({
      url: "/homebox/api/v1/entities/vehicle/capture",
      headers: { "X-Tenant": "collection" },
      body,
      signal,
    });
  });

  it("keeps draft data out of the offline cache and retains the confirmation key", () => {
    const post = vi.fn();
    const api = new GarageAPI({ post } as unknown as Requests);
    const body: CaptureConfirmation = {
      requestKey: "retry-key",
      reviewed: true,
      decisions: [{ row: 0, reading: { rawValue: "123", unit: "km", at: { date: "2025-01-02", order: 1 } } }],
    };
    api.captureConfirm("collection", "vehicle", "reviewed", body);
    api.captureConfirm("collection", "vehicle", "reviewed", body);
    const url = "/homebox/api/v1/entities/vehicle/capture/reviewed/confirm";
    expect(post.mock.calls.map(([init]) => init)).toEqual([
      { url, body, headers: { "X-Tenant": "collection" }, signal: undefined },
      { url, body, headers: { "X-Tenant": "collection" }, signal: undefined },
    ]);
    expect(
      isGarageRequest({ url: new URL("/homebox/api/v1/entities/vehicle/capture/reviewed", "http://example.test") })
    ).toBe(true);
  });
});
