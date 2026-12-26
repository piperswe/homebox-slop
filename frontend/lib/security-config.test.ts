import { describe, expect, it } from "vitest";
import config from "../nuxt.config";

describe("development server security", () => {
  it("disables the optional Tailwind config viewer while its Koa dependency is affected", () => {
    expect(config.tailwindcss).toMatchObject({ viewer: false });
  });
});
