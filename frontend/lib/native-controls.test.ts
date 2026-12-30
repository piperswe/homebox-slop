import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const root = fileURLToPath(new URL("..", import.meta.url));

// Files that may contain native selects or checkboxes, with how many. Do not add one.
const allowed: Record<string, number> = {
  // Takes part in form validation for the shared select, and is never seen.
  "components/Form/Select.vue": 1,
};

describe("form controls", () => {
  it("uses the shared select and checkbox instead of native ones", () => {
    const found: Record<string, number> = {};
    const files = ["components", "layouts", "pages"].flatMap(folder =>
      readdirSync(root + folder, { recursive: true, encoding: "utf8" }).map(name => `${folder}/${name}`)
    );
    for (const file of [...files, "app.vue", "error.vue"]) {
      if (!file.endsWith(".vue")) continue;
      const count = readFileSync(root + file, "utf8").match(/<select\b|type="checkbox"/g)?.length;
      if (count) found[file] = count;
    }
    expect(found).toEqual(allowed);
  });

  it("keeps a label with a checkbox or switch 44 px high for a finger", () => {
    // The rule in main.css gives the label that height. A class of its own would win from it.
    const low: string[] = [];
    for (const folder of ["components", "layouts", "pages"]) {
      for (const name of readdirSync(root + folder, { recursive: true, encoding: "utf8" })) {
        if (!name.endsWith(".vue")) continue;
        const source = readFileSync(`${root}${folder}/${name}`, "utf8");
        for (const [label, classes = ""] of source.matchAll(
          /<label\b[^>]*?\bclass="([^"]*)"(?:(?!<\/label>)[^])*?<\/label>/gi
        )) {
          if (!/<(Checkbox|Switch)\b/.test(label)) continue;
          if (/(^|\s)min-h-/.test(classes) && !/(^|\s)(coarse:)?min-h-11(\s|$)/.test(classes)) {
            low.push(`${folder}/${name}: ${classes}`);
          }
        }
      }
    }
    expect(low).toEqual([]);
  });
});
