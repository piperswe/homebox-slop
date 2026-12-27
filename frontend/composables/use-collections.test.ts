import { beforeEach, expect, test, vi } from "vitest";
import { ref } from "vue";
import { hasValidatedCollectionSelection, resetCollections, useCollections } from "./use-collections";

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
