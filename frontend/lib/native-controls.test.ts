import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const root = fileURLToPath(new URL("..", import.meta.url));

// Files that may still contain native selects or checkboxes, with how many.
// Lower the number when you convert one; do not add a file.
const allowed: Record<string, number> = {
  // Takes part in form validation for the shared select, and is never seen.
  "components/Form/Select.vue": 1,
  // The vehicle Service tab, which is converted separately (#1482).
  "components/Garage/AppointmentsPanel.vue": 1,
  "components/Garage/CatalogPanel.vue": 5,
  "components/Garage/SchedulePanel.vue": 8,
  "components/Garage/ServiceEditor.vue": 15,
  "components/Garage/ServiceInvoiceForm.vue": 8,
};

describe("form controls", () => {
  it("uses the shared select and checkbox instead of native ones", () => {
    const found: Record<string, number> = {};
    for (const folder of ["components", "layouts", "pages"]) {
      for (const name of readdirSync(root + folder, { recursive: true, encoding: "utf8" })) {
        if (!name.endsWith(".vue")) continue;
        const count = readFileSync(`${root}${folder}/${name}`, "utf8").match(/<select\b|type="checkbox"/g)?.length;
        if (count) found[`${folder}/${name}`] = count;
      }
    }
    expect(found).toEqual(allowed);
  });
});
