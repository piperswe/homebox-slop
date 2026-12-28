import { afterEach, expect, it, vi } from "vitest";
import { ref, watch } from "vue";
import { AttachmentTypes } from "~/lib/api/types/non-generated";
import { useAttachmentUploadWithChoice } from "./use-attachment-upload";

vi.mock("vue-i18n", () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock("@/components/ui/sonner", () => ({ toast: {} }));
afterEach(() => vi.unstubAllGlobals());

it("uses the collection selected after mount for duplicate confirmation and retries", async () => {
  const preferences = ref({ collectionId: "mount-collection" });
  const conflict = { status: 409, error: true, data: { attachmentId: "existing", differences: ["filename"] } };
  const add = vi
    .fn<
      (
        ...args: unknown[]
      ) => Promise<typeof conflict | { status: number; error: boolean; data: { attachmentId: string } }>
    >()
    .mockResolvedValue({ status: 201, error: false, data: { attachmentId: "created" } })
    .mockResolvedValueOnce(conflict)
    .mockRejectedValueOnce(new Error("connection interrupted"));
  vi.stubGlobal("watch", watch);
  vi.stubGlobal("useAuthContext", () => ({ sessionVersion: 1 }));
  vi.stubGlobal("useViewPreferences", () => preferences);
  vi.stubGlobal("useAppBase", () => "/");
  vi.stubGlobal("useConfirm", () => ({ open: async () => ({ isCanceled: false }) }));
  vi.stubGlobal("useUserApi", () => ({ items: { attachments: { add } } }));
  const send = useAttachmentUploadWithChoice();
  preferences.value.collectionId = "selected-collection";
  const file = () => new File(["example"], "example.txt");
  await expect(send("entity", file(), AttachmentTypes.Attachment)).rejects.toThrow("connection interrupted");
  await send("entity", file(), AttachmentTypes.Attachment);
  expect(add.mock.calls.map(args => args[6])).toEqual(Array(3).fill("selected-collection"));
  const options = add.mock.calls[1]?.[7];
  expect(options).toEqual(expect.objectContaining({ deduplicate: false, idempotencyKey: expect.any(String) }));
  expect(add.mock.calls[2]?.[7]).toEqual(options);
});
