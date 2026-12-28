import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { setSessionCookies } from "./session";
import type { EntityListResult } from "../../lib/api/types/data-contracts";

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
  return { parent, child, parents };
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

// Hold the actual debounced request, rather than hoping CI happens to start
// it between pointerdown and pointerup. All records belong to a throwaway DB.
async function holdQuery(
  page: Page,
  query: string,
  mode: "normal" | "empty" | "failed" | ((data: EntityListResult) => EntityListResult) = "normal"
) {
  const begun = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname.endsWith("/entities") && url.searchParams.get("q") === query,
    async route => {
      begun.resolve();
      await release.promise;
      if (mode === "failed") {
        await route.fulfill({ status: 500, json: { message: "Synthetic held search failure" } });
      } else if (mode === "empty") {
        await route.fulfill({ json: { items: [], total: 0, totalPrice: 0, page: 1, pageSize: 0 } });
      } else if (typeof mode === "function") {
        const response = await route.fetch();
        const data = (await response.json()) as EntityListResult;
        await route.fulfill({ response, json: mode(data) });
      } else {
        await route.continue();
      }
    }
  );
  return { begun: begun.promise, release: release.resolve };
}

// A held HTTP response cannot control when its debounced request *starts*.
// Pause the browser clock before typing in mid-press tests so slower CI
// cannot consume the 250ms debounce before the real pointer-down event.
async function controlledDebounceFixture(page: Page) {
  await page.clock.install();
  return fixture(page);
}

async function pauseBeforeSearch(page: Page) {
  const list = page.getByRole("listbox", { name: "Parent Item" });
  await expect(list).toHaveAttribute("aria-busy", "false");
  await list.evaluate(async el => {
    const popover = el.closest('[data-state="open"]');
    await Promise.all((popover?.getAnimations() ?? []).map(animation => animation.finished.catch(() => {})));
  });
  // The page is already loaded and idle. Jump to a future clock instant
  // before the test enters the query, then freeze timers during the press.
  await page.clock.pauseAt(await page.evaluate(() => Date.now() + 5_000));
  await expect(list).toHaveAttribute("aria-busy", "false");
}

async function startDebounceAfterPress(page: Page) {
  // Advance the actual debounce timer only after pointer-down was delivered.
  await page.clock.runFor(250);
  await page.clock.resume();
}

async function pressOption(page: Page, name: string, allowPending = false) {
  const option = page.getByRole("option", { name, exact: true });
  await expect(option).toBeVisible();
  if (!allowPending) {
    // Local filtering can shrink/flip the popover before the debounce starts.
    // Use Playwright's native stability and hit-target checks without clicking.
    // The frozen application clock still prevents the pending request here.
    await option.click({ trial: true });
    expect(await option.getAttribute("aria-disabled")).not.toBe("true");
  }
  await option.evaluate(el => {
    el.addEventListener(
      "pointerdown",
      event => {
        el.setAttribute("data-test-pointer-down", `${event.isTrusted}:${el.getAttribute("aria-disabled") === "true"}`);
      },
      { once: true }
    );
  });
  // A raw pointer gesture must begin at a current hit-tested coordinate,
  // including the intentionally disabled pending rows (which cannot use trial).
  let before: Awaited<ReturnType<typeof option.boundingBox>> = null;
  await expect
    .poll(async () => {
      const bounds = await option.boundingBox();
      if (!bounds) return false;
      const point = { x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2 };
      await page.mouse.move(point.x, point.y);
      const hits = await option.evaluate((el, { x, y }) => el.contains(document.elementFromPoint(x, y)), point);
      if (hits) before = bounds;
      return hits;
    })
    .toBe(true);
  expect(before).not.toBeNull();
  await page.mouse.down();
  await expect(option).toHaveAttribute("data-test-pointer-down", `true:${allowPending}`);
  return { option, before: before! };
}

