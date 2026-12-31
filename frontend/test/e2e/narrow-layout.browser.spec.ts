import { allowLocaleFallback, expect, test, type Locator, type Page } from "../playwright";
import type { ValueReport } from "../../lib/api/types/data-contracts";
import { setSessionCookies } from "./session";

// Playwright cannot intercept a request a service worker makes.
test.use({ serviceWorkers: "block" });
test.describe.configure({ mode: "serial" });

// 769 is the narrowest page with the 256px sidebar beside it.
const WIDTHS = [320, 390, 768, 769, 820, 1024, 1440];
const LONG_NAME = "Upstairs guest bedroom walk-in closet, top shelf behind the winter coats";
const UNBROKEN_NAME = "Workshop_Cabinet_Drawer_Number_Seventeen_Metric_Fasteners_And_Washers";
const AMOUNT = 2_412_833.34;
const templateId = "0b6e4a4e-2f0e-4b0a-9a55-2f4f4a1d9c11";
const image = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jJcoAAAAASUVORK5CYII=",
  "base64"
);

type User = { id: string; name: string; email: string; defaultGroupId: string };

// One account for the file: sign-up is rate limited per address.
let session: { token: string; attachmentToken: string } | undefined;

async function signIn(page: Page) {
  if (!session) {
    const email = `narrow-${crypto.randomUUID()}@example.test`;
    const password = "correct horse battery staple";
    await expect(async () => {
      const registered = await page.request.post("/api/v1/users/register", {
        data: { name: "Narrow Test", email, password, token: "" },
      });
      expect(registered.status()).toBe(204);
    }).toPass({ intervals: [5_000], timeout: 60_000 });
    const response = await page.request.post("/api/v1/users/login", {
      data: { username: email, password, stayLoggedIn: false },
    });
    expect(response.ok()).toBeTruthy();
    session = await response.json();
  }
  await setSessionCookies(page, session!);
}

/**
 * Wait for the page's content first: an empty page has nothing cut off.
 *
 * The visible controls and texts that are cut off with no way to scroll to them.
 * The layout hides its horizontal overflow, so the page never gets wider than the
 * window. Each box is therefore compared with every ancestor that clips it.
 */
function cutOff(page: Page) {
  return page.evaluate(() => {
    const found: string[] = [];
    const controls =
      "a[href], button, input:not([type=hidden], [type=file]), select, textarea, [role=checkbox], [role=combobox], th, td, h1, h2, p";
    for (const element of document.querySelectorAll<HTMLElement>(
      `header :is(${controls}), #main-content :is(${controls})`
    )) {
      if (!element.checkVisibility({ visibilityProperty: true }) || element.closest(".sr-only, [aria-hidden=true]")) {
        continue;
      }
      let { left, right } = element.getBoundingClientRect();
      const report = (by: Element) => {
        const name = element.getAttribute("aria-label") || element.innerText || element.getAttribute("placeholder");
        found.push(
          `${element.tagName} "${name?.slice(0, 40)}" ${Math.round(left)}..${Math.round(right)} by ${by.tagName}`
        );
      };
      let clipped = false;
      for (let parent = element.parentElement; parent && !clipped; parent = parent.parentElement) {
        const { overflowX } = getComputedStyle(parent);
        if (overflowX === "visible" || parent === document.body || parent === document.documentElement) continue;
        const box = parent.getBoundingClientRect();
        if (left >= box.left - 1 && right <= box.right + 1) continue;
        if (overflowX === "hidden" || overflowX === "clip" || parent.scrollWidth <= parent.clientWidth) {
          clipped = true;
          report(parent);
        } else {
          // Reachable by scrolling, so what matters now is where the container is.
          ({ left, right } = box);
        }
      }
      if (!clipped && (left < -1 || right > document.documentElement.clientWidth + 1)) report(document.body);
    }
    return found;
  });
}

async function atEachWidth(page: Page, check: (width: number) => Promise<void>) {
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await test.step(`${width}px`, async () => {
      await expect.poll(() => cutOff(page)).toEqual([]);
      await check(width);
    });
  }
}

