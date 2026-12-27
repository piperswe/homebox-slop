export type CardSubtitleMode = "none" | "assetId";
type CardItem = { assetId?: string | null };

/** Old saved preferences fall back to the native asset ID. */
export function cardSubtitle(item: CardItem, mode: string, hideBlank: boolean): string | null {
  if (mode !== "assetId" && mode !== "boxCode") return null;
  const value = (item.assetId ?? "").trim();
  if (value && !/^[0-]*$/.test(value)) return value;
  return hideBlank ? null : "—";
}
