import { afterEach, expect, test, vi } from "vitest";
import { computed, ref } from "vue";
import type { PresetInfo } from "./use-label-templates";
import type { LabelmakerSheetLayout } from "~~/lib/api/types/data-contracts";
import { useQuickPrint } from "./use-direct-print";

vi.mock("vue-i18n", () => ({ useI18n: () => ({ t: (key: string) => key }) }));

afterEach(() => vi.unstubAllGlobals());

test("quick print fails closed while a default template's preset is unknown, pending, or failed", async () => {
  const presets = ref<PresetInfo | null>(null);
  const pending = ref(true);
  const error = ref<Error | null>(null);
  const templates = ref<{ id: string; preset: string; sheetLayout: LabelmakerSheetLayout | null }[]>([
    { id: "fixture", preset: "sheet-fixture", sheetLayout: null },
  ]);
  const print = vi.fn(async () => ({ error: false, data: { success: true } }));
  const activeTenant = ref("first");
  const requestTenants: string[] = [];
  vi.stubGlobal("computed", computed);
  vi.stubGlobal("useNuxtApp", () => ({ runWithContext: (fn: () => unknown) => fn() }));
  vi.stubGlobal("useViewPreferences", () => ref({ defaultTemplateId: "fixture" }));
  vi.stubGlobal("useUserApi", () => {
    const tenant = activeTenant.value;
    const send = () => {
      requestTenants.push(tenant);
      return print();
    };
    return { labelTemplates: { print: send, printLocations: send } };
  });
  vi.stubGlobal("usePublicApi", () => ({}));
  vi.stubGlobal("useAsyncData", () => ({ data: ref({ labelPrinting: true }), pending: ref(false) }));
  vi.stubGlobal("useLabelTemplates", () => ({ templates }));
  vi.stubGlobal("useLabelPresetLookup", () => ({ find: () => presets.value, pending, error }));
  const quick = useQuickPrint();
  expect(quick.isQuickPrintAvailable.value).toBe(false);
  expect(await quick.quickPrintItems(["item"])).toBe(false);
  expect(await quick.quickPrintLocations(["location"])).toBe(false);
  expect(print).not.toHaveBeenCalled();

  pending.value = false;
  error.value = new Error("offline");
  expect(quick.isQuickPrintAvailable.value).toBe(false);
  error.value = null;
  expect(quick.isQuickPrintAvailable.value).toBe(false);
  presets.value = { key: "sheet-fixture", kind: "sheet", name: "Sheet", brand: "", width: 10, height: 20 };
  expect(quick.isQuickPrintAvailable.value).toBe(false);

  // Known non-sheet media remains eligible.
  presets.value = { key: "roll", kind: "continuous", name: "Roll", brand: "", width: 10, height: 20 };
  templates.value[0]!.preset = "roll";
  expect(quick.isQuickPrintAvailable.value).toBe(true);
  activeTenant.value = "second";
  expect(await quick.quickPrintItems(["item"])).toBe(true);
  expect(print).toHaveBeenCalledTimes(1);
  expect(requestTenants).toEqual(["second"]);
  // A fixed custom template does not require the preset catalogue.
  templates.value[0]!.preset = "";
  presets.value = null;
  pending.value = true;
  expect(quick.isQuickPrintAvailable.value).toBe(true);
  templates.value[0]!.sheetLayout = {
    columns: 2,
    rows: 2,
    gutterH: 1,
    gutterV: 1,
    marginLeft: 0,
    marginTop: 0,
    pageWidth: 210,
    pageHeight: 297,
  };
  expect(quick.isQuickPrintAvailable.value).toBe(false);
  expect(await quick.quickPrintLocations(["location"])).toBe(false);
  expect(print).toHaveBeenCalledTimes(1);
});
