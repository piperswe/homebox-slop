import { beforeEach, expect, test, vi } from "vitest";
import { ref, watch } from "vue";
import { answersBelongTo, hasValidatedCollectionSelection, resetCollections, useCollections } from "./use-collections";

const doubles = vi.hoisted(() => ({
  self: vi.fn(),
  groups: vi.fn(),
  preferences: vi.fn(),
}));

vi.mock("~/composables/use-api", () => ({
  useUserApi: () => ({ user: { self: doubles.self }, group: { getAll: doubles.groups } }),
}));
vi.mock("~/composables/use-preferences", () => ({ useViewPreferences: doubles.preferences }));
vi.mock("#imports", () => ({ useRoute: () => ({ path: "/home" }), navigateTo: vi.fn() }));

beforeEach(() => {
  resetCollections();
  vi.stubGlobal("window", { location: { pathname: "/home" } });
  vi.stubGlobal("useAppBase", () => "/");
  doubles.self.mockReset();
  doubles.groups.mockReset();
});

test("new-account membership must be validated before its selection survives a delayed settings reply", async () => {
  const prefs = ref({ collectionId: "old collection" });
  doubles.preferences.mockReturnValue(prefs);
  doubles.self.mockResolvedValue({ data: { item: { id: "owner-b", defaultGroupId: "new collection" } } });
  const groups = Promise.withResolvers<{ data: { id: string; name: string }[] }>();
  doubles.groups.mockReturnValue(groups.promise);
  const loading = useCollections().load();
  expect(hasValidatedCollectionSelection("owner-b", "old collection")).toBe(false);
  groups.resolve({ data: [{ id: "new collection", name: "New" }] });
  await loading;
  expect(prefs.value.collectionId).toBe("new collection");
  // A slow settings reply can now keep this selection rather than clearing
  // the caches already populated by the collection watcher.
  expect(hasValidatedCollectionSelection("owner-b", prefs.value.collectionId)).toBe(true);
  expect(hasValidatedCollectionSelection("owner-a", prefs.value.collectionId)).toBe(false);
  expect(hasValidatedCollectionSelection("owner-b", "old collection")).toBe(false);
  resetCollections();
  expect(hasValidatedCollectionSelection("owner-b", "new collection")).toBe(false);
});

test("an account change during membership discovery cannot validate a stale selection", async () => {
  const prefs = ref({ collectionId: "old collection" });
  doubles.preferences.mockReturnValue(prefs);
  doubles.self.mockResolvedValue({ data: { item: { id: "owner-a", defaultGroupId: "old collection" } } });
  const groups = Promise.withResolvers<{ data: { id: string; name: string }[] }>();
  doubles.groups.mockReturnValue(groups.promise);
  const loading = useCollections().load();
  resetCollections();
  groups.resolve({ data: [{ id: "old collection", name: "Old" }] });
  await loading;
  expect(hasValidatedCollectionSelection("owner-a", "old collection")).toBe(false);
  expect(useCollections().collections.value).toEqual([]);
});

/** What `answersBelongTo` says at the moment each collection gets selected. */
function selections(collectionId: string | null) {
  const prefs = ref({ collectionId });
  doubles.preferences.mockReturnValue(prefs);
  const seen: [string | null, boolean][] = [];
  watch(
    () => prefs.value.collectionId,
    id => seen.push([id, answersBelongTo(id)]),
    { flush: "sync" }
  );
  return { prefs, seen };
}

const known = (defaultGroupId: string, ids: string[], fromCache = false) => {
  doubles.self.mockResolvedValue({ data: { item: { id: "owner", defaultGroupId } }, fromCache });
  doubles.groups.mockResolvedValue({ data: ids.map(id => ({ id, name: id })) });
};

test("what was asked without a collection is for the default one, on the first load only", async () => {
  const { prefs, seen } = selections(null);
  known("main", ["other", "main"]);
  await useCollections().load();
  expect(seen).toEqual([["main", true]]);
  expect(answersBelongTo("main")).toBe(false);

  // The default can be another one by the time the selection is lost and made again.
  prefs.value.collectionId = null;
  await useCollections().load();
  expect(seen.at(-1)).toEqual(["main", false]);

  // Someone else signs in.
  resetCollections();
  prefs.value.collectionId = null;
  await useCollections().load();
  expect(seen.at(-1)).toEqual(["main", true]);
});

test("a first load after a failed one no longer knows what the default was", async () => {
  const { seen } = selections(null);
  doubles.self.mockResolvedValue({ error: true });
  doubles.groups.mockResolvedValue({ error: true });
  await useCollections().load();
  known("main", ["main"]);
  await useCollections().load();
  expect(seen).toEqual([["main", false]]);
});

test("another collection than the default, a choice made meanwhile, or a stored default do not keep answers", async () => {
  const other = selections(null);
  known("removed", ["other"]);
  await useCollections().load();
  expect(other.seen).toEqual([["other", false]]);

  resetCollections();
  const chosen = selections(null);
  known("main", ["other", "main"]);
  const loading = useCollections().load();
  useCollections().set("other");
  await loading;
  expect(chosen.seen).toEqual([["other", false]]);

  resetCollections();
  const cached = selections(null);
  known("main", ["main"], true);
  await useCollections().load();
  expect(cached.seen).toEqual([["main", false]]);
  expect(answersBelongTo(null)).toBe(false);
});
