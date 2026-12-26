import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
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

  it("purges older cached capture drafts and retains ordinary offline inventory", async () => {
    const base = "https://homebox.test/homebox/api/v1/entities";
    const inventory = `${base}/vehicle`;
    const attachment = `${base}/vehicle/attachments/photo`;
    const entries = new Map([
      ["old-runtime", new Set([inventory, `${base}/vehicle/capture`])],
      ["other-runtime", new Set([attachment, `${base}/vehicle/capture/draft?source=example`])],
    ]);
    const addEventListener = vi.fn();
    const script = readFileSync(new URL("../../../public/garage-cache-upgrade.js", import.meta.url), "utf8");
    runInNewContext(script, {
      URL,
      ServiceWorkerGlobalScope: { [Symbol.hasInstance]: () => true },
      addEventListener,
      caches: {
        keys: async () => [...entries.keys()],
        open: async (name: string) => {
          const cached = entries.get(name);
          if (!cached) throw new Error(`Unexpected cache ${name}`);
          return {
            keys: async () => [...cached].map(url => ({ url })),
            delete: async ({ url }: { url: string }) => cached.delete(url),
          };
        },
      },
    });
    expect(addEventListener).toHaveBeenCalledExactlyOnceWith("activate", expect.any(Function));
    const activate = addEventListener.mock.calls[0]?.[1];
    const waitUntil = vi.fn();
    activate({ waitUntil });
    expect(waitUntil).toHaveBeenCalledTimes(1);
    await waitUntil.mock.calls[0]?.[0];
    expect(entries).toEqual(
      new Map([
        ["old-runtime", new Set([inventory])],
        ["other-runtime", new Set([attachment])],
      ])
    );
  });
});
