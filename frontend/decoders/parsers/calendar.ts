import ICAL from "ical.js";
import { MAX_PAGES, type PreviewSection } from "./types";

export function calendar(text: string): PreviewSection[] {
  const root = new ICAL.Component(ICAL.parse(text));
  return root
    .getAllSubcomponents()
    .filter(component => ["vevent", "vtodo", "vjournal"].includes(component.name))
    .slice(0, MAX_PAGES)
    .map(component => ({
      title: String(component.getFirstPropertyValue("summary") ?? component.name),
      rows: ["dtstart", "dtend", "due", "location", "description", "rrule"].flatMap(key => {
        const value = component.getFirstPropertyValue(key);
        return value ? [[key.toUpperCase(), String(value).slice(0, 4000)]] : [];
      }),
    }));
}
