import { expect, test, type Locator, type Page } from "../playwright";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block", viewport: { width: 390, height: 844 }, hasTouch: true });

async function registerAndLogin(page: Page) {
  const email = `tree-rail-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";

  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Tree Rail Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

async function create(page: Page, url: string, data: object): Promise<string> {
  const response = await page.request.post(url, { data });
  expect(response.ok()).toBe(true);
  return (await response.json()).id;
}

// Every name that is jumped to sits under one root, out of sight until opened.
const children = ["a", "m", "z"].flatMap(letter => Array.from({ length: 10 }, (_, i) => `${letter}-nested ${i + 10}`));

async function expectJumps(page: Page) {
  const open = page.getByRole("button", { name: "Jump by letter, A–Z" });
  const letters = page.getByRole("dialog", { name: "Jump by letter" });
  const link = (name: string) => page.getByRole("link", { name, exact: true });
  await expect(link("m-nested 10")).toBeHidden();

  await open.tap();
  await letters.getByRole("button", { name: "Jump to M", exact: true }).tap();
  await expect(link("m-nested 10")).toBeInViewport();
  // Just under the header, not merely somewhere on screen.
  await expect.poll(async () => (await link("m-nested 10").boundingBox())!.y).toBeLessThan(200);

  await page.getByRole("button", { name: "Collapse all" }).tap();
  await expect(link("z-nested 10")).toBeHidden();
  await open.tap();
  await letters.getByRole("button", { name: "Jump to Z", exact: true }).tap();
  await expect(link("z-nested 10")).toBeInViewport();
}

test.describe("jumping to a letter on trees", () => {
  test.describe.configure({ timeout: 90_000 });

  test.beforeEach(async ({ page }) => {
    await registerAndLogin(page);
  });

  test("reaches tags nested under a collapsed parent", async ({ page }) => {
    const tag = { description: "", color: "" };
    const parentId = await create(page, "/api/v1/tags", { ...tag, name: "Root tag" });
    for (const name of children) await create(page, "/api/v1/tags", { ...tag, name, parentId });

    await page.goto("/tags");
    await expectJumps(page);
  });

  test("reaches locations nested under a collapsed parent", async ({ page }) => {
    const types = await (await page.request.get("/api/v1/entity-types")).json();
    const entityTypeId = types.find((type: { isLocation: boolean }) => type.isLocation).id;
    const location = { description: "", quantity: 1, entityTypeId };
    const parentId = await create(page, "/api/v1/entities", { ...location, name: "Root location" });
    for (const name of children) await create(page, "/api/v1/entities", { ...location, name, parentId });

    await page.goto("/locations");
    await expectJumps(page);
  });
});

test("the letters are large enough to tap, close again, and do not undo the jump", async ({ page }) => {
  await registerAndLogin(page);
  const tag = { description: "", color: "" };
  for (const name of ["a", "m", "z"].flatMap(l => Array.from({ length: 10 }, (_, i) => `${l}-letter ${i + 10}`))) {
    await create(page, "/api/v1/tags", { ...tag, name });
  }
  await page.goto("/tags");
  const open = page.getByRole("button", { name: "Jump by letter, A–Z" });
  const letters = page.getByRole("dialog", { name: "Jump by letter" });
  const size = async (button: Locator) => {
    // The popover grows to its size as it opens, and the list can load again just
    // after the page opens, which takes the button away for a moment.
    await expect
      .poll(async () => {
        const box = await button.boundingBox();
        return box ? Math.min(box.width, box.height) : 0;
      })
      .toBeGreaterThanOrEqual(44);
    const { width, x } = (await button.boundingBox())!;
    expect(x).toBeGreaterThanOrEqual(0);
    expect(x + width).toBeLessThanOrEqual(390);
  };
  await page.waitForLoadState("networkidle");
  await size(open);
  await open.tap();
  const buttons = letters.getByRole("button", { name: /^Jump to/ });
  await expect(buttons).toHaveCount(27);
  for (const button of await buttons.all()) await size(button);

  // With text at twice the size there are fewer in a row, and all can still be reached.
  await page.evaluate(() => (document.documentElement.style.fontSize = "32px"));
  for (const button of await buttons.all()) {
    await button.scrollIntoViewIfNeeded();
    await expect(button).toBeInViewport({ ratio: 0.95 });
    const inside = await button.evaluate(element => {
      const panel = element.closest('[role="dialog"]')!.getBoundingClientRect();
      const { left, right } = element.getBoundingClientRect();
      return left >= panel.left && right <= panel.right;
    });
    expect(inside).toBe(true);
  }
  await page.evaluate(() => (document.documentElement.style.fontSize = ""));

  await letters.getByRole("button", { name: "Close", exact: true }).tap();
  await expect(letters).toBeHidden();
  await expect(open).toBeFocused();
  expect(await page.evaluate(() => scrollY)).toBe(0);

  await open.press("Enter");
  await letters.getByRole("button", { name: "Jump to Z", exact: true }).press("Enter");
  const target = page.getByRole("link", { name: "z-letter 10", exact: true });
  await expect(target).toBeInViewport();
  await expect(open).toBeFocused();
  // Taking the focus back leaves the list where the jump went.
  await page.waitForTimeout(500);
  await expect(target).toBeInViewport();

  // On a low screen with large text it stays above the tabs at the bottom.
  await page.setViewportSize({ width: 568, height: 320 });
  await page.evaluate(() => {
    document.documentElement.style.fontSize = "32px";
    scrollTo(0, 0);
  });
  const clear = async (below: Locator) => {
    const [button, bar] = [(await open.boundingBox())!, (await below.boundingBox())!];
    return button.height >= 88 && button.y >= 0 && button.y + button.height <= bar.y;
  };
  await expect.poll(() => clear(page.locator("[data-bottom-tab-bar]"))).toBe(true);
  await expect(open).toBeVisible();
  // The banner of a lost connection leaves no room for it. With normal text it does, on a phone.
  await page.route("**/api/**", route => route.abort("internetdisconnected"));
  await page.context().setOffline(true);
  const banner = page.getByTestId("offline-banner");
  await expect(banner).toBeVisible();
  await expect(open).toBeHidden();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => (document.documentElement.style.fontSize = ""));
  await expect(open).toBeVisible();
  const [button, bar] = [(await open.boundingBox())!, (await banner.boundingBox())!];
  expect(button.y + button.height).toBeLessThanOrEqual(bar.y);
});
