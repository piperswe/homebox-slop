import { utf8Length } from "@/lib/utils";

export function fieldLengthIssue(
  value: string,
  min: number,
  max: number,
  measure = utf8Length
): "min" | "max" | undefined {
  if (!value) return;
  const length = measure(value);
  if (max >= 0 && length > max) return "max";
  if (min >= 0 && length < min) return "min";
}

export function fieldLengthIndicator(value: string, max: number, minLabel: string, measure = utf8Length): string {
  const length = measure(value);
  const count = max >= 0 ? `${length}/${max}` : minLabel ? String(length) : "";
  return minLabel ? `${count} (${minLabel})` : count;
}
