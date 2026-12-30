import { expect, test } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });

test("an item has no AI Description block until enrichment writes one, and keeps a typed barcode", async ({ page }) => {
  const email = `ai-description-${crypto.randomUUID()}@example.com`;
  const password = "AI description fixture password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Barcode Typist", email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());

  const created = await page.request.post("/api/v1/entities", {
    data: { name: "Cordless Drill", description: "Lives in the hall cupboard.", quantity: 1 },
  });
  expect(created.status()).toBe(201);
  const { id } = await created.json();

  await page.goto(`/item/${id}`);
  await expect(page.getByText("Lives in the hall cupboard.")).toBeVisible();
  await expect(page.getByTestId("ai-description")).toHaveCount(0);
  await expect(page.getByText("AI description")).toHaveCount(0);

  // The barcode is typed with a space, as people copy it from a package.
  await page.goto(`/item/${id}/edit`);
  const barcode = page.getByRole("textbox", { name: /^Product barcode/ });
  await expect(barcode).toHaveValue("");
  await barcode.fill("0 12345 67890 5");
  await page.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === `/item/${id}`);

  const stored = await (await page.request.get(`/api/v1/entities/${id}`)).json();
  expect(stored.productBarcode).toBe("012345678905");
  // It is the item's own value, not a custom field.
  expect(stored.fields.filter((f: { name: string }) => f.name === "Product Barcode")).toEqual([]);

  await page.goto(`/item/${id}/edit`);
  await page.reload();
  await expect(page.getByRole("textbox", { name: /^Product barcode/ })).toHaveValue("012345678905");

  if (process.env.HISTORY_SCREENSHOTS) {
    await page.screenshot({ path: process.env.HISTORY_SCREENSHOTS + "/product-barcode-form.png", fullPage: true });
  }

  // Clearing it empties the item's barcode.
  await page.getByRole("textbox", { name: /^Product barcode/ }).fill("");
  await page.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === `/item/${id}`);
  const cleared = await (await page.request.get(`/api/v1/entities/${id}`)).json();
  expect(cleared.productBarcode).toBe("");
});

test("an owner copies barcodes out of a custom field from the Tools page", async ({ page }) => {
  const email = `copy-barcodes-${crypto.randomUUID()}@example.com`;
  const password = "Copy barcodes fixture password";
  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Barcode Copier", email, password },
  });
  expect(registered.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", { data: { username: email, password } });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());

  const text = (name: string, textValue: string) => ({ name, type: "text", textValue });
  const make = async (name: string, fields: object[]) => {
    const created = await page.request.post("/api/v1/entities", { data: { name, quantity: 1, fields } });
    expect(created.status()).toBe(201);
    return (await created.json()).id as string;
  };
  const valid = await make("Tape Measure", [text("UPC", " 012345678905 ")]);
  const invalid = await make("Spirit Level", [text("UPC", "not a code")]);

  await page.goto("/collection/tools");
  const field = page.getByTestId("copy-barcodes-field");
  await field.click();
  await page.getByRole("option", { name: "UPC", exact: true }).click();
  await page.getByRole("button", { name: "Copy barcodes", exact: true }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Copy product barcodes from a custom field", exact: true })
    .click();
  await expect(page.getByText("Product barcode set on 1 items.")).toBeVisible();

  const copied = await (await page.request.get(`/api/v1/entities/${valid}`)).json();
  expect(copied.productBarcode).toBe("012345678905");
  expect(copied.fields.map((f: { name: string }) => f.name)).toEqual(["UPC"]);
  const skipped = await (await page.request.get(`/api/v1/entities/${invalid}`)).json();
  expect(skipped.productBarcode).toBe("");
});
