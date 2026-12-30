import { beforeEach, expect, test, vi } from "vitest";
import { ref } from "vue";
import {
  collectionPending,
  hasValidatedCollectionSelection,
  resetCollections,
  useCollections,
} from "./use-collections";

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

test("the lists wait until the collection is known, with one load for all", async () => {
  const prefs = ref<{ collectionId: string | null }>({ collectionId: null });
  doubles.preferences.mockReturnValue(prefs);
  doubles.self.mockResolvedValue({ data: { item: { id: "owner", defaultGroupId: "main" } } });
  const groups = Promise.withResolvers<{ data: { id: string; name: string }[] }>();
  doubles.groups.mockReturnValue(groups.promise);
  const waiting = [collectionPending(), collectionPending()];
  void useCollections().load();
  await vi.waitFor(() => expect(doubles.groups).toHaveBeenCalledTimes(1));
  expect(prefs.value.collectionId).toBeNull();
  groups.resolve({ data: [{ id: "main", name: "Main" }] });
  expect(await Promise.all(waiting)).toEqual([true, true]);
  expect(prefs.value.collectionId).toBe("main");
  expect(collectionPending()).toBeNull();
  expect(doubles.self).toHaveBeenCalledTimes(1);
});

test("the lists do not wait again when the collections could not be loaded, but do in the next session", async () => {
  doubles.preferences.mockReturnValue(ref({ collectionId: null }));
  doubles.self.mockResolvedValue({ error: true });
  doubles.groups.mockResolvedValue({ error: true });
  expect(await collectionPending()).toBe(true);
  expect(collectionPending()).toBeNull();
  resetCollections();
  const waiting = collectionPending();
  expect(waiting).not.toBeNull();
  // Signed out before the answer.
  resetCollections();
  expect(await waiting).toBe(false);
});

test("a list of collections that broke off halfway keeps the open one", async () => {
  const prefs = ref<{ collectionId: string | null }>({ collectionId: "mine" });
  doubles.preferences.mockReturnValue(prefs);
  doubles.self.mockResolvedValue({ data: { item: { id: "owner-a", defaultGroupId: "mine" } } });
  // What the client makes of an answer that is not whole.
  doubles.groups.mockResolvedValue({ data: {}, error: false });
  await useCollections().load();
  expect(prefs.value.collectionId).toBe("mine");
  doubles.groups.mockResolvedValue({ data: null, error: false });
  await useCollections().load();
  expect(prefs.value.collectionId).toBe(null);
});
