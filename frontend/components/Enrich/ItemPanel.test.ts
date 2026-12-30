import { readFileSync } from "node:fs";
import { compile, createSSRApp, h } from "vue";
import { parse } from "vue/compiler-sfc";
import { renderToString } from "vue/server-renderer";
import { expect, it } from "vitest";
import en from "../../locales/en.json";

// Render the actual panel template with a projected status. The repository's
// Vitest configuration runs in Node, without Nuxt auto-imports or a DOM.
it("labels each stage state and shows the question on the waiting stage", async () => {
  const source = readFileSync(new URL("./ItemPanel.vue", import.meta.url), "utf8");
  const template = parse(source).descriptor.template!.content;
  const states = [
    "queued",
    "running",
    "waiting",
    "blocked",
    "verified",
    "not_applicable",
    "unresolved",
    "search_exhausted",
    "retry",
  ] as const;
  const stages = Object.keys(en.enrich.stage);
  const run = {
    ID: "one",
    BatchID: "batch",
    State: "waiting",
    Stages: states.map((State, i) => ({ Stage: stages[i], State })),
  };
  const status = {
    value: {
      amount: 0,
      currency: "USD",
      basis: "Limited evidence",
      lines: ["<img src=x>", "![photo](https://example.test)"],
      links: [],
    },
    run,
    questions: [{ ID: "q", RunID: "one", Stage: stages[2], Prompt: "Replace the value?" }],
  };
  const t = (key: string) =>
    key.split(".").reduce<unknown>((obj, k) => (obj as Record<string, unknown>)?.[k], en) ?? key;
  const app = createSSRApp({
    render: compile(template, { comments: false }),
    setup: () => ({
      duplicates: [],
      status,
      run,
      stages: run.Stages,
      readOnly: false,
      questions: status.questions,
      t,
      runs: [],
      itemId: "item",
      preview: false,
      fmtMoney: () => "USD 0",
      fmtDate: () => "",
      cost: () => "",
      reason: () => "",
      attemptFor: () => [],
      report: null,
      error: "",
      busy: false,
      attemptId: "",
      more: false,
    }),
  });

  for (const name of ["Button", "NuxtLink", "Badge"]) app.component(name, (_, ctx) => h("span", ctx.slots.default?.()));
  app.component("QuestionCard", props => h("p", props.question.Prompt));
  const html = await renderToString(app);
  expect(html).toContain("USD 0");
  expect(html).toContain("&lt;img src=x&gt;");
  expect(html).not.toContain("<img");
  for (const state of states) expect(html).toContain(en.enrich.state[state]);
  expect(html).toContain("Replace the value?");
});
