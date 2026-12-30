import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test("attachment search lists, downloads and links stored attachments", async ({ page }) => {
  const email = `attachment-search-${crypto.randomUUID()}@example.com`;
  const password = "Attachment search fixture password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Attachment search", email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());

  const created = await page.request.post("/api/v1/entities", { data: { name: "Torque wrench", quantity: 1 } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();
  const attachments = `/api/v1/entities/${id}/attachments`;
  const file = await page.request.post(attachments, {
    multipart: {
      file: { name: "torque-manual.txt", mimeType: "text/plain", buffer: Buffer.from("Tighten to 20 Nm") },
      type: "manual",
      name: "torque-manual.txt",
    },
  });
  expect(file.ok(), await file.text()).toBe(true);
  const external = await page.request.post(`${attachments}/external`, {
    data: { source_type: "link", external_id: "https://example.com/wrench", title: "Maker page" },
  });
  expect(external.ok(), await external.text()).toBe(true);

  // Each result builds its own URL, so an empty list never showed the crash.
  const check = async () => {
    const manual = page.getByRole("listitem").filter({ hasText: "torque-manual.txt" });
    const href = await manual.getByRole("link", { name: "Download" }).getAttribute("href");
    expect(href).toContain(`${attachments}/`);
    const download = await page.request.get(href!);
    expect(await download.text()).toBe("Tighten to 20 Nm");
    const link = page.getByRole("listitem").filter({ hasText: "Maker page" });
    const target = await link.getByRole("link", { name: "Open link" }).getAttribute("href");
    const redirect = await page.request.get(target!, { maxRedirects: 0 });
    expect(redirect.headers().location).toBe("https://example.com/wrench");
  };
  await page.goto("/attachment-search");
  await check();

  await page.goto("/items");
  await page.locator("summary", { hasText: "Filter by attachment" }).click();
  await page.getByRole("link", { name: "Browse attachments" }).click();
  await expect(page).toHaveURL(url => url.pathname === "/attachment-search");
  await check();
});
