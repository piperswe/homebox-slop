import { formatGarageTotal, GARAGE_MAX_CURRENCY_EXPONENT } from "./garage-ownership";
import { inputUsageDecimal } from "./garage-usage";
import { parseDateOnly } from "./datelib/dateOnly";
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

function normalizeOperationSearch(text: string) {
  return text
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim();
}

export function searchServiceOperations<
  T extends { key: string; label: string; category: string; aliases?: string[] | null },
>(operations: T[], query: string, label: (operation: T) => string = operation => operation.label): T[] {
  const needle = normalizeOperationSearch(query);
  if (!needle) return operations;
  const terms = needle.split(" ");
  return operations
    .flatMap(operation => {
      const names = [label(operation), operation.label, ...(operation.aliases ?? [])].map(normalizeOperationSearch);
      const searchable = [
        ...names,
        normalizeOperationSearch(operation.key),
        normalizeOperationSearch(operation.category),
      ];
      if (!terms.every(term => searchable.some(name => name.includes(term)))) return [];
      const rank = names.includes(needle) ? 0 : names.some(name => name.startsWith(needle)) ? 1 : 2;
      return [{ operation, rank }];
    })
    .sort((first, second) => first.rank - second.rank)
    .map(({ operation }) => operation);
}

export function minorUnits(value: string, exponent: number, locale?: string): number | null {
  if (locale) value = inputUsageDecimal(value, locale);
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

export function historicalBounds(precision: string, date: string, end: string, invalid = "Invalid historical date") {
  if (precision === "unknown") return {};
  const year = Number(date.slice(0, 4));
  if (year < 100) throw new Error(invalid);
  if (precision === "year" && /^\d{4}$/.test(date)) {
    return { dateFrom: `${date}-01-01`, dateTo: `${date}-12-31` };
  }
  if (precision === "month" && /^\d{4}-(0[1-9]|1[0-2])$/.test(date)) {
    const month = Number(date.slice(5));
    const last = new Date(Date.UTC(year, month, 0)).getUTCDate();
    return { dateFrom: `${date}-01`, dateTo: `${date}-${last}` };
  }
  if (precision === "day" && parseDateOnly(date)) return { dateFrom: date, dateTo: date };
  if (precision === "range" && date < end && parseDateOnly(date) && parseDateOnly(end)) {
    return { dateFrom: date, dateTo: end };
  }
  throw new Error(invalid);
}

export type ServiceLineDraft = {
  id: string;
  savedId?: string;
  relatedId?: string;
  packagePending?: boolean;
  statedAmount?: string;
  suggested?: Record<string, GarageServiceAnswer>;
  definition?: GarageOperationDefinition;
  displayLabel?: string | null;
  labelVariant?: string | null;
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
  partSelectionInvalid?: boolean;
  physicalTarget?: ServiceComponentTarget;
};

export const serviceLinePriceFields = ["amount", "parts", "labor", "discount"] as const;

export function newServiceLineDraft(
  definition?: GarageOperationDefinition & Pick<ServiceLineView, "displayLabel" | "labelVariant">,
  roleId = ""
): ServiceLineDraft {
  return {
    id: crypto.randomUUID(),
    definition,
    displayLabel: definition?.displayLabel,
    labelVariant: definition?.labelVariant,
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

/** Reset operation-specific answers while keeping the user's notes and price breakdown. */
export function changeServiceLineOperation(
  line: ServiceLineDraft,
  definition?: GarageOperationDefinition & Pick<ServiceLineView, "displayLabel" | "labelVariant">
) {
  line.savedId = undefined;
  line.physicalTarget = undefined;
  line.definition = definition;
  line.displayLabel = definition?.displayLabel;
  line.labelVariant = definition?.labelVariant;
  line.roleId = "";
  line.answers = {};
  line.statedAmount = undefined;
  line.suggested = undefined;
}

export function serviceLineDrafts(lines: ServiceLineView[] | undefined, exponent: number): ServiceLineDraft[] {
  return (lines ?? []).map(line => ({
    id: line.id,
    savedId: line.id,
    relatedId: line.relatedLineId ?? undefined,
    definition: line.definition,
    displayLabel: line.displayLabel,
    labelVariant: line.labelVariant,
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
  missingOperation: string,
  pendingPackage = "Confirm or remove each proposed package operation.",
  locale?: string
): ServiceLineInput[] {
  return lines.map(line => {
    if (!line.definition) throw new Error(missingOperation);
    if (line.packagePending) throw new Error(pendingPackage);
    const relatedIndex = lines.findIndex(candidate => candidate.id === line.relatedId);
    const numericFields = new Set(
      line.definition.fields.filter(field => ["number", "integer"].includes(field.type)).map(field => field.id)
    );
    const answers = Object.fromEntries(
      Object.entries(line.answers)
        .filter(([, answer]) => answer.value !== "")
        .map(([key, answer]) => [
          key,
          locale && numericFields.has(key) ? { ...answer, value: inputUsageDecimal(answer.value, locale) } : answer,
        ])
    );
    if (line.statedAmount !== undefined) {
      const reference = minorUnits(line.statedAmount, exponent, locale);
      if (reference == null) delete answers.stated_amount;
      else answers.stated_amount = { value: String(reference) };
    }
    return {
      lineId: line.savedId,
      relatedLine: relatedIndex >= 0 ? { index: relatedIndex } : line.savedId ? {} : undefined,
      operationKey: line.definition.key,
      operationRevision: line.definition.revision,
      roleId: line.roleId || undefined,
      answers,
      notes: line.notes,
      followUp: line.followUp,
      amountMinor: minorUnits(line.amount, exponent, locale),
      partsMinor: minorUnits(line.parts, exponent, locale),
      laborMinor: minorUnits(line.labor, exponent, locale),
      discountMinor: minorUnits(line.discount, exponent, locale),
      stock: locale
        ? line.stock?.map(row => ({ ...row, quantity: inputUsageDecimal(row.quantity, locale) }))
        : line.stock,
      partActions: line.partActions,
      physicalTarget: line.physicalTarget,
    };
  });
}