test("a legitimate pointer press spanning a debounced response keeps geometry and resolves the pressed key", async ({
  page,
}) => {
  const { parent } = await controlledDebounceFixture(page);
  await parent.click();
  const search = page.getByPlaceholder("Type to search…");
  const list = page.getByRole("listbox", { name: "Parent Item" });
  await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
  await pauseBeforeSearch(page);
  const held = await holdQuery(page, itemName(3));
  try {
    await search.fill(itemName(3));
    await page.clock.runFor(32);
    const { option, before } = await pressOption(page, itemName(3));
    const listBefore = (await list.boundingBox())!;
    await startDebounceAfterPress(page);
    await held.begun;
    await expect(list).toHaveAttribute("aria-busy", "true");
    await page.evaluate(() => new Promise<void>(r => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
    const during = (await option.boundingBox())!;
    const listDuring = (await list.boundingBox())!;
    expect(Math.abs(during.y - listDuring.y - (before.y - listBefore.y))).toBeLessThanOrEqual(1);
    expect(Math.abs(during.y - before.y)).toBeLessThanOrEqual(4);
    expect(Math.abs(during.x - before.x)).toBeLessThanOrEqual(4);
    expect(during.height).toBe(before.height);
    await page.mouse.up();
    // A valid press is retained, but cannot commit against pending data.
    await expect(parent).toContainText(itemName(25));
    held.release();
    await expect(parent).toContainText(itemName(3));
    await expect(search).toBeHidden();
  } finally {
    held.release();
  }
});

test("pointer choice is retained by stable key when a response reorders the virtual rows", async ({ page }) => {
  const { parent, parents } = await controlledDebounceFixture(page);
  await parent.click();
  const list = page.getByRole("listbox", { name: "Parent Item" });
  const search = page.getByPlaceholder("Type to search…");
  await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
  await pauseBeforeSearch(page);
  let pressedId = "";
  const movedName = "Parent fixture moved target";
  // The same logical ID still exists, but is renamed and ranked after 49
  // exact matches, so its old visual row is necessarily replaced.
  const held = await holdQuery(page, "Parent fixture", data => ({
    ...data,
    items: data.items.map(item => ({
      ...item,
      name: item.id === pressedId ? movedName : "Parent fixture",
    })),
  }));
  try {
    await search.fill("Parent fixture");
    await search.press("Home");
    await page.clock.runFor(32);
    const highlighted = list.locator('[role="option"][data-highlighted]');
    await expect(highlighted).toBeVisible();
    const pressedName = (await highlighted.innerText()).trim();
    pressedId = parents[Number(pressedName.slice(-2))]!;
    expect(pressedId).toBeTruthy();
    await pressOption(page, pressedName);
    await startDebounceAfterPress(page);
    await held.begun;
    await expect(list).toHaveAttribute("aria-busy", "true");
    held.release();
    await expect(list).toHaveAttribute("aria-busy", "false");
    await expect(page.getByRole("option", { name: "Parent fixture", exact: true }).first()).toBeVisible();
    await expect(page.getByRole("option", { name: movedName, exact: true })).toHaveCount(0);
    const detail = page.waitForRequest(request => new URL(request.url()).pathname === `/api/v1/entities/${pressedId}`);
    await page.mouse.up();
    await detail;
    await expect(parent).toContainText(movedName);
  } finally {
    held.release();
  }
});

for (const mode of ["empty", "excluded", "failed"] as const) {
  test(`a ${mode} response cannot commit a previously released pointer`, async ({ page }) => {
    const { parent, child } = await controlledDebounceFixture(page);
    await parent.click();
    const list = page.getByRole("listbox", { name: "Parent Item" });
    await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
    await pauseBeforeSearch(page);
    // Same display text but the editor's explicitly excluded own item ID is
    // not the originally pressed eligible ID.
    const held = await holdQuery(
      page,
      itemName(3),
      mode === "excluded"
        ? data => ({
            ...data,
            items: data.items.map(item => ({ ...item, id: child })),
          })
        : mode
    );
    try {
      await page.getByPlaceholder("Type to search…").fill(itemName(3));
      await page.clock.runFor(32);
      await pressOption(page, itemName(3));
      await startDebounceAfterPress(page);
      await held.begun;
      await expect(list).toHaveAttribute("aria-busy", "true");
      await page.mouse.up();
      held.release();
      await expect(list).toHaveAttribute("aria-busy", "false");
      await expect(list.getByRole("option")).toHaveCount(mode === "failed" ? 1 : 0);
      await expect(parent).toContainText(itemName(25));
    } finally {
      held.release();
    }
  });
}

test("a pending-before-down pointer requires fresh matching success while keyboard stays fail closed", async ({
  page,
}) => {
  const { parent } = await fixture(page);
  await parent.click();
  const search = page.getByPlaceholder("Type to search…");
  const list = page.getByRole("listbox", { name: "Parent Item" });
  await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
  const held = await holdQuery(page, itemName(3));
  try {
    await search.fill(itemName(3));
    await held.begun;
    await expect(list).toHaveAttribute("aria-busy", "true");
    await search.press("Enter");
    await expect(parent).toContainText(itemName(25));
    await pressOption(page, itemName(3), true);
    await page.mouse.up();
    await expect(parent).toContainText(itemName(25));
    held.release();
    await expect(parent).toContainText(itemName(3));
    await expect(search).toBeHidden();
  } finally {
    held.release();
  }
});

for (const mode of ["empty", "excluded", "failed"] as const) {
  test(`a pending-before-down ${mode} response never commits a pointer`, async ({ page }) => {
    const { parent, child } = await fixture(page);
    await parent.click();
    const list = page.getByRole("listbox", { name: "Parent Item" });
    await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
    const held = await holdQuery(
      page,
      itemName(3),
      mode === "excluded"
        ? data => ({
            ...data,
            items: data.items.map(item => ({ ...item, id: child })),
          })
        : mode
    );
    try {
      await page.getByPlaceholder("Type to search…").fill(itemName(3));
      await held.begun;
      await expect(list).toHaveAttribute("aria-busy", "true");
      await pressOption(page, itemName(3), true);
      await page.mouse.up();
      held.release();
      await expect(list).toHaveAttribute("aria-busy", "false");
      await expect(list.getByRole("option")).toHaveCount(mode === "failed" ? 1 : 0);
      await expect(parent).toContainText(itemName(25));
    } finally {
      held.release();
    }
  });
}

for (const mode of ["normal", "failed"] as const) {
  test(`an older query cannot commit a pending gesture before the matching ${mode} response`, async ({ page }) => {
    const { parent } = await fixture(page);
    await parent.click();
    const search = page.getByPlaceholder("Type to search…");
    const list = page.getByRole("listbox", { name: "Parent Item" });
    await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
    const old = await holdQuery(page, "Parent fixture");
    const matching = await holdQuery(page, itemName(3), mode);
    try {
      await search.fill("Parent fixture");
      await old.begun;
      await search.fill(itemName(3));
      await page.evaluate(() => new Promise<void>(r => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
      await pressOption(page, itemName(3), true);
      await page.mouse.up();
      await expect(search).toBeVisible();
      await expect(search).toHaveValue(itemName(3));
      old.release();
      await matching.begun;
      await expect(list).toHaveAttribute("aria-busy", "true");
      await expect(parent).toContainText(itemName(25));
      matching.release();
      if (mode === "normal") await expect(parent).toContainText(itemName(3));
      else {
        await expect(list).toHaveAttribute("aria-busy", "false");
        await expect(parent).toContainText(itemName(25));
      }
    } finally {
      old.release();
      matching.release();
    }
  });
}

for (const boundary of ["query", "popover"] as const) {
  test(`a released pointer cannot leak across a changed ${boundary}`, async ({ page }) => {
    const { parent } = await controlledDebounceFixture(page);
    await parent.click();
    const search = page.getByPlaceholder("Type to search…");
    const list = page.getByRole("listbox", { name: "Parent Item" });
    await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
    await pauseBeforeSearch(page);
    const held = await holdQuery(page, itemName(3));
    try {
      await search.fill(itemName(3));
      await page.clock.runFor(32);
      await pressOption(page, itemName(3));
      await startDebounceAfterPress(page);
      await held.begun;
      await expect(list).toHaveAttribute("aria-busy", "true");
      await page.mouse.up();
      if (boundary === "query") {
        await search.fill(itemName(4));
        held.release();
        await expect(page.getByRole("option", { name: itemName(4), exact: true })).toBeVisible();
        await expect(list).toHaveAttribute("aria-busy", "false");
      } else {
        await page.keyboard.press("Escape");
        await expect(search).toBeHidden();
        held.release();
        await parent.click();
        await expect(page.getByRole("option", { name: itemName(25), exact: true })).toHaveAttribute(
          "aria-selected",
          "true"
        );
      }
      await expect(parent).toContainText(itemName(25));
    } finally {
      held.release();
    }
  });
}

for (const boundary of ["route", "collection"] as const) {
  test(`a pending-before-down pointer cannot cross a changed ${boundary}`, async ({ page }) => {
    const { parent, parents } = await fixture(page);
    const newCollection = await page.request.post("/api/v1/groups", { data: { name: "Other synthetic collection" } });
    expect(newCollection.ok()).toBeTruthy();
    const { id: otherCollection } = await newCollection.json();
    const detailRequests: string[] = [];
    page.on("request", request => {
      if (new URL(request.url()).pathname === `/api/v1/entities/${parents[3]}`) detailRequests.push(request.url());
    });
    await parent.click();
    const search = page.getByPlaceholder("Type to search…");
    const list = page.getByRole("listbox", { name: "Parent Item" });
    await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
    const held = await holdQuery(page, itemName(3));
    try {
      await search.fill(itemName(3));
      await held.begun;
      await expect(list).toHaveAttribute("aria-busy", "true");
      await pressOption(page, itemName(3), true);
      await page.mouse.up();
      await expect(parent).toContainText(itemName(25));
      if (boundary === "route") {
        // Navigate through the actual Nuxt link without an outside pointer
        // dismissal; cancellation must follow the route context instead.
        await page
          .getByRole("link", { name: "Home", exact: true })
          .first()
          .evaluate(el => (el as HTMLElement).click());
        await expect(page).toHaveURL(/\/home$/);
      } else {
        // Exercise the tab's actual reactive collection preference, which
        // is also the tenant captured by useUserApi.
        await page.evaluate(collectionId => {
          const key = "homebox/active-collection";
          const oldValue = sessionStorage.getItem(key);
          sessionStorage.setItem(key, collectionId);
          window.dispatchEvent(
            new StorageEvent("storage", { key, oldValue, newValue: collectionId, storageArea: sessionStorage })
          );
        }, otherCollection);
      }
      await expect(search).toBeHidden();
      const response = page.waitForResponse(r => new URL(r.url()).searchParams.get("q") === itemName(3));
      held.release();
      await response;
      await page.evaluate(() => new Promise<void>(r => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
      expect(detailRequests).toEqual([]);
    } finally {
      held.release();
    }
  });
}

test("dragging from one visible option to another does not activate either", async ({ page }) => {
  const { parent } = await fixture(page);
  await parent.click();
  const list = page.getByRole("listbox", { name: "Parent Item" });
  await expect(page.getByRole("option", { name: itemName(25), exact: true })).toBeVisible();
  await page.getByPlaceholder("Type to search…").press("Home");
  await pressOption(page, itemName(0));
  const other = (await page.getByRole("option", { name: itemName(2), exact: true }).boundingBox())!;
  await page.mouse.move(other.x + other.width / 2, other.y + other.height / 2, { steps: 5 });
  await page.mouse.up();
  await expect(list).toBeVisible();
  await expect(parent).toContainText(itemName(25));
});