/** In view as it is, without scrolling sideways. */
async function expectWithinWidth(target: Locator, width: number) {
  await expect(target).toBeVisible();
  await expect
    .poll(async () => {
      const box = (await target.boundingBox())!;
      return box.x >= -0.5 && box.x + box.width <= width + 0.5;
    })
    .toBe(true);
}

/** Focused, and as much of it in view as the dropdown has room for. */
async function expectFocusedInView(option: Locator) {
  await expect(option).toBeFocused();
  await expect
    .poll(() =>
      option.evaluate(element => {
        const box = element.getBoundingClientRect();
        const list = element.closest("[data-reka-select-viewport]")!.getBoundingClientRect();
        const top = Math.max(box.top, list.top, 0);
        const bottom = Math.min(box.bottom, list.bottom, innerHeight);
        return Math.min(box.height, list.height) - (bottom - top);
      })
    )
    .toBeLessThanOrEqual(1);
}

/** The text's own bounds, which can be wider than the element's box. */
const textBounds = (target: Locator) =>
  target.evaluate(element => {
    const range = document.createRange();
    range.selectNodeContents(element);
    const rects = [...range.getClientRects()].filter(rect => rect.width > 0);
    return {
      left: Math.min(...rects.map(rect => rect.left)),
      right: Math.max(...rects.map(rect => rect.right)),
      height: Math.max(...rects.map(rect => rect.bottom)) - Math.min(...rects.map(rect => rect.top)),
      lineHeight: Math.max(...rects.map(rect => rect.height)),
    };
  });

/** The amount is on one line, inside its card. */
async function expectWholeFigure(card: Locator, text: string) {
  const figure = card.getByText(text, { exact: true });
  await expect(figure).toBeVisible();
  await expect(async () => {
    const box = (await card.boundingBox())!;
    const bounds = await textBounds(figure);
    expect(bounds.left).toBeGreaterThanOrEqual(box.x);
    expect(bounds.right).toBeLessThanOrEqual(box.x + box.width);
    expect(bounds.height).toBeLessThan(bounds.lineHeight * 1.5);
  }).toPass({ timeout: 5_000 });
}

/** Both ways a browser reports an error, including a ResizeObserver loop. */
async function collectErrors(page: Page) {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.exposeFunction("__narrowLayoutError", (message: string) => errors.push(message));
  await page.addInitScript(() => {
    window.addEventListener("error", event => {
      (window as unknown as { __narrowLayoutError: (message: string) => void }).__narrowLayoutError(event.message);
    });
  });
  return errors;
}

async function mockBatch(page: Page, sheet = true) {
  await page.route("**/api/v1/entities?*", async route => {
    const url = new URL(route.request().url());
    if (url.searchParams.get("pageSize") !== "100") return route.continue();
    const items = Array.from({ length: 100 }, (_, i) => ({
      id: `00000000-0000-4000-8000-${String(i + 1).padStart(12, "0")}`,
      name: i % 2 ? LONG_NAME : `${UNBROKEN_NAME}_${i}`,
      assetId: `000-${String(i + 1).padStart(3, "0")}`,
      parent: { id: "00000000-0000-4000-9000-000000000001", name: LONG_NAME },
    }));
    await route.fulfill({ json: { items, page: 1, pageSize: 100, total: 101, totalPrice: 0 } });
  });
  await page.route("**/api/v1/label-templates", route =>
    route.fulfill({
      json: [
        {
          id: templateId,
          name: `Label for ${UNBROKEN_NAME}, for the workshop and the storage shelving units`,
          preset: "",
          width: 30,
          height: 20,
          sheetLayout: sheet && {
            columns: 2,
            rows: 3,
            pageWidth: 210,
            pageHeight: 297,
            marginTop: 5,
            marginLeft: 5,
            gutterH: 2,
            gutterV: 2,
          },
        },
      ],
    })
  );
  await page.route(`**/api/v1/label-templates/${templateId}/render`, route =>
    route.fulfill({ contentType: "image/png", body: image })
  );
}

