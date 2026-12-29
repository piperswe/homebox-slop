import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { createMemoryHistory, createRouter, type Router } from "vue-router";
import { consumeOIDCReturn, rememberOIDCReturn } from "./oidc-return";

let router: Router;

beforeEach(() => {
  const values = new Map<string, string>();
  vi.stubGlobal("sessionStorage", {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => void values.set(key, value),
    removeItem: (key: string) => void values.delete(key),
  });
  vi.stubGlobal("window", { location: { origin: "https://homebox.invalid" } });
  const component = { render: () => null };
  router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/item/:id", component },
      { path: "/:slug(.*)*", component, meta: { notFound: true } },
    ],
  });
});

afterEach(() => vi.unstubAllGlobals());

test("returns to a page the app has", () => {
  rememberOIDCReturn(router, "/", "/item/1?tab=files");
  expect(consumeOIDCReturn(router, "/")).toBe("/item/1?tab=files");
});

test("does not return to the page not found page, which matches every address", () => {
  rememberOIDCReturn(router, "/", "/no/such/page");
  expect(consumeOIDCReturn(router, "/")).toBeNull();
});
