import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

for (const width of [390, 1280]) {
  test(`renews a registration and keeps overlapping warranties at ${width}px`, async ({ page, request }) => {
    await page.setViewportSize({ width, height: 900 });
    const email = `ownership-${crypto.randomUUID()}@example.com`;
    const password = "Ownership fixture password";
    const registration = await request.post("/api/v1/users/register", {
      data: { name: "Ownership Owner", email, password },
    });
    expect(registration.status()).toBe(204);
    const session = await (await request.post("/api/v1/users/login", { data: { username: email, password } })).json();
    const headers = { Authorization: session.token };
    const group = await (await request.get("/api/v1/groups", { headers })).json();
    const settings = await request.put("/api/v1/groups", {
      headers,
      data: { name: group.name, currency: group.currency, garage: { enabled: true, remindersPaused: true } },
    });
    expect(settings.ok(), await settings.text()).toBeTruthy();
    const item = await (
      await request.post("/api/v1/entities", { headers, data: { name: "Ownership vehicle", quantity: 1 } })
    ).json();
    const root = `/api/v1/entities/${item.id}`;
    const profile = await request.put(`${root}/vehicle`, {
      headers,
      data: { kind: "automobile", requestKey: "profile" },
    });
    expect(profile.ok(), await profile.text()).toBeTruthy();
    const term = await request.post(`${root}/garage-ownership/renewals`, {
      headers,
      data: {
        kind: "registration",
        jurisdiction: "TX",
        effectiveOn: "2025-01-01",
        expiresOn: "2027-12-31",
        requestKey: "registration",
        plate: { jurisdiction: "TX", plate: "OLD FIXTURE", effectiveOn: "2025-01-01" },
      },
    });
    expect(term.ok(), await term.text()).toBeTruthy();
    const warranty = await request.post(`${root}/garage-ownership/warranties`, {
      headers,
      data: { kind: "factory", name: "Frame lifetime", lifetime: true, requestKey: "frame" },
    });
    expect(warranty.ok(), await warranty.text()).toBeTruthy();
    const upload = await request.post(`${root}/attachments`, {
      headers,
      multipart: {
        name: "original-registration.txt",
        file: {
          name: "original-registration.txt",
          mimeType: "text/plain",
          buffer: Buffer.from("Registration evidence"),
        },
      },
    });
    expect(upload.ok(), await upload.text()).toBeTruthy();
    const attached = (await upload.json()).attachments[0].id;
    await setSessionCookies(page, session);
    await page.goto(`/garage/${item.id}`);
    const panel = page.locator("#garage-ownership");
    await expect(panel.getByRole("heading", { name: "Ownership records" })).toBeVisible();
    await panel.getByRole("button", { name: "Index an attachment" }).click();
    await panel.getByLabel("Original attachment").selectOption(attached);
    await panel.getByLabel("Document title").fill("First registration evidence");
    await panel.getByRole("combobox", { name: "Category", exact: true }).last().selectOption("registration");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByRole("heading", { name: "First registration evidence" })).toBeVisible();
    const originalURL = await panel.getByRole("link", { name: "Open original" }).getAttribute("href");
    expect(originalURL).toContain("garageEvidence=true");
    const original = await request.get(originalURL!, { headers });
    expect(await original.text()).toBe("Registration evidence");
    expect(original.headers()["cache-control"]).toBe("private, no-store");

    await panel.getByRole("button", { name: "Registration and inspections" }).click();
    await expect(panel.getByText("OLD FIXTURE")).toBeVisible();
    await panel.getByRole("button", { name: "Renew", exact: true }).click();
    await panel.getByLabel("Effective date").fill("2026-01-01");
    await panel.getByLabel("Last covered day").fill("2028-12-31");
    await panel.getByLabel("Record a plate change with this term").check();
    await panel.getByLabel("Plate", { exact: true }).fill("NEW FIXTURE");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByText("NEW FIXTURE")).toBeVisible();
    await expect(panel.getByText("OLD FIXTURE")).toBeVisible();
    await expect(panel.getByText("Superseded", { exact: true })).toBeVisible();
    await panel.getByRole("button", { name: "Documents", exact: true }).click();
    await expect(panel.getByText("First registration evidence")).toBeVisible();

    await panel.getByRole("button", { name: "Warranties", exact: true }).click();
    await expect(panel.getByText("Frame lifetime")).toBeVisible();
    await panel.getByRole("button", { name: "Add warranty" }).click();
    await panel.getByLabel("Warranty name").fill("Powertrain promise");
    await panel.getByLabel("Warranty type").selectOption("powertrain");
    await panel.getByLabel("Last covered day").fill("2090-12-31");
    await panel.getByRole("button", { name: "Save", exact: true }).press("Enter");
    await expect(panel.getByText("Powertrain promise")).toBeVisible();
    await expect(panel.getByText("Frame lifetime")).toBeVisible();
    await page.goto("/warranties");
    await page.getByRole("button", { name: /Active/ }).click();
    await expect(page.getByText("Powertrain promise")).toBeVisible();
    await page.getByRole("button", { name: /Lifetime/ }).click();
    await expect(page.getByText("Frame lifetime")).toBeVisible();

    const tire = await (
      await request.post("/api/v1/entities", { headers, data: { name: "Unmounted reference tire", quantity: 1 } })
    ).json();
    const tireRegistration = await request.put(`/api/v1/entities/${tire.id}/wheel-item`, {
      headers,
      data: { kind: "tire", expectedRevision: 0, requestKey: "reference-tire" },
    });
    expect(tireRegistration.ok(), await tireRegistration.text()).toBeTruthy();
    await page.goto(`/item/${tire.id}#garage-ownership`);
    await panel.getByRole("button", { name: "Warranties", exact: true }).click();
    await panel.getByRole("button", { name: "Add warranty" }).click();
    await panel.getByLabel("Warranty name").fill("Contracted tread distance");
    await panel.getByLabel("Warranty type").selectOption("tire");
    await panel.getByLabel("Usage evidence").selectOption("mounted");
    await panel.getByLabel("Usage limit", { exact: true }).fill("40000");
    await panel.getByRole("button", { name: "Save", exact: true }).click();
    await expect(panel.getByText("Contracted tread distance")).toBeVisible();
    const tireTerm = panel.getByRole("article").filter({ hasText: "Contracted tread distance" });
    await expect(tireTerm.getByText(/Needs evidence/)).toBeVisible();
    await expect(tireTerm.getByText(/Mounted tire distance.*40000 mi/)).toBeVisible();
  });
}