test("Print labels keeps every control on the page", async ({ page }) => {
  test.slow();
  await signIn(page);
  await mockBatch(page);
  await page.goto("/label-templates/print");
  await page.getByRole("checkbox", { name: LONG_NAME }).first().click();
  await expect(page.getByText("101 results, 1 selected")).toBeVisible();

  const copies = page
    .getByRole("listitem")
    .filter({ has: page.getByRole("checkbox", { checked: true }) })
    .getByRole("spinbutton");
  await copies.fill("100");
  const picker = page.getByRole("combobox", { name: "Choose a template" });
  await expect(picker).toContainText("Label for");
  await atEachWidth(page, async width => {
    for (const control of [
      page.locator("#main-content").getByPlaceholder("Search"),
      page.getByRole("button", { name: "Tags", exact: true }),
      page.getByRole("button", { name: "Locations", exact: true }).first(),
      page.getByRole("button", { name: "Items", exact: true }),
      copies,
      page.getByRole("button", { name: "Next page" }),
      page.getByText("Page size").getByRole("combobox"),
      page.getByRole("radio", { name: /Download PDF/ }),
      page.getByRole("button", { name: /Download PDF/ }),
      picker,
    ]) {
      await expectWithinWidth(control, width);
    }
    // The largest number of copies, beside the arrows some browsers always show.
    const spare = await copies.evaluate((input: HTMLInputElement) => {
      const style = getComputedStyle(input);
      const context = document.createElement("canvas").getContext("2d")!;
      context.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
      // Not clientWidth: browsers disagree on whether it includes an input's padding.
      const edges = [style.paddingLeft, style.paddingRight, style.borderLeftWidth, style.borderRightWidth];
      const room = edges.reduce((width, edge) => width - parseFloat(edge), input.offsetWidth);
      return room - context.measureText(input.value).width;
    });
    expect(spare).toBeGreaterThan(20);

    await picker.click();
    await expectWithinWidth(page.getByRole("listbox"), width);
    await expectWithinWidth(page.getByRole("option"), width);
    expect((await textBounds(page.getByRole("option"))).right).toBeLessThanOrEqual(width);
    await page.keyboard.press("Escape");
    await expect(page.getByRole("listbox")).toBeHidden();
  });
});

test("Print labels stays readable on a small phone with a larger font", async ({ page }) => {
  await signIn(page);
  await mockBatch(page, false);
  await page.route("**/api/v1/status", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), labelPrinting: true } });
  });
  await page.setViewportSize({ width: 320, height: 900 });
  await page.goto("/label-templates/print");
  await page.addStyleTag({ content: "html { font-size: 20px }" });
  const printer = page.getByRole("radio", { name: /Label printer/ });
  await expect(printer).toBeEnabled();
  await expect.poll(async () => (await textBounds(printer.getByText("Label printer"))).height).toBeLessThan(65);
  const name = page.getByRole("listitem").first().getByText(UNBROKEN_NAME);
  await expect.poll(async () => (await name.boundingBox())!.width).toBeGreaterThan(80);
  await expect.poll(() => cutOff(page)).toEqual([]);

  // Two columns beside the sidebar: the search box stays in its card.
  await page.setViewportSize({ width: 1024, height: 900 });
  const search = page.locator("#main-content").getByPlaceholder("Search");
  await expect
    .poll(() =>
      search.evaluate(input => {
        const row = input.parentElement!;
        return input.getBoundingClientRect().right - row.getBoundingClientRect().right;
      })
    )
    .toBeLessThanOrEqual(0.5);
});

test("the Print labels filters fit a small phone", async ({ page }) => {
  await signIn(page);
  await mockBatch(page);
  const names = Array.from({ length: 25 }, (_, i) => `${UNBROKEN_NAME}_${i}`);
  for (const name of names) {
    // The filter also takes translation keys, so it looks every name up.
    test.info().annotations.push({ type: "allow-missing-english-translation", description: name });
  }
  const id = (i: number) => `00000000-0000-4000-a000-${String(i).padStart(12, "0")}`;
  await page.route("**/api/v1/tags", route =>
    route.fulfill({ json: names.map((name, i) => ({ id: id(i), name, description: "", color: "", icon: "" })) })
  );
  await page.route("**/api/v1/entities/tree*", route =>
    route.fulfill({ json: names.map((name, i) => ({ id: id(i), name, type: "location", children: [] })) })
  );
  await page.setViewportSize({ width: 320, height: 568 });
  await page.goto("/label-templates/print");
  for (const fontSize of ["16px", "20px"]) {
    await page.addStyleTag({ content: `html { font-size: ${fontSize} }` });
    for (const name of ["Locations", "Tags"]) {
      await page.getByRole("button", { name, exact: true }).first().click();
      const popup = page.getByRole("dialog");
      await expect(popup.getByRole("checkbox")).toHaveCount(names.length);
      for (const control of [
        popup.getByRole("textbox"),
        popup.getByRole("checkbox").first(),
        popup.getByRole("checkbox").last(),
      ]) {
        await control.scrollIntoViewIfNeeded();
        await expectWithinWidth(control, 320);
        await expect(control).toBeInViewport({ ratio: 1 });
      }
      // The search box stays put while the list scrolls under it.
      await expect(popup.getByRole("textbox")).toBeInViewport({ ratio: 1 });
      await page.keyboard.press("Escape");
      await expect(popup).toBeHidden();
    }
  }
});

