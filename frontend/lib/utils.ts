import type { Updater } from "@tanstack/vue-table";
import { type ClassValue, clsx } from "clsx";
import { twMerge } from "tailwind-merge";
import { neutralizeCsvCell } from "./csv";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export function valueUpdater<T extends Updater<any>>(updaterOrValue: T, ref: Ref) {
  ref.value = typeof updaterOrValue === "function" ? updaterOrValue(ref.value) : updaterOrValue;
}

/**
 * Returns either '#000' or '#fff' depending on which has better contrast with the given background color.
 * Accepts hex (#RRGGBB or #RGB) or rgb(a) strings.
 */
export function getContrastTextColor(bgColor: string): string {
  const color = bgColor.trim().toLowerCase();
  let channels = [0, 0, 0];
  if (/^#(?:[a-f0-9]{3}|[a-f0-9]{6})$/.test(color)) {
    let hex = color.slice(1);
    if (hex.length === 3) hex = Array.from(hex, digit => digit + digit).join("");
    channels = [0, 2, 4].map(index => Number.parseInt(hex.slice(index, index + 2), 16) / 255);
  } else {
    const rgb = color.match(/^rgba?\(\s*([^/)]+)[^)]*\)$/)?.[1];
    const values = rgb
      ?.trim()
      .split(/[,\s]+/)
      .slice(0, 3);
    if (values?.length === 3 && values.every(value => /^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)%?$/.test(value))) {
      channels = values.map(value =>
        Math.min(1, Math.max(0, Number.parseFloat(value) / (value.endsWith("%") ? 100 : 255)))
      );
    }
  }
  const [r = 0, g = 0, b = 0] = channels.map(value =>
    value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
  );
  const luminance = 0.2126 * r + 0.7152 * g + 0.0722 * b;
  return (luminance + 0.05) / 0.05 >= 1.05 / (luminance + 0.05) ? "#000" : "#fff";
}

export const camelToSnakeCase = (str: string) => str.replace(/[A-Z]/g, letter => `_${letter.toLowerCase()}`);

export function getNameOrValue(value: unknown): string | unknown {
  if (value !== null && typeof value === "object" && "name" in value && typeof value.name === "string") {
    return value.name;
  }
  return value;
}

export function formatArrayAsString(value: unknown): string {
  return Array.isArray(value) ? Array.from(value, formatArrayAsString).join(",") : String(getNameOrValue(value) ?? "");
}

export function formatValueAsCsvField(value: unknown): string {
  let str: string;

  if (Array.isArray(value)) {
    str = formatArrayAsString(value);
  } else {
    str = String(getNameOrValue(value) ?? "");
  }

  // Mitigate formula injection
  if (typeof value !== "number" || !Number.isFinite(value)) str = neutralizeCsvCell(str);
  // Escape double quotes
  str = str.replace(/"/g, '""');

  // Wrap in double quotes
  return `"${str}"`;
}

const utf8Encoder = new TextEncoder();

/**
 * Byte length of a string when UTF-8 encoded. The backend validates string
 * fields by byte length (ent MaxLen), so character counters must use this
 * rather than String.length to match what the server will accept.
 */
export function utf8Length(str: string): number {
  return utf8Encoder.encode(str).length;
}

/** The server limits are in UTF-8 bytes, not characters. */
export function truncateUtf8(value: string, maxBytes: number): string {
  let bytes = 0;
  let end = 0;
  for (const char of value) {
    bytes += utf8Length(char);
    if (bytes > maxBytes) break;
    end += char.length;
  }
  return value.slice(0, end);
}
