import postcss from "postcss";
import tailwindcss from "tailwindcss";
import { describe, expect, it, vi } from "vitest";
import config from "../tailwind.config.js";
import { buttonVariants } from "../components/ui/button";

vi.mock("../components/ui/button/Button.vue", () => ({ default: {} }));
vi.mock("../components/ui/button/ButtonGroup.vue", () => ({ default: {} }));

async function compile(classes: string) {
  const { css } = await postcss([
    tailwindcss({ ...config, safelist: [], content: [{ raw: classes }] } as never),
  ]).process("@tailwind utilities;", { from: undefined });
  return css.replace(/\s+/g, " ");
}

describe("destructive colours", () => {
  it("uses the readable red as text and the fill colour everywhere else", async () => {
    const css = await compile(
      "text-destructive text-destructive-foreground bg-destructive bg-destructive/10 border-destructive"
    );
    expect(css).toContain(".text-destructive { color: hsl(var(--row-foreground, var(--destructive-text)))");
    expect(css).toContain(".text-destructive-foreground { color: hsl(var(--destructive-foreground))");
    expect(css).toMatch(/\.bg-destructive \{[^}]*hsl\(var\(--destructive\)/);
    expect(css).toMatch(/\.bg-destructive\\\/10 \{[^}]*hsl\(var\(--destructive\)/);
    expect(css).toMatch(/\.border-destructive \{[^}]*hsl\(var\(--destructive\)/);
  });

  it("gives an outline button its own text colour, so it is not red inside an error", () => {
    expect(buttonVariants({ variant: "outline" }).split(" ")).toContain("text-foreground");
    expect(buttonVariants({ variant: "destructive-outline" }).split(" ")).toContain("text-destructive");
  });
});
