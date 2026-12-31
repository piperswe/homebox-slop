import { expect, test, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

async function registerOwner(page: Page) {
  const email = `backup-${crypto.randomUUID()}@example.com`;
  const password = "Backup fixture password";
  await expect(async () => {
    const response = await page.request.post("/api/v1/users/register", {
      data: { name: "Backup Owner", email, password },
    });
    expect(response.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
}

test("fast completion events refresh jobs and type IDs without showing an import download", async ({ page }) => {
  await registerOwner(page);
  let completed = false;
  const socket = Promise.withResolvers<import("@playwright/test").WebSocketRoute>();
  await page.routeWebSocket(
    url => url.pathname === "/api/v1/ws/events",
    connection => {
      connection.connectToServer();
      socket.resolve(connection);
    }
  );
  const oldTypes = await (await page.request.get("/api/v1/entity-types")).json();
  const newTypes = oldTypes.map((type: { id: string }) => ({ ...type, id: crypto.randomUUID() }));
  await page.route("**/api/v1/entity-types", route => route.fulfill({ json: completed ? newTypes : oldTypes }));
  await page.route("**/api/v1/group/exports", route =>
    route.fulfill({
      json: {
        items: [
          {
            id: "restore",
            kind: "import",
            status: completed ? "completed" : "running",
            progress: 10,
            createdAt: "2026-12-26T00:00:00Z",
            sizeBytes: 1234,
            artifactPath: "imports/fixture.zip",
          },
          {
            id: "backup",
            kind: "export",
            status: "completed",
            progress: 100,
            createdAt: "2026-12-26T00:00:00Z",
            sizeBytes: 1234,
            artifactPath: "exports/fixture.zip",
          },
        ],
      },
    })
  );
  await page.goto("/collection/tools");
  const connection = await socket.promise;
  await expect(page.getByRole("row").filter({ hasText: "running" })).toBeVisible();
  const next = page.waitForResponse(response => response.url().endsWith("/api/v1/group/exports"));
  connection.send(JSON.stringify({ event: "import.mutation" }));
  await next;
  completed = true;
  connection.send(JSON.stringify({ event: "import.mutation" }));
  await expect(page.getByRole("row").filter({ hasText: "running" })).toHaveCount(0);
  await expect(page.getByRole("row").filter({ hasText: "completed" })).toHaveCount(2);
  await expect(page.getByRole("link", { name: "Download" })).toHaveCount(1);
  await expect(page.getByRole("link", { name: "Download" })).toHaveAttribute("href", /backup\/download/);
  await page.route("**/api/v1/entities", route =>
    route.request().method() === "POST" ? route.fulfill({ status: 422, json: {} }) : route.fallback()
  );
  await page.getByRole("button", { name: "Add", exact: true }).first().click();
  await page.getByRole("menuitem", { name: "Location", exact: true }).click();
  await page.getByLabel(/^Location name/).fill("Restored type fixture");
  const submitted = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith("/api/v1/entities"));
  await page.getByRole("button", { name: "Add", exact: true }).last().click();
  expect((await submitted).postDataJSON().entityTypeId).toBe(
    newTypes.find((type: { isLocation: boolean }) => type.isLocation).id
  );
});

test("CSV import reports failures without success and clears the picker on success", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/tools");
  let attempts = 0;
  await page.route("**/api/v1/entities/import", route => {
    attempts++;
    return route.fulfill({ status: attempts === 1 ? 422 : 200, json: {} });
  });
  const open = page.getByRole("button", { name: "Import inventory" });
  await open.click();
  const dialog = page.getByRole("dialog", { name: "Import CSV file" });
  const submit = dialog.getByRole("button", { name: "Import inventory" });
  await dialog
    .locator("input[type=file]")
    .setInputFiles({ name: "test.csv", mimeType: "text/csv", buffer: Buffer.from("name\nfixture") });
  await submit.click();
  await expect(page.getByText("Import failed. Please try again later.")).toBeVisible();
  await expect(page.getByText("Import successful!")).toHaveCount(0);
  await expect(submit).toBeEnabled();
  await submit.click();
  await expect(page.getByText("Import successful!")).toBeVisible();
  await expect(dialog).not.toBeVisible();
  await open.click();
  await expect(submit).toBeDisabled();
});

test("a backup network failure produces an error toast", async ({ page }) => {
  await registerOwner(page);
  await page.goto("/collection/tools");
  await page.route("**/api/v1/group/exports", route =>
    route.request().method() === "POST" ? route.abort("failed") : route.fallback()
  );
  await page.getByRole("button", { name: "Start backup" }).click();
  await expect(page.getByText("Failed to start backup.")).toBeVisible();
});

test("slow backup polling still renders terminal completion without overlapping requests", async ({ page }) => {
  await registerOwner(page);
  await page.routeWebSocket(
    url => url.pathname === "/api/v1/ws/events",
    () => {}
  );
  let requests = 0;
  const pollStarted = Promise.withResolvers<void>();
  const releasePoll = Promise.withResolvers<void>();
  await page.route("**/api/v1/group/exports", async route => {
    const request = ++requests;
    if (request > 1) {
      pollStarted.resolve();
      await releasePoll.promise;
    }
    await route.fulfill({
      json: {
        items: [
          {
            id: "slow-backup",
            kind: "export",
            status: request === 1 ? "running" : "completed",
            progress: request === 1 ? 10 : 100,
            createdAt: "2026-12-26T00:00:00Z",
            sizeBytes: 1234,
            artifactPath: "exports/slow-backup.zip",
          },
        ],
      },
    });
  });
  await page.clock.install();
  await page.goto("/collection/tools");
  const row = page.getByRole("row").filter({ hasText: "running" });
  await expect(row).toBeVisible();
  await page.clock.fastForward(3_000);
  await pollStarted.promise;
  // Let two more polling intervals elapse before the request returns.
  await page.clock.runFor(6_000);
  releasePoll.resolve();
  await expect(page.getByRole("row").filter({ hasText: "completed" })).toBeVisible();
  await expect(row).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Download" })).toHaveCount(1);
  expect(requests).toBe(2);
});

test("an accepted restore refreshes the backup table without a server event", async ({ page }) => {
  await registerOwner(page);
  await page.routeWebSocket(
    url => url.pathname === "/api/v1/ws/events",
    () => {}
  );
  const pending = {
    id: "pending-restore",
    kind: "import",
    status: "pending",
    progress: 0,
    createdAt: "2026-12-26T00:00:00Z",
  };
  // The demo does not restore.
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), demo: false } });
  });
  let uploaded = false;
  await page.route("**/api/v1/group/exports", route => route.fulfill({ json: { items: uploaded ? [pending] : [] } }));
  await page.route("**/api/v1/group/import", route => {
    uploaded = true;
    return route.fulfill({ status: 202, json: pending });
  });
  await page.goto("/collection/tools");
  await expect(page.getByText("No backups yet.")).toBeVisible();
  const choose = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "Upload and restore" }).click();
  await (await choose).setFiles({ name: "fixture.zip", mimeType: "application/zip", buffer: Buffer.alloc(1) });
  await expect(page.getByRole("row").filter({ hasText: "pending" })).toBeVisible();
});
