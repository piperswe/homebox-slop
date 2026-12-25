import { expect, test } from "vitest";
import { isApiRequest } from "../offline/sw-plugins";

const cached = (path: string) => {
  const url = new URL(path, "https://host");
  return isApiRequest({ url, request: new Request(url) });
};

test("the coverage report is never answered from the service worker cache", () => {
  expect(cached("/api/v1/coverage")).toBe(false);
  expect(cached("/homebox/api/v1/coverage")).toBe(false);
  expect(cached("/api/v1/entities?page=1")).toBe(true);
  expect(cached("/api/v1/status?_probe=1")).toBe(false);
});
