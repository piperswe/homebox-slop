import { formatGarageTotal, GARAGE_MAX_CURRENCY_EXPONENT } from "./garage-ownership";
import type {
  GarageCostAmount,
  GarageOperationDefinition,
  GarageServiceAnswer,
  ServiceComponentTarget,
  ServicePartAction,
  ServiceLineInput,
  ServiceLineView,
  ServiceStockUse,
} from "~/lib/api/types/data-contracts";

export const FINISHED_SERVICE_HISTORY_CURSOR = "ffffffff-ffff-ffff-ffff-ffffffffffff";

export function minorUnits(value: string, exponent: number): number | null {
  if (value === "") return null;
  if (!Number.isInteger(exponent) || exponent < 0 || exponent > GARAGE_MAX_CURRENCY_EXPONENT) {
    throw new Error("This currency precision is unsupported for Garage records.");
  }
  if (!/^-?\d{1,12}(\.\d+)?$/.test(value)) throw new Error("Enter an amount in the collection currency.");
  const negative = value.startsWith("-");
  const [whole, fraction = ""] = value.replace(/^-/, "").split(".");
  if (fraction.length > exponent) throw new Error("The amount has more decimal places than the currency supports.");
  const amount = Number(whole + fraction.padEnd(exponent, "0"));
  if (!Number.isSafeInteger(amount) || amount > 1_000_000_000_000) throw new Error("The amount is too large.");
  return negative ? -amount : amount;
}

export function decimalAmount(amount: number | null | undefined, exponent: number): string {
  return amount == null ? "" : (amount / 10 ** exponent).toFixed(exponent);
}

export function convertedPriceExponent(
  sourceCurrency: string,
  collectionCurrency: string,
  collectionExponent: number,
  existing?: { currency?: string | null; converted?: GarageCostAmount | null }
): number {
  if (
    existing?.currency?.toLowerCase() === sourceCurrency.toLowerCase() &&
    existing.converted?.currency.toLowerCase() === collectionCurrency.toLowerCase()
  ) {
    return existing.converted.currencyExponent;
  }
  return collectionExponent;
}

export function formattedServiceAmount(amount: number, exponent: number, currency: string, locale?: string): string {
  return formatGarageTotal(decimalAmount(amount, exponent), currency, locale);
}

export function historicalBounds(precision: string, date: string, end: string) {
  if (precision === "unknown") return {};
  if (precision === "year" && /^\d{4}$/.test(date)) {
    return { dateFrom: `${date}-01-01`, dateTo: `${date}-12-31` };
  }
  if (precision === "month" && /^\d{4}-\d{2}$/.test(date)) {
    const [year = 0, month = 0] = date.split("-").map(Number);
    const last = new Date(Date.UTC(year, month, 0)).getUTCDate();
    return { dateFrom: `${date}-01`, dateTo: `${date}-${last}` };
  }
  return { dateFrom: date, dateTo: precision === "range" ? end : date };
}

export type ServiceLineDraft = {
  id: string;
  savedId?: string;
  suggested?: Record<string, GarageServiceAnswer>;
  definition?: GarageOperationDefinition;
  roleId: string;
  answers: Record<string, GarageServiceAnswer>;
  notes: string;
  followUp: boolean;
  amount: string;
  parts: string;
  labor: string;
  discount: string;
  stock?: ServiceStockUse[];
  partActions?: ServicePartAction[];
  physicalTarget?: ServiceComponentTarget;
};

export const serviceLinePriceFields = ["amount", "parts", "labor", "discount"] as const;

export function newServiceLineDraft(definition?: GarageOperationDefinition, roleId = ""): ServiceLineDraft {
  return {
    id: crypto.randomUUID(),
    definition,
    roleId,
    answers: {},
    notes: "",
    followUp: false,
    amount: "",
    parts: "",
    labor: "",
    discount: "",
  };
}

export function serviceLineDrafts(lines: ServiceLineView[] | undefined, exponent: number): ServiceLineDraft[] {
  return (lines ?? []).map(line => ({
    id: line.id,
    savedId: line.id,
    definition: line.definition,
    roleId: line.roleId ?? "",
    answers: Object.fromEntries(Object.entries(line.answers ?? {}).map(([id, answer]) => [id, { ...answer }])),
    notes: line.notes,
    followUp: line.followUp,
    amount:
      line.partsMinor == null && line.laborMinor == null && line.discountMinor == null
        ? decimalAmount(line.amountMinor, exponent)
        : "",
    parts: decimalAmount(line.partsMinor, exponent),
    labor: decimalAmount(line.laborMinor, exponent),
    discount: decimalAmount(line.discountMinor, exponent),
    stock: line.stock?.map(use => ({ ...use })),
    physicalTarget: line.physicalTarget ? { ...line.physicalTarget } : undefined,
  }));
}

export function serviceLinePayloads(
  lines: ServiceLineDraft[],
  exponent: number,
  missingOperation: string
): ServiceLineInput[] {
  return lines.map(line => {
    if (!line.definition) throw new Error(missingOperation);
    return {
      lineId: line.savedId,
      operationKey: line.definition.key,
      operationRevision: line.definition.revision,
      roleId: line.roleId || undefined,
      answers: Object.fromEntries(Object.entries(line.answers).filter(([, answer]) => answer.value !== "")),
      notes: line.notes,
      followUp: line.followUp,
      amountMinor: minorUnits(line.amount, exponent),
      partsMinor: minorUnits(line.parts, exponent),
      laborMinor: minorUnits(line.labor, exponent),
      discountMinor: minorUnits(line.discount, exponent),
      stock: line.stock,
      partActions: line.partActions,
      physicalTarget: line.physicalTarget,
    };
  });
}
