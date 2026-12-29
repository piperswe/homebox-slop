import type { BarcodeProduct, EntitySummary } from "./api/types/data-contracts";
import { barcodeVariants, type ProductBarcode } from "./product-barcode";
import type { LookupProblem, LookupResult } from "./product-lookup";
import { rankInventory, sortMatches, type InventoryMatch } from "./product-match";

/** Read-only access to the inventory and the providers. Each throws on failure. */
export type InventoryDeps = {
  /** Every item, archived included, whose product barcode is one of these exact values. */
  itemsByBarcode: (values: string[]) => Promise<EntitySummary[]>;
  allItems: () => Promise<EntitySummary[]>;
  lookup: (code: string) => Promise<LookupResult>;
};

export type InventoryCheck =
  /** The inventory could not be searched completely; nothing can be concluded. */
  | { status: "local-error" }
  | {
      status: "done";
      matches: InventoryMatch[];
      external: "not-needed" | "disabled" | "no-providers" | "searched";
      products: BarcodeProduct[];
      problems: LookupProblem[];
    };

/** "Do I already own this?" Items with this product barcode first, providers only if none. */
export async function findInventoryMatches(
  barcode: ProductBarcode,
  deps: InventoryDeps,
  options: { external: boolean; providers: number; onExternal?: () => void }
): Promise<InventoryCheck> {
  const none = {
    status: "done" as const,
    matches: [],
    products: [],
    problems: [],
  };

  let exact: EntitySummary[];
  try {
    // The server stores a barcode in its canonical form, so its spellings are known.
    exact = await deps.itemsByBarcode(barcodeVariants(barcode.code));
  } catch (error) {
    console.error("Inventory barcode search failed:", error);
    return { status: "local-error" };
  }

  if (exact.length) {
    const matches = sortMatches(exact.map(item => ({ item, confidence: "exact" })));
    return { ...none, matches, external: "not-needed" };
  }
  if (!options.external) return { ...none, external: "disabled" };
  if (!options.providers) return { ...none, external: "no-providers" };

  options.onExternal?.();
  const { products, problems } = await deps.lookup(barcode.code);
  if (!products.length) return { ...none, external: "searched", problems };

  try {
    const matches = rankInventory(products, await deps.allItems());
    return {
      status: "done",
      matches,
      external: "searched",
      products,
      problems,
    };
  } catch (error) {
    console.error("Inventory search failed:", error);
    return { status: "local-error" };
  }
}
