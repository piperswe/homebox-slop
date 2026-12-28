export function formatBytes(bytes: number, locale?: string): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${locale ? value.toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) : value.toFixed(1)} ${units[unit]}`;
}
