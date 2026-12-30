import { describe, expect, test } from "vitest";
import { listedZones, searchZones } from "./time-zones";

const zones = listedZones();

describe("time zones", () => {
  test("lists UTC once, beside the places", () => {
    expect(zones.filter(zone => zone === "UTC")).toHaveLength(1);
    expect(zones).toContain("America/Chicago");
  });

  test("finds a place by the start of its words, in any case", () => {
    expect(searchZones("new york", zones)).toEqual(["America/New_York"]);
    expect(searchZones("  CHICAGO ", zones)).toEqual(["America/Chicago"]);
    expect(searchZones("america/chi", zones)).toContain("America/Chicago");
    expect(searchZones("", zones)).toEqual(zones);
  });

  test("finds a zone by another of its names", () => {
    expect(searchZones("US/Central", zones)).toEqual(["America/Chicago"]);
    // Which of the two a browser lists depends on its age.
    for (const name of ["Kolkata", "Calcutta", "Asia/Kolkata"]) {
      const found = searchZones(name, zones);
      expect(found).toHaveLength(1);
      expect(found[0]).toMatch(/^Asia\/(Kolkata|Calcutta)$/);
    }
  });

  test("offers a zone that the browser knows but does not list, by its full name", () => {
    expect(zones).not.toContain("Etc/GMT+5");
    expect(searchZones("Etc/GMT+5", zones)).toEqual(["Etc/GMT+5"]);
    expect(searchZones("etc/gmt-8", zones)).toEqual(["Etc/GMT-8"]);
    // Its sign is the other way round from what people mean by it.
    expect(searchZones("GMT+5", zones)).toEqual([]);
  });

  test("finds nothing for what is no zone", () => {
    for (const text of ["Atlantis", "+05:00", "??"]) expect(searchZones(text, zones)).toEqual([]);
  });
});
