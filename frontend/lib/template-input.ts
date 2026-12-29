/** The API defaults an omitted quantity to one and accepts finite nonnegative fractions. */
export function templateQuantity(input: number | string | null | undefined): number | null {
  const value = String(input ?? "").trim();
  const quantity = value === "" ? 1 : Number(value);
  return Number.isFinite(quantity) && quantity >= 0 ? quantity : null;
}
