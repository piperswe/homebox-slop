import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

/** A minimal but well-formed PDF with one line of text on each page. */
function makePdf(pageCount: number, { locked = false } = {}): Buffer {
  const pageIds = Array.from({ length: pageCount }, (_, i) => 4 + i * 2);
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    `<< /Type /Pages /Kids [${pageIds.map(id => `${id} 0 R`).join(" ")}] /Count ${pageCount} >>`,
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
  ];
  for (const [i, id] of pageIds.entries()) {
    const content = `BT /F1 48 Tf 40 300 Td (Page ${i + 1}) Tj ET`;
    objects.push(
      `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 3 0 R >> >> /Contents ${id + 1} 0 R >>`,
      `<< /Length ${content.length} >>\nstream\n${content}\nendstream`
    );
  }

  // An encryption dictionary whose keys match no password, so readers have to ask.
  let trailer = "";
  if (locked) {
    const key = `<${"ab".repeat(32)}>`;
    objects.push(`<< /Filter /Standard /V 1 /R 2 /O ${key} /U ${key} /P -4 >>`);
    trailer = ` /Encrypt ${objects.length} 0 R /ID [<${"00".repeat(16)}> <${"00".repeat(16)}>]`;
  }

  let body = "%PDF-1.4\n";
  const offsets = objects.map((object, i) => {
    const offset = body.length;
    body += `${i + 1} 0 obj\n${object}\nendobj\n`;
    return offset;
  });
  const xref = body.length;
  body += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
  body += offsets.map(offset => `${String(offset).padStart(10, "0")} 00000 n \n`).join("");
  body += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R${trailer} >>\nstartxref\n${xref}\n%%EOF\n`;

  return Buffer.from(body, "latin1");
}

type Fixture = { token: string; attachmentToken: string; locationId: string; itemId: string };

async function api(request: APIRequestContext, token: string, method: "get" | "post", path: string, body?: unknown) {
  const response = await request[method](`/api/v1${path}`, {
    headers: token ? { Authorization: token } : {},
    ...(body === undefined ? {} : { data: body }),
  });

  expect(response.ok(), `${method.toUpperCase()} ${path} -> ${response.status()} ${await response.text()}`).toBe(true);

  return response.status() === 204 ? null : response.json();
}

async function upload(
  request: APIRequestContext,
  token: string,
  entityId: string,
  name: string,
  file: Buffer,
  { mimeType = "application/pdf", type = "manual" } = {}
) {
  const response = await request.post(`/api/v1/entities/${entityId}/attachments`, {
    headers: { Authorization: token },
    multipart: {
      file: { name, mimeType, buffer: file },
      type,
      name,
    },
  });
  expect(response.ok(), `upload ${name} -> ${response.status()} ${await response.text()}`).toBe(true);
}

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhWpEfQAAAABJRU5ErkJggg==",
  "base64"
);

// The demo account the e2e server seeds (HBOX_DEMO). Registering throwaway users instead
// would push the suite over the registration rate limit.
const EMAIL = "demo@example.com";
const PASSWORD = "demodemo";

let workerUser: Pick<Fixture, "token" | "attachmentToken"> | undefined;

async function seed(request: APIRequestContext): Promise<Fixture> {
  workerUser ??= (await api(request, "", "post", "/users/login", {
    username: EMAIL,
    password: PASSWORD,
    stayLoggedIn: false,
  })) as Pick<Fixture, "token" | "attachmentToken">;
  const { token } = workerUser;

  const entityTypes = await api(request, token, "get", "/entity-types");
  const typeId = (isLocation: boolean) =>
    (entityTypes.items ?? entityTypes).find((type: { isLocation: boolean }) => type.isLocation === isLocation).id;
  const entity = (name: string, isLocation: boolean, parentId?: string) =>
    api(request, token, "post", "/entities", {
      name,
      description: "",
      quantity: 1,
      tagIds: [],
      parentId,
      entityTypeId: typeId(isLocation),
    });

  const location = await entity("PDF Test Location", true);
  const item = await entity("PDF Test Item", false, location.id);

  return { ...workerUser, locationId: location.id, itemId: item.id };
}

async function openAuthenticatedPage(page: Page, fixture: Fixture, route: string) {
  await setSessionCookies(page, fixture);
  await page.goto(route, { waitUntil: "domcontentloaded" });
  await expect(page).toHaveURL(route);
}

/** True once something other than the blank page has been painted on the canvas. */
function hasInk(canvas: HTMLCanvasElement): boolean {
  if (!canvas.width || !canvas.height) return false;
  const { data } = canvas.getContext("2d")!.getImageData(0, 0, canvas.width, canvas.height);
  for (let i = 0; i < data.length; i += 4) {
    if (data[i + 3]! > 0 && data[i]! < 128) return true;
  }
  return false;
}

// Concurrent attachment writes hit SQLITE_BUSY against a sqlite backend.
test.describe.configure({ mode: "serial" });

test.describe("Text attachment viewer", () => {
  test.use({ serviceWorkers: "block" });
  const content = "<script>Example</script>\nRésumé\n  Indented line";

  for (const view of ["item", "item edit", "location", "location edit"] as const) {
    test(`displays text from the ${view} page`, async ({ page, request }) => {
      const fixture = await seed(request);
      const id = view.startsWith("item") ? fixture.itemId : fixture.locationId;
      await upload(request, fixture.token, id, "notes.TXT", Buffer.from(content), {
        mimeType: "text/plain",
        type: view.startsWith("location") ? "photo" : "manual",
      });

      await openAuthenticatedPage(
        page,
        fixture,
        `/${view.split(" ")[0]}/${id}${view.endsWith("edit") ? "/edit" : "?tab=attachments"}`
      );
      await page.getByRole("button", { name: "View text file" }).click();

      const dialog = page.getByRole("dialog", { name: "notes.TXT" });
      const text = dialog.locator("pre");
      await expect(text).toBeVisible();
      expect(await text.textContent()).toBe(content);
      await expect(text.locator("script")).toHaveCount(0);
      await expect(dialog.getByRole("link", { name: "Download" })).toHaveAttribute("download", "notes.TXT");
      await dialog.getByRole("button", { name: "Close" }).click();
      await expect(dialog).toBeHidden();
    });
  }

  test("keeps an SVG photo in the location gallery", async ({ page, request }) => {
    const fixture = await seed(request);
    const svg = '<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24"><rect width="24" height="24"/></svg>';
    await upload(request, fixture.token, fixture.locationId, "logo.svg", Buffer.from(svg), {
      mimeType: "image/svg+xml",
      type: "photo",
    });
    await openAuthenticatedPage(page, fixture, `/location/${fixture.locationId}?tab=attachments`);
    const photo = page.locator('img[src*="/attachments/"]').first();
    await expect(photo).toBeVisible();
    await expect.poll(() => photo.evaluate(img => (img as HTMLImageElement).naturalWidth)).toBe(24);
    await expect(page.getByRole("button", { name: "View text file" })).toHaveCount(0);
  });

  test("offers a download when the text preview request fails", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "unavailable.txt", Buffer.from("Workshop notes"), {
      mimeType: "text/plain",
    });
    await page.route(`**/api/v1/entities/${fixture.itemId}/attachments/*`, route =>
      route.fulfill({ status: 200, contentType: "text/html", body: "Sign in" })
    );
    await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}?tab=attachments`);
    await page.getByRole("button", { name: "View text file" }).click();
    const dialog = page.getByRole("dialog", { name: "unavailable.txt" });
    await expect(dialog.getByRole("alert")).toHaveText(
      "This text file could not be displayed. You can still download it."
    );
    await expect(dialog.getByRole("link", { name: "Download" })).toBeVisible();
  });
});

test.describe("PDF attachment viewer", () => {
  for (const view of ["item", "item edit", "location", "location edit"] as const) {
    test(`renders a PDF from the ${view} page`, async ({ page, request }) => {
      const fixture = await seed(request);
      const id = view.startsWith("item") ? fixture.itemId : fixture.locationId;
      await upload(request, fixture.token, id, "manual.pdf", makePdf(3));

      await openAuthenticatedPage(
        page,
        fixture,
        `/${view.split(" ")[0]}/${id}${view.endsWith("edit") ? "/edit" : "?tab=attachments"}`
      );
      await page.getByRole("button", { name: "View PDF" }).click();

      const dialog = page.getByRole("dialog", { name: "manual.pdf" });
      await expect(dialog.getByTestId("pdf-page")).toHaveCount(3);
      const canvas = dialog.locator("canvas").first();
      await expect(canvas).toBeVisible();
      await expect.poll(() => canvas.evaluate(hasInk)).toBe(true);

      await expect(dialog.getByText("3 pages", { exact: true })).toBeVisible();

      // Zooming re-renders the page at the larger size. The canvas is replaced when that
      // happens, so measure the page holding it.
      const holder = dialog.getByTestId("pdf-page").first();
      const before = (await holder.boundingBox())!.width;
      await dialog.getByRole("button", { name: "Zoom in" }).click();
      await expect.poll(async () => (await holder.boundingBox())!.width).toBeGreaterThan(before);
      await expect.poll(() => canvas.evaluate(hasInk)).toBe(true);

      await dialog.getByRole("button", { name: "Close" }).click();
      await expect(dialog).toBeHidden();
    });
  }

  // A page is redrawn whenever its width changes, so it must not change while opening.
  // Browsers without `scrollbar-gutter` used to shrink it once the scrollbar appeared.
  test("lays pages out at their final width straight away", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "manual.pdf", makePdf(3));

    await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}?tab=attachments`);
    await page.evaluate(() => {
      const widths = new Set<string>();
      Object.assign(window, { widths });
      new MutationObserver(() => {
        const first = document.querySelector<HTMLElement>("[data-testid=pdf-page]");
        if (first) widths.add(first.style.width);
      }).observe(document.body, { attributes: true, childList: true, subtree: true });
    });
    await page.getByRole("button", { name: "View PDF" }).click();

    const dialog = page.getByRole("dialog", { name: "manual.pdf" });
    await expect.poll(() => dialog.locator("canvas").first().evaluate(hasInk)).toBe(true);
    const widths = await page.evaluate(() => [...(window as unknown as { widths: Set<string> }).widths]);
    expect(widths).toHaveLength(1);
  });

  test("draws the next page before it is scrolled to", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "manual.pdf", makePdf(3));

    await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}?tab=attachments`);
    await page.getByRole("button", { name: "View PDF" }).click();

    // At half size the second page starts just below the fold.
    const dialog = page.getByRole("dialog", { name: "manual.pdf" });
    await dialog.getByRole("button", { name: "Zoom out" }).click();
    await dialog.getByRole("button", { name: "Zoom out" }).click();
    await expect(dialog.getByTestId("pdf-page").nth(1).locator("canvas")).toBeAttached();
  });

  test("deletes the attachment from the viewer", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "old-receipt.pdf", makePdf(1));

    await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}?tab=attachments`);
    await page.getByRole("button", { name: "View PDF" }).click();
    const dialog = page.getByRole("dialog", { name: "old-receipt.pdf" });
    await dialog.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Delete attachment" }).click();

    await expect(dialog).toBeHidden();
    await expect(page.getByRole("button", { name: "View PDF" })).toHaveCount(0);
  });

  test("offers the download when a PDF cannot be read", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "broken.pdf", Buffer.from("%PDF-1.4\nnot really"));

    await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}?tab=attachments`);
    await page.getByRole("button", { name: "View PDF" }).click();

    const dialog = page.getByRole("dialog", { name: "broken.pdf" });
    await expect(dialog.getByRole("alert")).toBeVisible();
    await expect(dialog.getByRole("link", { name: "Download" })).toBeVisible();
  });

  test("says why a password protected PDF cannot be shown", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "locked.pdf", makePdf(1, { locked: true }));

    await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}?tab=attachments`);
    await page.getByRole("button", { name: "View PDF" }).click();

    const dialog = page.getByRole("dialog", { name: "locked.pdf" });
    await expect(dialog.getByRole("alert")).toContainText("password protected");
    await expect(dialog.getByRole("link", { name: "Download" })).toBeVisible();
  });
});

// The image viewer has to be mounted by each page that opens it, like the PDF viewer.
test("views a photo from the location edit page", async ({ page, request }) => {
  const fixture = await seed(request);
  await upload(request, fixture.token, fixture.locationId, "shelf.png", PNG, { mimeType: "image/png", type: "photo" });

  await openAuthenticatedPage(page, fixture, `/location/${fixture.locationId}/edit`);
  await page.locator("li", { hasText: "shelf.png" }).getByRole("button", { name: "View image", exact: true }).click();

  await expect(page.getByRole("dialog").locator("img")).toBeVisible();
});

test.describe("attachment save failure", () => {
  // Playwright routing must own the mocked request, not the offline worker.
  test.use({ serviceWorkers: "block" });

  for (const kind of ["item", "location"] as const) {
    test(`failed attachment save remains retryable in the ${kind} editor`, async ({ page, request }) => {
      const fixture = await seed(request);
      const id = kind === "item" ? fixture.itemId : fixture.locationId;
      await upload(request, fixture.token, id, "retry.pdf", makePdf(1));
      await page.route(`**/api/v1/entities/${id}/attachments/*/metadata`, async route => {
        if (route.request().method() === "PATCH") {
          await route.fulfill({ status: 400, json: { error: "Unable to save attachment" } });
        } else {
          await route.continue();
        }
      });
      await openAuthenticatedPage(page, fixture, `/${kind}/${id}/edit`);
      await page.locator("li", { hasText: "retry.pdf" }).getByRole("button", { name: "Edit" }).click();
      const dialog = page.getByRole("dialog");
      await dialog.getByLabel("Attachment title").fill("Retry title");
      const failed = page.waitForResponse(
        response =>
          response.request().method() === "PATCH" &&
          new URL(response.url()).pathname.startsWith(`/api/v1/entities/${id}/attachments/`)
      );
      await dialog.getByRole("button", { name: "Save", exact: true }).click();
      expect((await failed).status()).toBe(400);
      await expect(page.getByText("Could not save the attachment", { exact: false })).toBeVisible();
      await expect(dialog.getByLabel("Attachment title")).toHaveValue("Retry title");
      await expect(dialog.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
    });
  }
});

test.describe("viewer delete response ownership", () => {
  test.use({ serviceWorkers: "block" });
  for (const kind of ["pdf", "image"] as const) {
    test(`${kind} does not accept a proxy's 200 response as a deletion`, async ({ page, request }) => {
      const fixture = await seed(request);
      const name = kind === "pdf" ? "proxy.pdf" : "proxy.png";
      await upload(
        request,
        fixture.token,
        fixture.itemId,
        name,
        kind === "pdf" ? makePdf(1) : PNG,
        kind === "pdf" ? undefined : { mimeType: "image/png", type: "photo" }
      );
      await page.route(`**/api/v1/entities/${fixture.itemId}/attachments/*`, async route => {
        if (route.request().method() === "DELETE")
          await route.fulfill({
            status: 200,
            contentType: "text/html",
            body: "<html>Sign in</html>",
          });
        else await route.continue();
      });
      await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}/edit`);
      const row = page.locator("li", { hasText: name });
      if (kind === "pdf") await row.getByRole("button", { name: "View PDF" }).click();
      else await row.getByRole("button", { name: "View image", exact: true }).click();
      const dialog = page.getByRole("dialog");
      await dialog.getByRole("button", { name: "Delete", exact: true }).click();
      await page.getByRole("button", { name: "Delete attachment", exact: true }).click();
      await expect(page.getByText("Failed to delete attachment", { exact: false })).toBeVisible();
      await expect(dialog).toHaveAttribute("data-state", "open");
      await expect(row).toBeVisible();
    });

    test(`${kind} late deletion cannot close a reused viewer or delete the new target`, async ({ page, request }) => {
      const fixture = await seed(request);
      const ext = kind === "pdf" ? "pdf" : "png";
      for (const name of ["first", "second"])
        await upload(
          request,
          fixture.token,
          fixture.itemId,
          `${name}.${ext}`,
          kind === "pdf" ? makePdf(1) : PNG,
          kind === "pdf" ? undefined : { mimeType: "image/png", type: "photo" }
        );
      const detail = await api(request, fixture.token, "get", `/entities/${fixture.itemId}`);
      const first = detail.attachments.find((a: { title: string }) => a.title === `first.${ext}`).id;
      const second = detail.attachments.find((a: { title: string }) => a.title === `second.${ext}`).id;
      let release!: () => void;
      const wait = new Promise<void>(resolve => (release = resolve));
      const deletes: string[] = [];
      await page.route(`**/api/v1/entities/${fixture.itemId}/attachments/*`, async route => {
        if (route.request().method() === "DELETE") {
          deletes.push(new URL(route.request().url()).pathname.split("/").pop()!);
          await wait;
          await route.fulfill({ status: 204 });
        } else await route.continue();
      });
      await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}/edit`);
      const open = async (name: string) => {
        const row = page.locator("li", { hasText: `${name}.${ext}` });
        if (kind === "pdf") await row.getByRole("button", { name: "View PDF" }).click();
        else await row.getByRole("button", { name: "View image", exact: true }).click();
      };
      await open("first");
      const dialog = page.getByRole("dialog");
      await dialog.getByRole("button", { name: "Delete", exact: true }).click();
      await expect(page.getByRole("alertdialog")).toBeVisible();
      // Even an injected click at the other opener cannot replace the active
      // target while the global confirmation alert owns the foreground.
      const secondOpener = page
        .locator("li", { hasText: `second.${ext}` })
        .getByRole("button", { name: kind === "pdf" ? "View PDF" : "View image", exact: true, includeHidden: true });
      await secondOpener.dispatchEvent("click");
      expect(deletes).toEqual([]);
      await page.getByRole("button", { name: "Delete attachment", exact: true }).click();
      await expect.poll(() => deletes).toEqual([first]);
      await dialog.getByRole("button", { name: "Close", exact: true }).click();
      await open("second");
      await expect(dialog.getByRole("link", { name: "Download" })).toHaveAttribute("href", new RegExp(second));
      const response = page.waitForResponse(res => res.request().method() === "DELETE");
      release();
      await response;
      await expect(page.getByText("Attachment deleted", { exact: false })).toBeVisible();
      await expect(dialog).toHaveAttribute("data-state", "open");
      await expect(dialog.getByRole("link", { name: "Download" })).toHaveAttribute("href", new RegExp(second));
      await expect(page.locator("li", { hasText: `first.${ext}` })).toHaveCount(0);
      expect(deletes).toEqual([first]);
    });
  }

  test("image deletion from the edit tab updates the details page after the opener unmounts", async ({
    page,
    request,
  }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "cross-tab.png", PNG, {
      mimeType: "image/png",
      type: "photo",
    });
    const detail = await api(request, fixture.token, "get", `/entities/${fixture.itemId}`);
    const photoId = detail.attachments.find((a: { title: string }) => a.title === "cross-tab.png").id;
    const deletes: string[] = [];
    await page.route(`**/api/v1/entities/${fixture.itemId}/attachments/*`, async route => {
      if (route.request().method() === "DELETE") {
        deletes.push(new URL(route.request().url()).pathname.split("/").pop()!);
        // This is a synthetic response; no real DELETE ever reaches the server.
        await route.fulfill({ status: 204 });
      } else await route.continue();
    });
    await openAuthenticatedPage(page, fixture, `/item/${fixture.itemId}?tab=attachments`);
    await expect(page.getByRole("img", { name: "Photo", exact: true })).toHaveCount(1);
    await page.getByRole("link", { name: "Edit", exact: true }).click();
    await page
      .locator("li", { hasText: "cross-tab.png" })
      .getByRole("button", { name: "View image", exact: true })
      .click();
    await page.goBack();
    await expect(page).toHaveURL(`/item/${fixture.itemId}?tab=attachments`);
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    await dialog.getByRole("button", { name: "Delete", exact: true }).click();
    await page.getByRole("button", { name: "Delete attachment", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("img", { name: "Photo", exact: true })).toHaveCount(0);
    expect(deletes).toEqual([photoId]);
  });
});
