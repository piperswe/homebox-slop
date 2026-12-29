import { expect, test, type Page } from "../playwright";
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

// Every name the rail is asked for sits under one root, out of sight until opened.
const children = ["a", "m", "z"].flatMap(letter => Array.from({ length: 10 }, (_, i) => `${letter}-nested ${i + 10}`));

async function expectJumps(page: Page) {
  const rail = page.getByRole("navigation", { name: "Jump by letter" });
  const link = (name: string) => page.getByRole("link", { name, exact: true });
  await expect(rail).toBeVisible();
  await expect(link("m-nested 10")).toBeHidden();

  await rail.getByRole("button", { name: "Jump to M", exact: true }).tap();
  await expect(link("m-nested 10")).toBeInViewport();
  // Just under the header, not merely somewhere on screen.
  await expect.poll(async () => (await link("m-nested 10").boundingBox())!.y).toBeLessThan(200);

  await page.getByRole("button", { name: "Collapse Tree" }).tap();
  await expect(link("z-nested 10")).toBeHidden();
  await rail.getByRole("button", { name: "Jump to Z", exact: true }).tap();
  await expect(link("z-nested 10")).toBeInViewport();
}

test.describe("jump rail on trees", () => {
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

test("jump rail only commits the active pointer's release position and clears lost capture", async ({ page }) => {
  await registerAndLogin(page);
  await page.addInitScript(() => {
    const scroll = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (options) {
      const text = this.textContent?.trim();
      if (text?.includes("-pointer ")) document.documentElement.dataset.railDestination = text;
      scroll.call(this, options);
    };
  });
  const tag = { description: "", color: "" };
  const parentId = await create(page, "/api/v1/tags", { ...tag, name: "Pointer fixture root" });
  const names = ["a", "m", "y", "z"].flatMap(letter =>
    Array.from({ length: 10 }, (_, i) => `${letter}-pointer ${i + 10}`)
  );
  for (const name of names) {
    await create(page, "/api/v1/tags", { ...tag, name, parentId });
  }
  await page.goto("/tags");
  const rail = page.getByRole("navigation", { name: "Jump by letter" });
  const a = rail.getByRole("button", { name: "Jump to A" });
  const z = rail.getByRole("button", { name: "Jump to Z" });
  const aTag = page.getByRole("link", { name: "a-pointer 10", exact: true });
  const y = page.getByRole("link", { name: "y-pointer 10", exact: true });
  const zTag = page.getByRole("link", { name: "z-pointer 10", exact: true });
  const bubble = rail.locator(":scope > [aria-hidden=true]");
  const initial = (await a.boundingBox())!;
  const last = (await z.boundingBox())!;

  await a.click({ button: "right" });
  await a.click({ button: "middle" });
  await expect(bubble).toHaveCount(0);
  await expect(aTag).toBeHidden();
  await rail.evaluate(node => {
    node.addEventListener("pointerdown", event =>
      node.setAttribute("data-pressed-id", String((event as PointerEvent).pointerId))
    );
    node.addEventListener("gotpointercapture", event =>
      node.setAttribute("data-captured-id", String((event as PointerEvent).pointerId))
    );
    node.addEventListener("lostpointercapture", event =>
      node.setAttribute("data-released-id", String((event as PointerEvent).pointerId))
    );
  });
  await page.mouse.move(initial.x + initial.width / 2, initial.y + initial.height / 2);
  await page.mouse.down();
  await page.mouse.move(initial.x + initial.width / 2 + 2, initial.y + initial.height / 2);
  await expect(bubble).toHaveText("A");
  const owner = Number(await rail.getAttribute("data-pressed-id"));
  await expect(rail).toHaveAttribute("data-captured-id", String(owner));
  await expect.poll(() => rail.evaluate((node, id) => node.hasPointerCapture(id), owner)).toBe(true);

  await rail.dispatchEvent("pointermove", { pointerId: owner + 11, clientY: last.y + 2 });
  await rail.dispatchEvent("pointerup", { pointerId: owner + 11, clientY: last.y + 2 });
  await rail.dispatchEvent("pointercancel", { pointerId: owner + 11 });
  await expect(bubble).toHaveText("A");

  await rail.evaluate((node, id) => node.releasePointerCapture(id), owner);
  await page.mouse.move(initial.x + 1, initial.y + 1);
  await expect(rail).toHaveAttribute("data-released-id", String(owner));
  await expect(bubble).toHaveCount(0);
  await page.mouse.up();
  await expect(aTag).toBeHidden();

  await page.mouse.move(initial.x + initial.width / 2, initial.y + initial.height / 2);
  await page.mouse.down();
  await expect(bubble).toHaveText("A");
  await rail.dispatchEvent("pointerup", { pointerId: owner, clientY: last.y + 0.1, button: 0 });
  await page.mouse.up();
  await expect(zTag).toBeInViewport();
  await expect(page.locator("html")).toHaveAttribute("data-rail-destination", /z-pointer 10/);
  await expect(y).toBeVisible();
  await expect(bubble).toHaveCount(0);

  await page.getByRole("button", { name: "Collapse Tree" }).tap();
  await expect(zTag).toBeHidden();
  await z.press("Enter");
  await expect(zTag).toBeInViewport();
});
