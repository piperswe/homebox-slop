import { readFileSync } from "node:fs";
import { compile, createSSRApp, h } from "vue";
import { parse } from "vue/compiler-sfc";
import { renderToString } from "vue/server-renderer";
import { expect, it } from "vitest";
import en from "../../locales/en.json";

// Render the card's actual template, as ItemPanel.test.ts does: the Vitest
// configuration runs in Node, without Nuxt auto-imports or a DOM.
async function render(hidden: boolean, valuation = false, receipt?: { candidates: unknown[] }) {
  const source = readFileSync(new URL("./QuestionCard.vue", import.meta.url), "utf8");
  const template = parse(source).descriptor.template!.content;
  const t = (key: string) =>
    key.split(".").reduce<unknown>((obj, k) => (obj as Record<string, unknown>)?.[k], en) ?? key;
  const app = createSSRApp({
    render: compile(template, { comments: false }),
    setup: () => ({
      q: { ID: "q", EntityID: "item", Prompt: "Replace the value?", Current: "OLD1", Proposed: "NEW2" },
      hidden,
      valuation: valuation ? { amount: 0, currency: "USD", justification: "<img src=x>" } : null,
      fmtMoney: () => "USD 0",
      needsNote: valuation,
      invalidNote: valuation,
      receipt,
      warranty: undefined,
      purchase: {},
      fmtDate: (s: string) => s,
      available: new Set(["line1"]),
      actions: receipt
        ? [{ ID: "none", Label: "None" }]
        : [
            { ID: "apply", Label: "Apply" },
            { ID: "keep", Label: "Keep current value" },
          ],
      evidence: [],
      shown: (v: unknown) => String(v),
      note: "",
      busy: false,
      readOnly: false,
      error: "",
      t,
      api: { authURL: (path: string) => path },
      reveal: () => {},
      answer: () => {},
    }),
  });
  for (const name of ["Button", "Input", "NuxtLink"]) app.component(name, (_, ctx) => h("span", ctx.slots.default?.()));
  return renderToString(app);
}

it("offers to show identifiers, and no answer, while a vehicle serial is withheld", async () => {
  const html = await render(true);
  expect(html).toContain(en.enrich.identifiers_hidden);
  expect(html).toContain(en.garage.show_identifiers);
  for (const absent of ["Apply", "Keep current value", "OLD1", "NEW2"]) expect(html).not.toContain(absent);
});

it("shows both values and the choices once nothing is withheld", async () => {
  const html = await render(false);
  for (const present of ["OLD1", "NEW2", "Apply", "Keep current value"]) expect(html).toContain(present);
  expect(html).not.toContain(en.enrich.identifiers_hidden);
});

it("asks for identifiers on the reveal and carries the choice into the answer", () => {
  const source = readFileSync(new URL("./QuestionCard.vue", import.meta.url), "utf8");
  expect(source).toMatch(/enrich\.questions\([^)]*identifiers: true/s);
  expect(source).toMatch(/identifiers: !!revealed\.value/);
});

it("shows zero and escapes the value explanation", async () => {
  const html = await render(false, true);
  expect(html).toContain("USD 0");
  expect(html).toContain("&lt;img src=x&gt;");
  expect(html).not.toContain("<img");
});

it("keeps the reason and decline action visible for a line that cannot be claimed", async () => {
  const html = await render(false, false, {
    candidates: [
      { id: "line1", eligible: false, reason: "Already claimed", description: "Lamp" },
      { id: "line2", eligible: true, description: "Not offered" },
    ],
  });
  expect(html).toContain("Already claimed");
  expect(html).toContain(en.receipts.none);
  expect(html).not.toContain(en.receipts.use_line);
});
