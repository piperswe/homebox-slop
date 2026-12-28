import ICAL from "ical.js";
import { MAX_PAGES, type DecodedPreview } from "./types";

export function calendar(text: string): DecodedPreview {
  const root = new ICAL.Component(ICAL.parse(text));
  const entries = root
    .getAllSubcomponents()
    .filter(component => ["vevent", "vtodo", "vjournal"].includes(component.name));
  let partial = entries.length > MAX_PAGES;
  const sections = entries.slice(0, MAX_PAGES).map(component => ({
    title: String(component.getFirstPropertyValue("summary") ?? component.name),
    rows: ["dtstart", "dtend", "due", "location", "description", "rrule"].flatMap(key => {
      const value = component.getFirstPropertyValue(key);
      if (!value) return [];
      const text = String(value);
      partial ||= text.length > 4000;
      return [[key.toUpperCase(), text.slice(0, 4000)]];
    }),
  }));
  return { format: "ics", sections, partial };
}
