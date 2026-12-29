import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { computed, effectScope, nextTick, reactive, ref, toValue, watch, type MaybeRefOrGetter } from "vue";
import { useLabelTemplate, useLabelTemplateActions, useLabelTemplates } from "./use-label-templates";

// Model Nuxt's reactive-key carry-over explicitly: its new async-data entry
// can initially contain the prior key's data until the new request settles.
function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(r => (resolve = r));
  return { promise, resolve };
}

const auth = reactive({
  token: true,
  sessionVersion: 1,
  user: { id: "owner-a" },
});
const preferences = ref({ collectionId: "tenant-a" });
const reads: {
  tenant: string | null;
  owner: string;
  key: string;
  response: ReturnType<typeof deferred<unknown>>;
}[] = [];
const keys: string[] = [];
const cleared: string[][] = [];
const refreshed: string[][] = [];
let scope = effectScope();

function mockAsyncData<T>(
  key: MaybeRefOrGetter<string>,
  load: (app: unknown, context: { signal: AbortSignal }) => Promise<T>
) {
  const data = ref<T>();
  const pending = ref(false);
  const error = ref<unknown>();
  let generation = 0;
  let request: AbortController | undefined;
  async function refresh() {
    request?.abort();
    request = new AbortController();
    const mine = ++generation;
    keys.push(toValue(key));
    pending.value = true;
    error.value = undefined;
    try {
      const result = await load(undefined, request);
      if (mine === generation) data.value = result;
    } catch (reason) {
      if (mine === generation) error.value = reason;
    } finally {
      if (mine === generation) pending.value = false;
    }
  }
  watch(() => toValue(key), refresh, { immediate: true });
  return { data, pending, error, refresh };
}

function api(tenant = preferences.value.collectionId) {
  const owner = auth.user.id;
  const read = (key: string) => {
    const response = deferred<unknown>();
    reads.push({ tenant, owner, key, response });
    return response.promise;
  };
  return {
    labelTemplates: {
      getAll: () => read("list"),
      get: (id: string) => read(id),
      create: async () => ({ data: { id: "new" }, error: false }),
      update: async (id: string) => ({ data: { id }, error: false }),
      delete: async () => ({ data: undefined, error: false }),
      duplicate: async () => ({ data: { id: "copy" }, error: false }),
    },
  };
}

async function settle() {
  await Promise.resolve();
  await nextTick();
  await Promise.resolve();
  await nextTick();
}

beforeEach(() => {
  scope = effectScope();
  auth.token = true;
  auth.sessionVersion = 1;
  auth.user.id = "owner-a";
  preferences.value.collectionId = "tenant-a";
  reads.length = keys.length = cleared.length = refreshed.length = 0;
  vi.stubGlobal("computed", computed);
  vi.stubGlobal("toValue", toValue);
  vi.stubGlobal("useAuthContext", () => auth);
  vi.stubGlobal("useViewPreferences", () => preferences);
  vi.stubGlobal("useNuxtApp", () => ({
    runWithContext: (fn: () => unknown) => fn(),
  }));
  vi.stubGlobal("useUserApi", api);
  vi.stubGlobal("useAsyncData", mockAsyncData);
  vi.stubGlobal("clearNuxtData", (value: string[]) => cleared.push(value));
  vi.stubGlobal("refreshNuxtData", async (value: string[]) => refreshed.push(value));
});

afterEach(() => {
  scope.stop();
  vi.unstubAllGlobals();
});

test("a tenant change hides the old list immediately and refetches with the new tenant header", async () => {
  const list = scope.run(useLabelTemplates)!;
  reads[0]!.response.resolve({
    data: [{ id: "one", name: "tenant A private" }],
    error: false,
  });
  await settle();
  expect(list.templates.value?.[0]?.name).toBe("tenant A private");

  preferences.value.collectionId = "tenant-b";
  expect(list.templates.value).toBeFalsy();
  await settle();
  expect(reads[1]).toMatchObject({
    tenant: "tenant-b",
    owner: "owner-a",
    key: "list",
  });
  expect(keys[1]).not.toBe(keys[0]);
  reads[1]!.response.resolve({
    data: [{ id: "two", name: "tenant B private" }],
    error: false,
  });
  await settle();
  expect(list.templates.value?.[0]?.name).toBe("tenant B private");
});

