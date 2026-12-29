import { nextTick } from "vue";
import { minorUnits, serviceLinePriceFields, type ServiceLineDraft } from "./garage-service";

export async function validateServiceForm(form: HTMLFormElement | undefined) {
  const invalid = form?.querySelector<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>(
    "input:invalid, select:invalid, textarea:invalid"
  );
  if (!invalid) return true;
  for (let node = invalid.parentElement; node && node !== form; node = node.parentElement) {
    if (node instanceof HTMLDetailsElement) node.open = true;
  }
  await nextTick();
  invalid.focus();
  invalid.reportValidity();
  return false;
}

export function serviceDraftLineTotal(line: ServiceLineDraft, exponent: number, locale: string) {
  if (exponent < 0) return;
  const [amount, parts, labor, discount] = serviceLinePriceFields.map(field =>
    minorUnits(line[field], exponent, locale)
  );
  if (parts == null && labor == null && discount == null) return amount ?? 0;
  if ((parts ?? 0) < 0 || (labor ?? 0) < 0 || (discount ?? 0) > 0) return;
  const split = (parts ?? 0) + (labor ?? 0) + (discount ?? 0);
  if (!Number.isSafeInteger(split) || (amount != null && amount !== split)) return;
  return split;
}
