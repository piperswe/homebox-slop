import { expect, it, vi } from "vitest";
import { overrideParts } from "@@/lib/api/base";
import { NotifiersAPI } from "~/lib/api/classes/notifiers";
import type { Requests } from "~/lib/requests";

it("normalizes an empty notifier URL without changing the submitted draft", () => {
  overrideParts("http://localhost.com", "/api/v1", "/homebox/");
  const put = vi.fn();
  const api = new NotifiersAPI({ put } as unknown as Requests);
  const fields = { name: "Renamed", isActive: true };
  const draft = Object.freeze({ ...fields, url: "" });
  api.update("notifier", draft);
  api.update("notifier", fields);
  api.update("notifier", { ...fields, url: null });
  expect(draft.url).toBe("");
  expect(put.mock.calls.map(([request]) => request.body)).toEqual([
    { ...fields, url: null },
    fields,
    { ...fields, url: null },
  ]);
});
