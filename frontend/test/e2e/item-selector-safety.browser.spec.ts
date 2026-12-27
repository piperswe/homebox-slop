import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block" });
const count = 50;
const itemName = (index: number) => `Parent fixture ${String(index).padStart(2, "0")}`;
async function fixture(page: Page) {
  const email = `item-selector-${randomUUID()}@example.test`;
  const password = "Synthetic item selector regression password";
  const registration = await page.request.post("/api/v1/users/register", {
    data: { name: "Synthetic item selector", email, password, token: "" },
  });
  expect(registration.status()).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  const create = async (name: string, parentId?: string) => {
    const result = await page.request.post("/api/v1/entities", { data: { name, quantity: 1, parentId } });
    expect(result.ok()).toBeTruthy();
    return (await result.json()).id as string;
  };
  const parents: string[] = [];
  for (let i = 0; i < count; i++) parents.push(await create(itemName(i)));
  const child = await create("Synthetic selected child", parents[25]);
  await page.goto(`/item/${child}/edit`);
  const parent = page.getByRole("combobox", { name: "Parent Item", exact: true });
  await expect(parent).toContainText(itemName(25));
  return { parent, child };
}

test("virtualized parent picker navigates and selects across the entire list with keyboard", async ({ page }) => {
  const { parent } = await fixture(page);
  await parent.click();
  const search = page.getByPlaceholder("Type to search…");
  const selected = page.getByRole("option", { name: itemName(25), exact: true });
  await expect(selected).toHaveAttribute("aria-selected", "true");
  await expect(selected).toHaveAttribute("data-highlighted", "");
  const active = async (name: string) => {
    const item = page.getByRole("option", { name, exact: true });
    await expect(item).toHaveAttribute("data-highlighted", "");
    await expect(search).toHaveAttribute("aria-activedescendant", (await item.getAttribute("id"))!);
  };
  await search.press("Enter");
  await expect(parent).toContainText(itemName(25));
  await expect(search).toBeHidden();
  await parent.click();
  await expect(selected).toHaveAttribute("data-highlighted", "");
  await search.press("Home");
  await active(itemName(0));
  for (let i = 0; i < 30; i++) await search.press("ArrowDown");
  await active(itemName(30));
  await search.press("End");
  await active(itemName(49));
  await search.press("Enter");
  await expect(parent).toContainText(itemName(49));
  await expect(search).toBeHidden();
});

test("searching and reopening after a deep scroll cannot retain a stale virtual window", async ({ page }) => {
  const { parent } = await fixture(page);
  await parent.click();
  const search = page.getByPlaceholder("Type to search…");
  await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
  await search.press("End");
  await expect(page.getByRole("option", { name: itemName(49), exact: true })).toBeVisible();
  await search.fill(itemName(3));
  const result = page.getByRole("option", { name: itemName(3), exact: true });
  await expect(result).toBeVisible();
  await expect(result).toHaveAttribute("data-highlighted", "");
  await search.press("Enter");
  await expect(parent).toContainText(itemName(3));
  await expect(search).toBeHidden();
  await parent.click();
  await search.fill(" ");
  await search.press("Home");
  await expect(page.getByRole("option", { name: itemName(0), exact: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(parent).toContainText(itemName(3));
});

test("manual scroll keeps a visible active option, and only a bounded window is mounted", async ({ page }) => {
  const { parent } = await fixture(page);
  await parent.click();
  const list = page.getByRole("listbox", { name: "Parent Item" });
  const search = page.getByPlaceholder("Type to search…");
  await expect(page.getByRole("option", { name: itemName(25), exact: true })).toHaveAttribute("aria-selected", "true");
  expect(await list.getByRole("option").count()).toBeLessThan(25);
  await list.evaluate(el => {
    el.scrollTop = el.scrollHeight;
  });
  const highlighted = list.locator('[role="option"][data-highlighted]');
  await expect(highlighted).toHaveCount(1);
  await expect
    .poll(async () => {
      const row = await highlighted.boundingBox();
      const view = await list.boundingBox();
      return !!row && !!view && row.y >= view.y - 1 && row.y + row.height <= view.y + view.height + 1;
    })
    .toBe(true);
  await expect(highlighted).toHaveAttribute("aria-setsize", String(count));
  const activeName = (await highlighted.innerText()).trim();
  expect(activeName).not.toBe(itemName(25));
  await expect(search).toHaveAttribute("aria-activedescendant", (await highlighted.getAttribute("id"))!);
  await search.press("Enter");
  await expect(parent).toContainText(activeName);
  await expect(search).toBeHidden();
  await parent.click();
  const selected = page.getByRole("option", { name: activeName, exact: true });
  await expect(selected).toHaveAttribute("aria-selected", "true");
  await selected.click();
  await expect(parent).not.toContainText(activeName);
});
