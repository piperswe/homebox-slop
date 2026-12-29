import { afterEach, describe, expect, test, vi } from "vitest";
import { computed, reactive, ref } from "vue";
import { overrideParts } from "~~/lib/api/base";
import { useConfirmGarageResume, useConfirmGarageSale } from "./use-garage-context";

vi.mock("vue-i18n", () => ({ useI18n: () => ({ t: (key: string) => key }) }));

afterEach(() => {
  overrideParts("http://localhost.com", "/api/v1");
  vi.unstubAllGlobals();
});

const conflict = {
  status: 409,
  data: { error: "review pending work before returning this vehicle to Active" },
};

function setup() {
  const selectedId = ref("first-collection");
  const auth = reactive({ token: "token", attachmentToken: "first-session" });
  const get = vi.fn();
  const installations = vi.fn();
  const components = vi.fn();
  const open = vi.fn(async () => ({ isCanceled: false }));
  vi.stubGlobal("computed", computed);
  vi.stubGlobal("useCollections", () => ({ selectedId }));
  vi.stubGlobal("useViewPreferences", () => ref({}));
  vi.stubGlobal("useAuthContext", () => auth);
  vi.stubGlobal("useConnectivity", () => ({ readOnly: ref(false) }));
  vi.stubGlobal("useUserApi", () => ({ garage: { get, installations, components } }));
  vi.stubGlobal("useConfirm", () => ({ open }));
  return { selectedId, auth, get, installations, components, open, confirm: useConfirmGarageResume() };
}

const archivedProfile = {
  data: { groupId: "first-collection", profile: { revision: 1 }, lifecycle: "archived", pendingMaintenance: 0 },
};

describe("Garage resume confirmation", () => {
  test("links to maintenance within the configured app base", async () => {
    overrideParts("http://localhost.com", "/api/v1", "/homebox/");
    const { get, open, confirm } = setup();
    get.mockResolvedValue(archivedProfile);

    await expect(confirm("car", conflict)).resolves.toBe(true);
    expect(get).toHaveBeenCalledWith("first-collection", "car");
    expect(open).toHaveBeenCalledWith(expect.objectContaining({ href: "/homebox/item/car/maintenance" }));
  });

  test.each(["collection", "session"])("discards a stale profile after the %s changes", async changed => {
    const { selectedId, auth, get, open, confirm } = setup();
    const request = Promise.withResolvers<typeof archivedProfile>();
    get.mockReturnValue(request.promise);

    const result = confirm("car", conflict);
    if (changed === "collection") selectedId.value = "second-collection";
    else auth.attachmentToken = "second-session";
    request.resolve(archivedProfile);

    await expect(result).resolves.toBe(false);
    expect(open).not.toHaveBeenCalled();
  });
});

describe("Garage sale confirmation", () => {
  test("includes nested assembly parts without submitting them as kept or direct installations", async () => {
    const { installations, components, open } = setup();
    const assembly = {
      id: "fit-a",
      revision: 3,
      hostId: "car",
      partId: "assembly",
      partName: "Audio system",
      start: { date: "2026-02-01" },
      voided: false,
    };
    const speaker = { ...assembly, id: "fit-s", hostId: "assembly", partId: "speaker", partName: "Speaker" };
    installations.mockImplementation(async (_group, id, cursor) => ({
      data:
        id === "car"
          ? { installations: [assembly] }
          : id === "assembly" && !cursor
            ? { installations: [assembly], nextCursor: "next" }
            : id === "assembly"
              ? { installations: [speaker] }
              : { installations: [speaker] },
    }));
    components.mockResolvedValue({
      data: {
        components: [
          { partId: "speaker", revision: 1, name: "Speaker" },
          { partId: "spare", revision: 2, name: "Spare" },
        ],
      },
    });
    const confirm = useConfirmGarageSale();
    await expect(
      confirm(
        "car",
        "2026-03-01",
        { status: 409, data: { error: "review fitted and retained components before recording the sale" } },
        () => true
      )
    ).resolves.toEqual({
      status: "confirmed",
      parts: {
        garageSaleIncludes: [{ id: "fit-a", revision: 3 }],
        garageSaleKeeps: [{ partId: "spare", revision: 2 }],
      },
    });
    expect(installations).toHaveBeenCalledWith("first-collection", "assembly", "next", undefined);
    expect(open).toHaveBeenCalledTimes(1);
  });
});