test("dropdowns fit a short phone and keep the focused option in view", async ({ page }) => {
  test.slow();
  await signIn(page);
  await mockBatch(page);
  let names: string[] = [];
  const numbered = (count: number) =>
    Array.from({ length: count }, (_, i) => `Choice ${String(i + 1).padStart(2, "0")}`);
  await page.route("**/api/v1/label-templates", route =>
    route.fulfill({ json: names.map((name, i) => ({ id: `choice-${i}`, name, preset: "", width: 30, height: 20 })) })
  );
  await page.route("**/api/v1/value", route =>
    route.fulfill({
      json: {
        history: [],
        locations: names.map((name, i) => ({ id: `choice-${i}`, name })),
        tags: [],
        items: [
          { id: "bench", name: "Workbench", asOf: "", tagIds: [], quantity: 1, isVehicle: false, valueSource: "" },
        ],
      } satisfies ValueReport,
    })
  );
  await page.setViewportSize({ width: 320, height: 568 });
  for (const [path, label, content] of [
    ["/label-templates/print", "Choose a template", "101 results"],
    ["/value", "Location", "Workbench"],
  ] as const) {
    for (const [title, choices, fontSize] of [
      ["6 choices", numbered(6), "20px"],
      ["25 choices", numbered(25), "16px"],
      ["25 choices", numbered(25), "20px"],
      ["names on several lines", ["A", "B", "C", `D ${LONG_NAME} LEFT`, `E ${LONG_NAME} RIGHT`, "Z"], "20px"],
    ] as const) {
      await test.step(`${title} on ${path} at ${fontSize}`, async () => {
        names = [...choices];
        await page.goto(path);
        const picker = page.getByRole("combobox", { name: label });
        await expect(picker).toBeVisible();
        // What loads above the picker would push it off the screen again.
        await expect(page.getByText(content).filter({ visible: true }).first()).toBeVisible();
        await page.addStyleTag({ content: `html { font-size: ${fontSize} }` });
        // In the middle there is the least room on either side.
        await picker.evaluate(element => element.scrollIntoView({ block: "center" }));
        await picker.press("Enter");
        const options = page.getByRole("option");
        // The menu focuses the current choice once it is placed.
        await expectFocusedInView(options.first());
        const total = await options.count();
        // One by one: the arrow that appears above the list takes room from it.
        for (let i = 1; i < total; i++) {
          await page.keyboard.press("ArrowDown");
          await expectFocusedInView(options.nth(i));
        }
        for (let i = total - 2; i >= 0; i--) {
          await page.keyboard.press("ArrowUp");
          await expectFocusedInView(options.nth(i));
        }
        // Moving the mouse out of the menu takes the focus from the options.
        await options.nth(1).hover();
        await page.mouse.move(1, 1);
        await expect(page.getByRole("listbox")).toBeFocused();
        // The first letter typed after that picks an option.
        await page.keyboard.press(names.at(-3)![0]!.toLowerCase());
        await expectFocusedInView(page.locator("[role=option]:focus"));
        await page.keyboard.press("End");
        await expectFocusedInView(options.last());
        await expect(page.getByRole("listbox")).toBeInViewport({ ratio: 0.99 });
        await page.keyboard.press("Enter");
        await expect(picker).toContainText(names.at(-1)!);
      });
    }
  }
});

