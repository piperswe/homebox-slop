import { expect, test, vi } from "vitest";
import { overrideParts } from "../base";
import { ReceiptsAPI } from "./receipts";
import type { Requests } from "~~/lib/requests";

test("parser availability is scoped to the current collection and never cached", () => {
  overrideParts("http://localhost.com", "/api/v1", "/homebox/");
  const get = vi.fn();
  const signal = new AbortController().signal;
  new ReceiptsAPI({ get } as unknown as Requests).status("collection", signal);
  expect(get).toHaveBeenCalledWith({
    url: "/homebox/api/v1/receipts/status",
    headers: { "X-Tenant": "collection" },
    cache: "no-store",
    signal,
  });
});
