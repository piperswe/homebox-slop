/** The time zones that this browser lists, and the ways people write them. */

export function listedZones(): string[] {
  const listed = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : [];
  // Browsers leave it out of the list, though they know it.
  return [...new Set(["UTC", ...listed])];
}

export function deviceZone(): string {
  return new Intl.DateTimeFormat().resolvedOptions().timeZone;
}

/** The browser's own name for a zone, or undefined for what is none. */
function resolved(zone: string): string | undefined {
  // An offset like +05:00 has no place name, and the server does not take it.
  if (!/^[a-z]/i.test(zone)) return undefined;
  try {
    return new Intl.DateTimeFormat("en", { timeZone: zone }).resolvedOptions().timeZone;
  } catch {
    return undefined;
  }
}

const REGIONS = [
  "",
  "Africa/",
  "America/",
  "Antarctica/",
  "Asia/",
  "Atlantic/",
  "Australia/",
  "Europe/",
  "Indian/",
  "Pacific/",
];
const words = (text: string) =>
  text
    .toLowerCase()
    .split(/[\s_/]+/)
    .filter(Boolean);

/**
 * The zones whose name has every word that was typed. A browser lists each zone under one name only, so
 * another name for it (US/Central, Kolkata) is looked up as well. A full name that the browser knows and
 * does not list at all (Etc/GMT+5) is offered as it is.
 */
export function searchZones(query: string, zones: readonly string[]): string[] {
  const typed = words(query);
  if (!typed.length) return [...zones];
  const found = zones.filter(zone => {
    const name = words(zone);
    return typed.every(word => name.some(part => part.startsWith(word)));
  });
  const name = query.trim().replace(/\s+/g, "_");
  for (const region of REGIONS) {
    const zone = resolved(region + name);
    if (zone && zones.includes(zone) && !found.includes(zone)) found.push(zone);
  }
  const unlisted = found.length ? undefined : resolved(name);
  if (unlisted) found.push(unlisted);
  return found;
}
