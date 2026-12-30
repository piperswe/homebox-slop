import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, it } from "vitest";

const pages = fileURLToPath(new URL("../pages/", import.meta.url));

it("names the browser tab on every page, in one way", () => {
  const untitled: string[] = [];
  const other: string[] = [];
  for (const name of readdirSync(pages, { recursive: true, encoding: "utf8" }).sort()) {
    if (!name.endsWith(".vue")) continue;
    const source = readFileSync(pages + name, "utf8");
    if (!source.includes("usePageTitle(")) untitled.push(name);
    if (/<Title\b|useHead\(|useSeoMeta\(/.test(source)) other.push(name);
  }
  expect(other).toEqual([]);
  expect(untitled).toEqual([
    // Only sends you on.
    "a/[id].vue",
    // Sends you on, or DetailStatus says what is missing.
    "garage/[id].vue",
    // ItemShell names the item.
    "item/[id]/index.vue",
    "item/[id]/index/maintenance.vue",
    "items.vue",
    // The addresses of the pages that "Print labels" replaced send you there.
    "label-templates/batch.vue",
    "label-templates/queue.vue",
    "label/[id].vue",
    "location/[id]/index.vue",
    "reports/label-generator.vue",
  ]);
});
