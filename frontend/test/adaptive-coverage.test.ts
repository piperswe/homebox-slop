import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, it, expect } from "vitest";
import requirements from "./e2e/adaptive-coverage.json";

const ids = (prefix: string, count: number) =>
  Array.from({ length: count }, (_, i) => prefix + String(i + 1).padStart(2, "0"));
const stories = ids("US", 38);
const journeys = ids("A", 18);
type Tests = Record<string, string[]>;
type Scenario = { stories: string[]; tests: Tests };
const manifest: Record<string, Tests | Scenario> = requirements;
function mapped(id: string) {
  const entry = manifest[id];
  if (!entry) throw Error(id);
  return (id.startsWith("A") ? (entry as Scenario).tests : entry) as Tests;
}

describe("adaptive item acceptance coverage", () => {
  it("maps every story and scenario, including no extra or orphaned IDs", () => {
    expect(Object.keys(manifest).sort()).toEqual([...journeys, ...stories]);
    const used = new Set<string>();
    for (const id of journeys) {
      const scenario = manifest[id] as Scenario;
      expect(scenario.stories.length).toBeGreaterThan(0);
      for (const story of scenario.stories) {
        expect(stories).toContain(story);
        used.add(story);
        expect(
          Object.entries(mapped(story)).some(([path, names]) =>
            names.some(name => scenario.tests[path]?.includes(name))
          ),
          id + " " + story
        ).toBe(true);
      }
    }
    expect([...used].sort()).toEqual(stories);
  });
  it.each([...stories, ...journeys])("%s resolves to registered tests", id => {
    let count = 0;
    for (const [file, names] of Object.entries(mapped(id))) {
      const text = readFileSync(resolve(__dirname, "../..", file), "utf8");
      for (const title of names) {
        if (file.endsWith(".go")) {
          expect(text, file).toContain("func " + title + "(t *testing.T) {");
        } else {
          const registration = 'test("' + title + '",';
          const start = text.indexOf(registration);
          expect(start, file + " · " + title).toBeGreaterThanOrEqual(0);
          const body = text.slice(start).split(/\n\s*test\s*\(/, 1)[0]!;
          expect(body, title).not.toMatch(/test\.(skip|fixme)\(\s*(?:true\b|["']|\))/);
        }
        count++;
      }
    }
    expect(count).toBeGreaterThan(0);
  });
});
