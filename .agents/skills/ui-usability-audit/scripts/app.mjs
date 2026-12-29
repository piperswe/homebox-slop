// Shared by seed.mjs and capture.mjs, and by scripts you write during an audit.
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

export const frontend = fileURLToPath(new URL("../../../../frontend/", import.meta.url));

export async function login(base, email = "demo@example.com", password = "demodemo") {
  const response = await fetch(`${base}/api/v1/users/login`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ username: email, password }),
  });
  if (!response.ok) throw new Error(`login: ${response.status}`);
  return response.json();
}

/** Opens a browser page. `session` is what login() returned; leave it out to be signed out. */
export async function openPage(base, { session, width = 1440, height, dark = false, browser = "chromium" } = {}) {
  const playwright = createRequire(`${frontend}package.json`)("@playwright/test");
  const instance = await playwright[browser].launch();
  const phone = width < 600;
  const context = await instance.newContext({
    viewport: { width, height: height ?? (phone ? 844 : 900) },
    hasTouch: phone,
    ...(phone && browser !== "firefox" && { isMobile: true }),
    colorScheme: dark ? "dark" : "light",
    serviceWorkers: "block",
  });
  if (session) {
    const cookie = (name, value, httpOnly = false) => ({
      name,
      value,
      url: base,
      httpOnly,
      sameSite: "Lax",
    });
    await context.addCookies([
      cookie("hb.auth.token", session.token.replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true"),
      cookie("hb.auth.attachment_token", session.attachmentToken),
    ]);
  }
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", error => errors.push(`crash: ${error.message}`));
  page.on("console", message => message.type() === "error" && errors.push(message.text()));
  return { page, errors, close: () => instance.close() };
}

export async function visit(page, url) {
  await page.goto(url);
  await page.waitForLoadState("networkidle", { timeout: 6000 }).catch(() => {});
  await page.waitForTimeout(600);
}
