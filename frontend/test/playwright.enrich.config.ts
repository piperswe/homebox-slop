import { defineConfig } from "@playwright/test";
import base from "./playwright.config";

export default defineConfig({
  ...base,
  testMatch: "**/*.enrich.browser.spec.ts",
  testIgnore: [],
  projects: base.projects?.filter(p => p.name === "chromium"),
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: "list",
});
