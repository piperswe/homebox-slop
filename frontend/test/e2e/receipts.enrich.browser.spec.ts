import type { Locator, Page } from "@playwright/test";
import { expect, test } from "../playwright";
import { configureEnrichment } from "../enrich-fixture";
import { setSessionCookies } from "./session";

test.skip(() => process.env.E2E_ENRICH !== "true", "Requires the scripted local provider");
test.use({ serviceWorkers: "block", viewport: { width: 1280, height: 960 }, colorScheme: "light" });

async function capture(page: Page, section: Locator, name: string) {
  const dir = process.env.RECEIPT_SCREENSHOTS;
  await page.evaluate(() => document.fonts.ready);
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 1850 });
    await expect(section).toBeVisible();
    await section.evaluate(el => el.scrollIntoView({ block: "center", behavior: "instant" }));
    expect(await section.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
    if (dir) await section.screenshot({ path: dir + "/" + name + "-" + width + ".png" });
  }
}

test("read a receipt and compare its lines from the Inbox", async ({ page, baseURL }) => {
  test.setTimeout(150000);
  const owner = await configureEnrichment(page.request, { receipts: true });
  await setSessionCookies(page, owner);
  const headers = { Authorization: owner.token, Origin: baseURL! };
  await page.goto("/receipts");
  await expect(page.getByRole("button", { name: "Upload receipt" })).toBeEnabled();
  await page.locator('input[type="file"][accept*=".eml"]').setInputFiles({
    name: "Orchard tools.eml",
    mimeType: "message/rfc822",
    buffer: Buffer.from(
      "From: sales@example.test\r\nDate: Fri, 11 Dec 2026 00:00:00 +0000\r\nSubject: Workshop lamps\r\n\r\nFictum X10 desk lamp 32.00\r\nFictum X10 work lamp 48.00\r\n"
    ),
  });
  const parsed = page.getByRole("link", { name: /Orchard tools/ });
  await expect(parsed).toContainText("Paid receipt", { timeout: 65000 });
  await parsed.click();
  await expect(page.getByText("Fictum X10 desk lamp")).toBeVisible();
  const name = "Fictum workshop lamp";
  const item = await page.request.post("/api/v1/entities", { headers, data: { name, quantity: 1 } });
  expect(item.ok(), await item.text()).toBeTruthy();
  const { id } = await item.json();
  const batch = await page.request.post("/api/v1/enrichment/batches", {
    headers,
    data: { explicit: true, itemIds: [id], stages: ["identify", "purchase", "warranty"] },
  });
  expect(batch.ok(), await batch.text()).toBeTruthy();
  await expect
    .poll(
      async () =>
        (await (await page.request.get("/api/v1/inbox", { headers })).json()).some(
          (row: { itemId: string }) => row.itemId === id
        ),
      { timeout: 30000 }
    )
    .toBe(true);
  await page.goto("/inbox");
  const row = page.getByRole("listitem").filter({ has: page.getByRole("link", { name, exact: true }) });
  await expect(row.getByRole("button")).toHaveCount(1);
  await capture(page, row, "inbox");
  await row.getByRole("button").click();
  const panel = page.getByTestId("enrichment-panel");
  await expect(panel.getByText("Fictum X10 desk lamp")).toBeVisible();
  await expect(panel.getByText("Fictum X10 work lamp")).toBeVisible();
  await expect(panel.getByRole("button", { name: "None of these" })).toBeVisible();
  await expect(panel.getByRole("link", { name: "View receipt" })).toHaveCount(2);
  await capture(page, panel.locator("section").filter({ hasText: "Which receipt line" }), "receipt-choice");
  await panel.getByRole("button", { name: "Use this line" }).first().click();
  await expect(panel.getByText("Which receipt line belongs to this item?")).toHaveCount(0);
  await expect(panel.getByTestId("enrichment-stage").filter({ hasText: "Warranty" })).toContainText("Not applicable", {
    timeout: 25000,
  });
  await panel.getByText("Purchase", { exact: true }).click();
  await expect(panel.getByRole("link", { name: "View receipt" })).toBeVisible();
  await capture(page, panel, "purchase");
  // No public website is contacted by the fixture. Supply the projected
  // overwrite question for the layout and stale-answer checks.
  await page.route("**/entities/" + id + "/enrichment*", async route => {
    const response = await route.fetch();
    const status = await response.json();
    Object.assign(
      status.run.Stages.find((stage: { Stage: string }) => stage.Stage === "warranty"),
      { State: "waiting", Reason: "" }
    );
    const current = {
      warrantyExpires: "2027-12-11",
      lifetimeWarranty: false,
      warrantyDetails: "One year of parts coverage.",
    };
    const source = { kind: "retrieved", url: "https://example.org/coverage" };
    status.questions = [
      {
        ID: crypto.randomUUID(),
        RunID: status.run.ID,
        EntityID: id,
        Stage: "warranty",
        Subject: "warranty",
        Kind: "overwrite",
        Prompt: "Replace the current value with the proposed value?",
        Current: current,
        Proposed: {
          current,
          terms: "Parts and labor for the original owner.",
          termMonths: 24,
          purchaseDate: "2026-12-11",
          lifetime: false,
          source,
        },
        Evidence: [source],
        Choices: [
          { ID: "apply", Label: "Apply" },
          { ID: "keep", Label: "Keep current value" },
        ],
      },
    ];
    await route.fulfill({ response, json: status });
  });
  await page.reload();
  await expect(panel.getByText("Parts and labor for the original owner.")).toBeVisible();
  await capture(page, panel.locator("section").filter({ hasText: "Parts and labor" }), "warranty-choice");
  await page.route("**/enrichment/questions/*/answer*", route =>
    route.fulfill({ status: 409, json: { code: "proposal_changed" } })
  );
  await panel.getByRole("button", { name: "Apply", exact: true }).click();
  await expect(panel.getByRole("alert")).toContainText("The item changed");
  await page.goto("/collection/enrichment");
  const download = page.locator('[data-source="download"]');
  await download.getByRole("switch").click();
  await expect(download.getByRole("checkbox", { name: "Warranty" })).toBeChecked();
  await capture(page, download, "warranty-settings");
});
