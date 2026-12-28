import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, it, expect } from "vitest";
import requirements from "./e2e/adaptive-coverage.json";

const ids = (prefix: string, count: number) =>
  Array.from({ length: count }, (_, i) => prefix + String(i + 1).padStart(2, "0"));
const stories = ids("US", 38);
const journeys = ids("A", 18);
const manifest: Record<string, string[] | Record<string, string[]>> = requirements;
describe("adaptive item acceptance coverage", () => {
  it("maps every story and scenario, including no extra or orphaned IDs", () => {
    expect(Object.keys(manifest).sort()).toEqual([...journeys, ...stories]);
    const used = new Set<string>();
    for (const id of journeys) {
      const entries = manifest[id];
      if (!Array.isArray(entries)) throw new Error(id);
      expect(entries.length).toBeGreaterThan(0);
      for (const story of entries) {
        expect(stories).toContain(story);
        used.add(story);
      }
    }
    expect([...used].sort()).toEqual(stories);
  });
  it.each(stories)("%s resolves to registered tests", id => {
    const entries = manifest[id];
    if (!entries || Array.isArray(entries)) throw new Error(id);
    let count = 0;
    for (const [file, names] of Object.entries(entries)) {
      const text = readFileSync(resolve(__dirname, "../..", file), "utf8");
      for (const title of names) {
        const registration = file.endsWith(".go") ? "func " + title + "(t *testing.T) {" : 'test("' + title + '",';
        expect(text, file + " · " + title).toContain(registration);
        count++;
      }
    }
    expect(count).toBeGreaterThan(0);
  });
});
