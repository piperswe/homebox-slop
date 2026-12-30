import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const root = fileURLToPath(new URL("..", import.meta.url));

function uses(pattern: RegExp) {
  const found: Record<string, number> = {};
  for (const folder of ["components", "layouts", "pages"]) {
    for (const name of readdirSync(root + folder, { recursive: true, encoding: "utf8" })) {
      const file = `${folder}/${name}`;
      if (!/\.(vue|ts)$/.test(file) || file.startsWith("components/ui/")) continue;
      // Attributes may span lines, and hold arrow functions.
      const buttons = readFileSync(root + file, "utf8").match(/<Button\b(?:[^>"]|"[^"]*")*>/g) ?? [];
      const count = buttons.filter(button => pattern.test(button)).length;
      if (count) found[file] = count;
    }
  }
  return found;
}

describe("button variants", () => {
  it("keeps the solid red for the final button of a confirmation", () => {
    // ModalConfirm takes its colour from the question. Use destructive-outline to open one.
    expect(uses(/variant="(destructive"|[^"]*'destructive')/)).toEqual({
      "components/Receipt/Detail.vue": 1, // Final confirmation after opening the inline warning.
      "components/WipeInventoryDialog.vue": 1,
    });
  });

  it("uses the dark secondary button over a camera picture only", () => {
    expect(uses(/variant="(secondary"|[^"]*'secondary')/)).toEqual({
      "components/App/ScannerModal.vue": 1,
      "pages/box-finder.vue": 1,
    });
  });
});
