import { randomUUID } from "node:crypto";
import { expect, type APIRequestContext, type Page } from "@playwright/test";
import type { EntityOut } from "../../lib/api/types/data-contracts";
import { setSessionCookies } from "./session";

/** An account of its own, signed in, with a way to add records to it. */
export async function signIn(page: Page, request: APIRequestContext) {
  const email = `fixture-${randomUUID()}@example.test`;
  const password = "fixture account password";
  await expect(async () => {
    const data = { name: "Fixture", email, password, token: "" };
    expect((await request.post("/api/v1/users/register", { data })).status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", { data: { username: email, password, stayLoggedIn: false } });
  const session = (await login.json()) as { token: string; attachmentToken: string };
  await setSessionCookies(page, session);
  const headers = { Authorization: session.token };
  async function call<T>(method: "get" | "post" | "put", path: string, data?: unknown): Promise<T> {
    const response = await request[method](`/api/v1${path}`, { headers, data });
    expect(response.ok(), `${method} ${path}: ${response.status()}`).toBe(true);
    return (await response.json()) as T;
  }
  const types = await call<{ id: string; isLocation: boolean }[]>("get", "/entity-types");
  const typeId = (isLocation: boolean) => types.find(type => type.isLocation === isLocation)!.id;
  return {
    call,
    headers,
    get: (id: string) => call<EntityOut>("get", `/entities/${id}`),
    location: async (name: string, parentId?: string) =>
      (await call<EntityOut>("post", "/entities", { name, quantity: 1, entityTypeId: typeId(true), parentId })).id,
    item: async (name: string, parentId: string, tagIds: string[] = []) =>
      (await call<EntityOut>("post", "/entities", { name, quantity: 1, entityTypeId: typeId(false), parentId, tagIds }))
        .id,
    tag: async (name: string, parentId?: string) =>
      (await call<{ id: string }>("post", "/tags", { name, description: "", color: "", parentId })).id,
  };
}

export type Account = Awaited<ReturnType<typeof signIn>>;

/** Changes a stored record the way the edit form does. */
export async function change(account: Account, id: string, values: Record<string, unknown>) {
  const stored = await account.get(id);
  await account.call("put", `/entities/${id}`, {
    ...stored,
    entityTypeId: stored.entityType!.id,
    parentId: stored.parent?.id ?? null,
    tagIds: stored.tags.map(tag => tag.id),
    ...values,
  });
}

/** The list of collections is read again when the sidebar comes back. An open dialog does not matter. */
export async function reloadCollections(page: Page) {
  const selector = page.locator('[role="combobox"][aria-label="Select collection"]');
  const size = page.viewportSize()!;
  await expect(selector).toHaveCount(1);
  await page.setViewportSize({ width: 600, height: size.height });
  await expect(selector).toHaveCount(0);
  await page.setViewportSize(size);
}
