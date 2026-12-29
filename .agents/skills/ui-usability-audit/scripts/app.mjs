// Shared by seed.mjs and capture.mjs, and by scripts you write during an audit.
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

export const frontend = fileURLToPath(new URL("../../../../frontend/", import.meta.url));

/** Waits for the server that serve.sh started for this folder, and signs in to it. */
export async function openRun(dir) {
  if (!dir) throw new Error("the first argument is the run folder given to serve.sh");
  for (let tries = 0; ; tries++) {
    try {
      const { url, password } = JSON.parse(readFileSync(`${dir}/run.json`, "utf8"));
      if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(url)) throw new Error(`unexpected address ${url}`);
      // The password is this run's own, so no other server accepts it.
      return { url, session: await login(url, "demo@example.com", password) };
    } catch (error) {
      if (tries === 0) console.error(`Waiting up to 3 minutes for serve.sh in ${dir}`);
      if (tries >= 180) throw new Error(`nothing serves ${dir}: ${error.message}`);
      await new Promise(resolve => setTimeout(resolve, 1000));
    }
  }
}

export async function login(url, email, password) {
  const response = await fetch(`${url}/api/v1/users/login`, {
    method: "POST",
    redirect: "error",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ username: email, password }),
  });
  if (!response.ok) throw new Error(`login: ${response.status}`);
  const session = await response.json();
  if (!session.token || !session.attachmentToken) throw new Error("login: not a HomeBox session");
  return session;
}

/**
 * Opens a browser page.
 * session: from openRun() or login(); leave it out to be signed out.
 * theme: any theme in Profile. The app does not follow the system's dark mode by default.
 * serviceWorker: true for offline behaviour. A theme may then not apply.
 */
export async function openPage(
  url,
  { session, width = 1440, height, theme, browser = "chromium", serviceWorker = false } = {},
) {
  const playwright = createRequire(`${frontend}package.json`)("@playwright/test");
  const instance = await playwright[browser].launch();
  const phone = width < 600;
  const context = await instance.newContext({
    viewport: { width, height: height ?? (phone ? 844 : 900) },
    hasTouch: phone,
    ...(phone && browser !== "firefox" && { isMobile: true }),
    serviceWorkers: serviceWorker ? "allow" : "block",
  });
  if (session) {
    const cookie = (name, value, httpOnly = false) => ({ name, value, url, httpOnly, sameSite: "Lax" });
    await context.addCookies([
      cookie("hb.auth.token", session.token.replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true"),
      cookie("hb.auth.attachment_token", session.attachmentToken),
    ]);
  }
  if (theme) {
    // In this browser only: the account's saved settings stay as they are.
    await context.addInitScript(value => {
      const key = "homebox/preferences/location";
      localStorage.setItem(key, JSON.stringify({ ...JSON.parse(localStorage.getItem(key) ?? "{}"), theme: value }));
    }, theme);
    await context.route("**/api/v1/users/self/settings", async route => {
      if (route.request().method() !== "GET") return route.fulfill({ status: 200, json: { item: {} } });
      const response = await route.fetch();
      const body = await response.json();
      await route.fulfill({ response, json: { ...body, item: { ...body.item, theme } } });
    });
  }
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", error => errors.push(`crash: ${error.message}`));
  page.on("console", message => message.type() === "error" && errors.push(message.text()));
  return { page, errors, close: () => instance.close() };
}

/** Loads a page. For a slow or failing request, wait for the text or control you expect instead. */
export async function visit(page, address) {
  await page.goto(address);
  await page.waitForLoadState("networkidle", { timeout: 6000 }).catch(() => {});
  await page.waitForTimeout(600);
}
