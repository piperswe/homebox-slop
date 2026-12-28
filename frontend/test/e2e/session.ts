import { test, type Page } from "@playwright/test";

export async function setSessionCookies(
  page: Page,
  session: { token: string; attachmentToken: string },
  baseURL = test.info().project.use.baseURL ?? "http://localhost:3000"
) {
  // WebKit rejects Domain=localhost cookies from HTTP responses. Install the
  // API login's session directly before loading an authenticated page.
  const base = new URL(baseURL);
  const path = base.pathname.endsWith("/") ? base.pathname : base.pathname + "/";
  const domain = base.hostname;
  const cookie = (name: string, value: string, httpOnly: boolean) => ({
    name,
    value,
    ...(path === "/" ? { url: base.origin } : { domain, path }),
    httpOnly,
    sameSite: "Lax" as const,
  });
  await page
    .context()
    .addCookies([
      cookie("hb.auth.token", session.token.replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true", false),
      cookie("hb.auth.attachment_token", session.attachmentToken, false),
    ]);
}