test("new account and route id cannot expose a previous private template while loading", async () => {
  const id = ref("one");
  const detail = scope.run(() => useLabelTemplate(id))!;
  reads[0]!.response.resolve({
    data: { id: "one", name: "owner A private" },
    error: false,
  });
  await settle();
  expect(detail.template.value?.name).toBe("owner A private");

  auth.token = false;
  auth.sessionVersion++;
  expect(detail.template.value).toBeFalsy();
  await settle();
  auth.user.id = "owner-b";
  auth.sessionVersion++;
  auth.token = true;
  await settle();
  expect(detail.template.value).toBeFalsy();
  expect(reads.at(-1)).toMatchObject({
    tenant: "tenant-a",
    owner: "owner-b",
    key: "one",
  });

  const old = reads.at(-1)!;
  id.value = "two";
  expect(detail.template.value).toBeFalsy();
  await settle();
  expect(reads.at(-1)).toMatchObject({
    tenant: "tenant-a",
    owner: "owner-b",
    key: "two",
  });
  old.response.resolve({
    data: { id: "one", name: "late old route" },
    error: false,
  });
  await settle();
  expect(detail.template.value).toBeFalsy();
  reads.at(-1)!.response.resolve({
    data: { id: "two", name: "owner B private" },
    error: false,
  });
  await settle();
  expect(detail.template.value?.name).toBe("owner B private");
});

test("writes refresh matching data and keep mounted editor snapshots during updates", async () => {
  const list = scope.run(useLabelTemplates)!;
  const detail = scope.run(() => useLabelTemplate("one"))!;
  const actions = scope.run(useLabelTemplateActions)!;
  reads[0]!.response.resolve({ data: [], error: false });
  reads[1]!.response.resolve({ data: { id: "one" }, error: false });
  await settle();
  expect(list.templates.value).toEqual([]);
  expect(detail.template.value?.id).toBe("one");
  const [listKey, detailKey] = keys;

  await actions.update("one", {} as Parameters<typeof actions.update>[1]);
  expect(cleared).toEqual([]);
  expect(refreshed.at(-1)).toEqual([listKey, detailKey]);
  await actions.remove("one");
  expect(cleared.at(-1)).toContain(listKey);
  await actions.create({} as Parameters<typeof actions.create>[0]);
  expect(cleared.at(-1)).toContain(listKey);
  await actions.duplicate("one");
  expect(cleared.at(-1)).toContain(listKey);
});

test("a mutation finishing after changing tenant invalidates only its original scope", async () => {
  const list = scope.run(useLabelTemplates)!;
  reads[0]!.response.resolve({ data: [], error: false });
  await settle();
  expect(list.templates.value).toEqual([]);
  const originalKey = keys[0];
  const pendingWrite = deferred<unknown>();
  vi.stubGlobal("useUserApi", (tenant: string) => {
    const client = api(tenant);
    return { labelTemplates: { ...client.labelTemplates, update: () => pendingWrite.promise } };
  });
  const actions = scope.run(useLabelTemplateActions)!;
  const write = actions.update("one", {} as Parameters<typeof actions.update>[1]);
  preferences.value.collectionId = "tenant-b";
  await settle();
  const differentKey = keys.at(-1);
  expect(differentKey).not.toBe(originalKey);
  pendingWrite.resolve({ data: { id: "one", name: "private write response" }, error: false });
  await expect(write).rejects.toThrow("session changed");
  expect(cleared.at(-1)?.[0]).toBe(originalKey);
  expect(cleared.at(-1)).not.toContain(differentKey);
  expect(refreshed).toEqual([]);
});
