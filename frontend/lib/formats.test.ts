import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, it } from "vitest";

const root = fileURLToPath(new URL("..", import.meta.url));

function uses(pattern: RegExp) {
  const found: Record<string, number> = {};
  for (const folder of ["components", "composables", "layouts", "lib", "pages", "stores"]) {
    for (const name of readdirSync(root + folder, { recursive: true, encoding: "utf8" })) {
      if (!/\.(vue|ts)$/.test(name) || name.endsWith(".test.ts") || name.startsWith("ptouch/pkg")) continue;
      const count = readFileSync(`${root}${folder}/${name}`, "utf8").match(pattern)?.length;
      if (count) found[`${folder}/${name}`] = count;
    }
  }
  return found;
}

// Write dates with fmtDate and its relatives in composables/use-formatters.ts, so that they follow the user's
// date format. Do not add a file here to show a date.
it("formats dates in one place", () => {
  expect(uses(/Intl\.DateTimeFormat|\.toLocale(?:Date|Time)String\(|\bnew Date\([^\n]*\)\.toLocaleString\(/g)).toEqual({
    "lib/datelib/formatDate.ts": 2,
    // Asks which time zone the browser is in.
    "composables/use-maintenance-writes.ts": 1,
    // Finds the instant that a local time stands for. The result is saved, not shown.
    "lib/garage-energy.ts": 1,
    // Asks for the browser's own zone, and for its name for a zone that somebody typed.
    "lib/time-zones.ts": 2,
  });
  expect(uses(/from "date-fns"/g)).toEqual({
    "composables/use-formatters.ts": 1,
    "lib/datelib/datelib.ts": 1,
    "lib/datelib/formatDate.ts": 1,
  });
});

// Write money with <Currency>, fmtMoney or fmtMinorMoney. They print a dash for an amount that is not known.
it("formats money in one place", () => {
  expect(uses(/style: "currency"/g)).toEqual({ "lib/money.ts": 2 });
  expect(uses(/(?::amount="|[mM]oney\()[^",\n)]*(?:\?\?|\|\|) 0\b/g)).toEqual({});
});

// Join the names of a place or tag with joinPath. A chevron icon is no separator either; <BreadcrumbSeparator> is.
it("writes paths in one way", () => {
  expect(uses(/" > "|" » "|" › "/g)).toEqual({});
  // Not places: choices, sizes, limits, connectors and pages. The Value page's CSV keeps its old separator.
  expect(uses(/\.join\(" \/ "\)/g)).toEqual({
    "components/AI/TestPanel.vue": 1,
    "components/Garage/SchedulePanel.vue": 2,
    "components/Garage/WheelsPanel.vue": 1,
    "components/Item/CablePanel.vue": 1,
    "lib/cable-transfer.ts": 1,
    "lib/garage-catalog.ts": 1,
    "lib/value/model.ts": 1,
    "pages/cables.vue": 1,
  });
});
