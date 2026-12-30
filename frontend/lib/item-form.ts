import type { EntityOut } from "./api/types/data-contracts";

/** One input of the item edit form. The kind decides the control. */
export type ItemFormField = {
  type: "text" | "textarea" | "markdown" | "number" | "checkbox" | "date";
  label: string;
  ref: Extract<keyof EntityOut, string>;
  maxLength?: number;
  minLength?: number;
  min?: number;
};

export type ItemFormSection = "custom-fields" | "purchase" | "market-value" | "warranty" | "sale";

export const itemFormFields = {
  main: [
    { type: "text", label: "items.name", ref: "name", maxLength: 255, minLength: 1 },
    { type: "number", label: "items.quantity", ref: "quantity", min: 0 },
    { type: "markdown", label: "items.description", ref: "description", maxLength: 1000 },
    { type: "text", label: "items.manufacturer", ref: "manufacturer", maxLength: 255 },
    { type: "text", label: "items.model_number", ref: "modelNumber", maxLength: 255 },
    { type: "text", label: "items.serial_number", ref: "serialNumber", maxLength: 255 },
    { type: "text", label: "items.asset_id", ref: "assetId" },
    { type: "markdown", label: "items.notes", ref: "notes", maxLength: 1000 },
    { type: "checkbox", label: "items.insured", ref: "insured" },
    { type: "checkbox", label: "items.archived", ref: "archived" },
  ],
  purchase: [
    { type: "text", label: "items.purchased_from", ref: "purchaseFrom", maxLength: 255 },
    { type: "number", label: "items.purchase_price", ref: "purchasePrice" },
    { type: "date", label: "items.purchase_date", ref: "purchaseDate" },
  ],
  "market-value": [
    { type: "number", label: "items.estimated_market_value", ref: "estimatedMarketValue" },
    { type: "date", label: "items.estimated_market_value_date", ref: "estimatedMarketValueDate" },
    {
      type: "textarea",
      label: "items.estimated_market_value_justification",
      ref: "estimatedMarketValueJustification",
      maxLength: 1000,
    },
  ],
  warranty: [
    { type: "checkbox", label: "items.lifetime_warranty", ref: "lifetimeWarranty" },
    { type: "date", label: "items.warranty_expires", ref: "warrantyExpires" },
    { type: "textarea", label: "items.warranty_details", ref: "warrantyDetails", maxLength: 1000 },
    { type: "checkbox", label: "items.notify_warranty_expiration", ref: "notifyWarrantyExpiration" },
  ],
  sale: [
    { type: "text", label: "items.sold_to", ref: "soldTo", maxLength: 255 },
    { type: "number", label: "items.sold_price", ref: "soldPrice" },
    { type: "date", label: "items.sold_at", ref: "soldDate" },
    { type: "textarea", label: "items.sold_notes", ref: "soldNotes", maxLength: 1000 },
  ],
} satisfies Record<string, ItemFormField[]>;

/** The section a link such as `#purchase` or `#edit-warrantyExpires` opens. */
export function sectionForHash(hash: string): ItemFormSection | undefined {
  const target = hash.slice(1);
  if (target === "custom-fields") return target;
  for (const section of ["purchase", "market-value", "warranty", "sale"] as const) {
    if (target === section || itemFormFields[section].some(field => target === "edit-" + field.ref)) return section;
  }
}

/** A stored price of zero means "not entered" unless the item says it is known. */
export function shownPrice(price: number, known: boolean): number | "" {
  return price || known ? price : "";
}

/**
 * What an entered price sends. Zero says whether it was entered, so clearing a
 * price is not the same as "it was free"; any other price speaks for itself. An
 * unchanged one says nothing, and the server keeps what it knows.
 */
export function priceToSave(
  entered: number | string | null | undefined,
  stored: { price?: number; known?: boolean } | undefined
) {
  const price = Number(entered) || 0;
  if (price) return { price, known: undefined };
  const known = entered !== "" && entered != null;
  return { price, known: !stored?.price && known === !!stored?.known ? undefined : known };
}