test("a dropdown opens on a long current choice and scrolls freely by mouse", async ({ page }) => {
  await signIn(page);
  await mockBatch(page);
  const long = `Label for ${UNBROKEN_NAME}, for the workshop and the storage shelving units`;
  const names = Array.from({ length: 12 }, (_, i) => (i === 5 ? long : `Choice ${i}`));
  await page.route("**/api/v1/label-templates", route =>
    route.fulfill({ json: names.map((name, i) => ({ id: `choice-${i}`, name, preset: "", width: 30, height: 20 })) })
  );
  await page.setViewportSize({ width: 320, height: 568 });
  await page.goto("/label-templates/print");
  const picker = page.getByRole("combobox", { name: "Choose a template" });
  await expect(picker).toBeVisible();
  await expect(page.getByText("101 results")).toBeVisible();
  await page.addStyleTag({ content: "html { font-size: 20px }" });
  const option = page.getByRole("option", { name: long });
  await picker.click();
  await option.click();
  await expect(picker).toContainText("Label for");
  await expect(page.getByRole("listbox")).toBeHidden();

  for (const open of [() => picker.press("Enter"), () => picker.click()]) {
    await picker.evaluate(element => {
      element.scrollIntoView({ block: "center" });
      element.closest("main")!.scrollBy(0, 8);
      window.scrollBy(0, 8);
    });
    await open();
    await expectFocusedInView(option);
    await page.keyboard.press("Escape");
    await expect(page.getByRole("listbox")).toBeHidden();
  }

  // Scrolling to the end takes an arrow away, which must not bring the list
  // back to the focused option.
  await picker.press("Enter");
  await expectFocusedInView(option);
  const list = page.locator("[data-reka-select-viewport]");
  const box = (await list.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.wheel(0, 2_000);
  const last = page.getByRole("option").last();
  await expect(last).toBeInViewport({ ratio: 0.99 });
  await page.evaluate(() => new Promise(done => setTimeout(done, 300)));
  await expect(last).toBeInViewport({ ratio: 0.99 });
});

test.describe("in a language with longer words", () => {
  test.use({ locale: "ru" });

  test("Print labels and Profile still fit a small phone", async ({ page }) => {
    allowLocaleFallback("ru");
    await signIn(page);
    await mockBatch(page);
    await page.setViewportSize({ width: 320, height: 900 });
    await page.goto("/label-templates/print");
    await expect(page.getByRole("button", { name: "Следующая страница" })).toBeVisible();
    await expect.poll(() => cutOff(page)).toEqual([]);

    for (const tab of ["account", "display", "adding", "api", "device"]) {
      await page.goto(`/profile?tab=${tab}`);
      await expect(page.locator("[role=tabpanel][data-state=active] h2").first()).toBeVisible();
      await expect.poll(() => cutOff(page)).toEqual([]);
    }
  });
});

test("Label Templates wraps its buttons", async ({ page }) => {
  await signIn(page);
  await page.goto("/label-templates");
  await expect(page.getByRole("button", { name: "Add template" })).toBeVisible();
  await atEachWidth(page, async width => {
    await expectWithinWidth(page.getByRole("button", { name: "Import JSON" }), width);
    await expectWithinWidth(page.getByRole("button", { name: "Add template" }), width);
  });
});

test("Profile wraps its buttons and switches", async ({ page }) => {
  await signIn(page);
  await page.goto("/profile");
  await atEachWidth(page, async width => {
    await expectWithinWidth(page.getByRole("button", { name: "Log out of all devices" }), width);
  });
  await page.goto("/profile?tab=display");
  await atEachWidth(page, async width => {
    for (const label of ["Old header", "Crop photos to fill their frame", "Follow the light or dark setting"]) {
      await expectWithinWidth(page.locator("label", { hasText: label }), width);
    }
    await expectWithinWidth(page.getByRole("button", { name: /^Show all \d+ themes$/ }), width);
  });
});

test("the remove-member button is in view", async ({ page }) => {
  await signIn(page);
  const { item: user } = (await (await page.request.get("/api/v1/users/self")).json()) as { item: User };
  const email = "alexandria.montgomery.featherstonehaugh@household.example.test";
  await page.route("**/api/v1/groups/members", route =>
    route.fulfill({
      json: [
        { id: user.id, name: user.name, email: user.email, role: "owner" },
        {
          id: "0f95dfcf-66ef-42d1-acd8-80027ae50967",
          name: "Alexandria Montgomery-Featherstonehaugh",
          email,
          role: "owner",
        },
      ],
    })
  );
  await page.goto("/collection/members");
  const row = page.getByRole("row", { name: /Alexandria/ });
  const remove = row.getByRole("button", { name: /^Remove Alexandria/ });
  await expect(remove).toBeEnabled();
  await atEachWidth(page, async width => {
    await expectWithinWidth(remove, width);
    await expect(row.getByText(email).filter({ visible: true })).toHaveCount(1);
    // The tabs stay on one line that scrolls; the page does not.
    const tools = page.getByRole("link", { name: "Tools", exact: true }).last();
    await tools.scrollIntoViewIfNeeded();
    await expectWithinWidth(tools, width);
    expect(await page.evaluate(() => scrollX)).toBe(0);
  });

  // The least room beside the sidebar, with larger text.
  await page.addStyleTag({ content: "html { font-size: 20px }" });
  await page.setViewportSize({ width: 769, height: 900 });
  await expect(row.getByText(email).filter({ visible: true })).toHaveCount(1);
  await expect
    .poll(() =>
      page.getByRole("table").evaluate(table => {
        const scroller = table.parentElement!;
        return scroller.scrollWidth - scroller.clientWidth;
      })
    )
    .toBeLessThanOrEqual(1);
});

test("the Value page shows whole amounts and its estimate column", async ({ page }) => {
  test.slow();
  const errors = await collectErrors(page);
  await signIn(page);
  const nested = Array.from({ length: 18 }, (_, i) => ({
    id: `level-${i}`,
    name: `Level ${i}`,
    parentId: i ? `level-${i - 1}` : undefined,
  }));
  const report: ValueReport = {
    history: [],
    locations: [{ id: "closet", name: LONG_NAME }, ...nested],
    tags: [
      {
        id: "tag",
        name: `Insured and appraised by ${UNBROKEN_NAME}`,
        icon: "",
        color: "",
        isVehicle: false,
      },
    ],
    items: [
      {
        id: "camera",
        name: `Cinema camera ${UNBROKEN_NAME}`,
        value: AMOUNT,
        valueSource: "purchase_price",
        isVehicle: false,
        asOf: "2026-01-15",
        tagIds: ["tag"],
        quantity: 7,
        locationId: "closet",
      },
      { id: "bench", name: "Workbench", asOf: "", tagIds: [], quantity: 1, isVehicle: false, valueSource: "" },
    ],
  };
  await page.route("**/api/v1/value", route => route.fulfill({ json: report }));
  await page.goto("/value");

  const row = page.getByRole("row", { name: /Cinema camera/ });
  const locations = page.getByRole("combobox", { name: "Location" });
  await expect(row).toBeVisible();
  await atEachWidth(page, async width => {
    await expectWithinWidth(page.getByRole("columnheader", { name: "Value", exact: true }), width);
    await expectWithinWidth(row.getByText("$2,412,833.34"), width);
    // Nothing is dropped where the columns are.
    await expect(row).toContainText(LONG_NAME);
    await expect(row).toContainText("7");
    await expect(row).toContainText("Jan 15, 2026");
    await expect(row).toContainText("Purchase price");
    await expect(row.getByRole("button", { name: /Insured and appraised/ })).toHaveCount(1);
    // A column squeezed to a few letters makes the row very tall.
    expect((await row.getByRole("link").boundingBox())!.width).toBeGreaterThan(60);
    for (const card of ["total", "household"]) {
      await expectWholeFigure(page.getByTestId(`value-card-${card}`), "$2,412,833.34");
    }
  });

  await page.setViewportSize({ width: 320, height: 900 });
  await locations.click();
  await expectWithinWidth(page.getByRole("listbox"), 320);
  for (const name of [LONG_NAME, "Level 17"]) {
    const option = page.getByRole("option", { name, exact: true });
    await option.scrollIntoViewIfNeeded();
    expect((await textBounds(option)).right).toBeLessThanOrEqual(320);
  }
  await page.keyboard.press("Escape");

  // A very large amount leaves room for the names of the tags beside it.
  report.items[0]!.value = 23_000_000_000;
  await page.reload();
  await expect(row.getByText("$23,000,000,000.00")).toBeVisible();
  await expect.poll(() => cutOff(page)).toEqual([]);
  const tagName = row.getByRole("button", { name: /Insured and appraised/ }).getByText(/Insured/);
  expect((await tagName.boundingBox())!.width).toBeGreaterThan(40);
  await page.addStyleTag({ content: "html { font-size: 20px }" });
  await expect.poll(async () => (await tagName.boundingBox())!.width).toBeGreaterThan(80);
  await expectWithinWidth(row.getByText("$23,000,000,000.00"), 320);
  await expect(row).toContainText("Value: ");
  await expect(row).toContainText("Purchase price");
  // Text at twice its size.
  report.items[0]!.value = AMOUNT;
  await page.reload();
  await expect(row).toBeVisible();
  await page.addStyleTag({ content: "html { font-size: 32px }" });
  await expect(row).toContainText("Value: ");
  const amount = row.getByText("$2,412,833.34", { exact: true });
  await expect
    .poll(async () => {
      const { height, lineHeight, right } = await textBounds(amount);
      return height < lineHeight * 1.5 && right <= 320;
    })
    .toBe(true);

  // With no amount to make room for it, the heading keeps to one line.
  report.items.shift();
  await page.setViewportSize({ width: 390, height: 900 });
  await page.reload();
  const heading = page.getByRole("columnheader", { name: "Value", exact: true });
  for (const width of [390, 820]) {
    await page.setViewportSize({ width, height: 900 });
    await expectWithinWidth(heading, width);
    const { height, lineHeight } = await textBounds(heading);
    expect(height).toBeLessThan(lineHeight * 1.5);
    const table = page.getByRole("table").filter({ has: heading }).locator("xpath=..");
    expect(await table.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1);
  }
  await expect.poll(() => cutOff(page)).toEqual([]);
  expect(errors).toEqual([]);
});

test("Home shows whole amounts and one-line location names", async ({ page }) => {
  test.slow();
  const errors = await collectErrors(page);
  await signIn(page);
  const types = (await (await page.request.get("/api/v1/entity-types")).json()) as {
    id: string;
    isLocation: boolean;
  }[];
  const entityTypeId = types.find(type => type.isLocation)!.id;
  for (const name of [LONG_NAME, UNBROKEN_NAME, "Shed"]) {
    const created = await page.request.post("/api/v1/entities", {
      data: { name, description: "", quantity: 1, tagIds: [], entityTypeId },
    });
    expect(created.ok()).toBeTruthy();
  }
  let totalItemPrice = AMOUNT;
  await page.route("**/api/v1/groups/statistics", async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), totalItemPrice } });
  });
  await page.goto("/home");

  const total = page.getByRole("heading", { name: "Total value" }).locator("xpath=../..");
  const location = (name: string) =>
    page
      .locator("#main-content")
      .getByRole("link")
      .filter({ hasText: name })
      .filter({ has: page.getByTitle(name) });
  await expect(page.locator("#main-content").getByText(UNBROKEN_NAME)).toBeVisible();
  await atEachWidth(page, async width => {
    await expectWholeFigure(total, "$2,412,833.34");
    const shed = (await location("Shed").boundingBox())!;
    for (const name of [LONG_NAME, UNBROKEN_NAME]) {
      await expectWithinWidth(location(name), width);
      expect((await location(name).boundingBox())!.height).toBeCloseTo(shed.height, 0);
    }
  });

  // Growing back must not depend on how small the figure was before.
  const size = () => total.getByText("$2,412,833.34").evaluate(element => getComputedStyle(element).fontSize);
  await expect.poll(size).toBe("24px");
  for (const width of [320, 1440, 390, 1440]) await page.setViewportSize({ width, height: 900 });
  await expect.poll(size).toBe("24px");

  totalItemPrice = 987_654_321_098.76;
  await page.setViewportSize({ width: 820, height: 900 });
  await page.reload();
  await expectWholeFigure(total, "$987,654,321,098.76");
  expect(errors).toEqual([]);
});
