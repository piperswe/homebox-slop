// Screenshots every page and lists what can be measured. Pages come from
// frontend/pages, so a new page cannot be forgotten.
//   node capture.mjs <base-url> <ids.json> <out-dir> [options]
// --only <regex>   pages whose path matches, for auditing one section
// --widths <list>  default 1440,820,390
// --tabs           also open each tab of a page
// --dark           use the dark colour scheme
// --empty          use a new account without items, for empty states
import { mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { parseArgs } from "node:util";
import { frontend, login, openPage, visit } from "./app.mjs";

const { values: options, positionals } = parseArgs({
  allowPositionals: true,
  options: {
    only: { type: "string", default: "" },
    widths: { type: "string", default: "1440,820,390" },
    tabs: { type: "boolean" },
    dark: { type: "boolean" },
    empty: { type: "boolean" },
  },
});
const [base, idsFile, out] = positionals;
if (!out) throw new Error("usage: node capture.mjs <base-url> <ids.json> <out-dir> [options]");
const ids = JSON.parse(readFileSync(idsFile, "utf8"));
const signedOutPages = new Set(["/", "/forgot-password", "/reset-password"]);

/** Every page's path. A page with [id] gets one path for each kind of record. */
function listPages() {
  const found = new Map();
  const skipped = [];
  for (const file of readdirSync(`${frontend}pages`, {
    recursive: true,
    encoding: "utf8",
  }).sort()) {
    if (!file.endsWith(".vue")) continue;
    const path = `/${file.replace(/\.vue$/, "").replaceAll("\\", "/")}`.replace(/\/index(?=\/|$)/g, "") || "/";
    if (path.includes("[...")) found.set("/no-such-page", "not-found");
    else if (!path.includes("[id]")) found.set(path, path.slice(1).replaceAll("/", "-") || "sign-in");
    else {
      const records = ids[path.split("/")[1]];
      if (!records) skipped.push(path);
      for (const [kind, id] of Object.entries(records ?? {})) {
        found.set(path.replace("[id]", id), path.slice(1).replace("[id]", kind).replaceAll("/", "-"));
      }
    }
  }
  return {
    pages: [...found].filter(([path]) => new RegExp(options.only).test(path)),
    skipped,
  };
}

/** Runs in the page. Results are leads to look at, not findings. */
function measure() {
  const box = element => element.getBoundingClientRect();
  const visible = element => {
    const { width, height } = box(element);
    const style = getComputedStyle(element);
    return width > 1 && height > 1 && style.visibility !== "hidden" && Number(style.opacity) > 0;
  };
  const name = element =>
    (
      element.getAttribute("aria-label") ||
      element.textContent ||
      element.getAttribute("placeholder") ||
      element.tagName
    )
      .trim()
      .replace(/\s+/g, " ")
      .slice(0, 50);
  const unique = list => [...new Set(list)];
  const scroller = element => {
    for (let parent = element.parentElement; parent; parent = parent.parentElement) {
      if (/auto|scroll/.test(getComputedStyle(parent).overflowX) && parent.scrollWidth > parent.clientWidth + 2)
        return parent;
    }
  };

  const cut = [];
  const scrolls = [];
  for (const element of document.querySelectorAll("button,a,input,select,textarea,[role=combobox],h1,h2,h3,td")) {
    if (!visible(element) || (box(element).right <= innerWidth + 4 && box(element).left >= -4)) continue;
    if (element.closest("[data-sidebar],.sr-only")) continue;
    (scroller(element) ? scrolls : cut).push(name(element));
  }

  const small = [];
  const unnamed = [];
  for (const element of document.querySelectorAll(
    "button,input:not([type=hidden]),select,[role=combobox],a:not(p a)",
  )) {
    if (!visible(element) || element.closest("[aria-hidden=true]")) continue;
    const { width, height } = box(element);
    // A link in words is as tall as its text; the sidebar's edge is also a button.
    const exempt = (element.tagName === "A" && element.textContent.trim()) || element.dataset.sidebar === "rail";
    if (!exempt && (width < 24 || height < 24)) {
      const checkbox = element.type === "checkbox" || element.getAttribute("role") === "checkbox";
      small.push(`${checkbox ? "checkbox" : name(element)} ${Math.round(width)}x${Math.round(height)}`);
    }
    const named =
      element.getAttribute("aria-label") ||
      element.getAttribute("aria-labelledby") ||
      element.title ||
      element.labels?.length ||
      element.textContent.trim() ||
      element.querySelector("img[alt]:not([alt=''])");
    if (!named) unnamed.push(element.outerHTML.slice(0, 160));
  }

  // Colours go through a canvas, so that any CSS colour syntax works.
  const context = Object.assign(document.createElement("canvas"), {
    width: 1,
    height: 1,
  }).getContext("2d", {
    willReadFrequently: true,
  });
  const rgba = color => {
    context.clearRect(0, 0, 1, 1);
    context.fillStyle = color;
    context.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = context.getImageData(0, 0, 1, 1).data;
    return [r, g, b, a / 255];
  };
  const luminance = rgb => {
    const [r, g, b] = rgb.map(v => (v / 255 <= 0.03928 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  /** undefined where the text is on a picture or a see-through layer: look at those. */
  const background = element => {
    for (let parent = element; parent; parent = parent.parentElement) {
      const style = getComputedStyle(parent);
      if (style.backgroundImage !== "none") return undefined;
      const color = rgba(style.backgroundColor);
      if (color[3] > 0.99) return color;
      if (color[3] > 0) return undefined;
    }
    return [255, 255, 255, 1];
  };
  const lowContrast = {};
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
    const text = walker.currentNode.textContent.trim();
    const element = walker.currentNode.parentElement;
    if (!text || !visible(element) || element.closest("[disabled],[aria-disabled=true],.sr-only")) continue;
    const back = background(element);
    if (!back) continue;
    const style = getComputedStyle(element);
    const front = rgba(style.color);
    const mixed = front.slice(0, 3).map((v, i) => v * front[3] + back[i] * (1 - front[3]));
    const [light, darker] = [luminance(mixed), luminance(back.slice(0, 3))].sort((a, b) => b - a);
    const ratio = (light + 0.05) / (darker + 0.05);
    const size = parseFloat(style.fontSize);
    const large = size >= 24 || (size >= 18.66 && Number(style.fontWeight) >= 700);
    if (ratio < (large ? 3 : 4.5)) lowContrast[text.slice(0, 40)] = Number(ratio.toFixed(2));
  }

  return {
    title: document.title,
    h1: [...document.querySelectorAll("h1")].filter(visible).map(name),
    pageScrollsSideways: document.documentElement.scrollWidth > innerWidth + 1,
    cut: unique(cut),
    insideSidewaysScroll: unique(scrolls).length,
    small: unique(small),
    unnamed: unique(unnamed),
    lowContrast,
  };
}

mkdirSync(out, { recursive: true });
let account = await login(base);
if (options.empty) {
  const email = `empty-${Date.now()}@example.com`;
  const password = "Empty fixture 1";
  const created = await fetch(`${base}/api/v1/users/register`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      name: "Alexandria Montgomery-Fitzgerald",
      email,
      password,
    }),
  });
  if (!created.ok) throw new Error(`register: ${created.status}`);
  account = await login(base, email, password);
}

const { pages, skipped } = listPages();
if (!pages.length) throw new Error(`no page matches ${options.only}`);
const suffix = (options.dark ? "-dark" : "") + (options.empty ? "-empty" : "");
const report = {};
for (const width of options.widths.split(",").map(Number)) {
  for (const signedOut of [false, true]) {
    const group = pages.filter(([path]) => signedOutPages.has(path) === signedOut);
    if (!group.length) continue;
    const { page, errors, close } = await openPage(base, {
      session: signedOut ? undefined : account,
      width,
      dark: options.dark,
    });
    const record = async (label, path) => {
      const file = `${label}-${width}${suffix}.png`;
      await page.screenshot({
        path: `${out}/${file}`,
        fullPage: true,
        animations: "disabled",
      });
      const at = new URL(page.url()).pathname;
      report[file] = {
        path,
        ...(at !== path && { redirectedTo: at }),
        ...(await page.evaluate(measure)),
        errors: errors.splice(0),
      };
    };
    for (const [path, label] of group) {
      try {
        await visit(page, base + path);
        await record(label, path);
        const tabs = page.locator("main").getByRole("tab");
        // A redirect leads to a page that has a path of its own here.
        const openTabs = options.tabs && !report[`${label}-${width}${suffix}.png`].redirectedTo;
        for (let i = 1; openTabs && i < (await tabs.count()); i++) {
          const name = (await tabs.nth(i).innerText()).trim().toLowerCase().replace(/\W+/g, "-");
          await tabs.nth(i).click();
          await page.waitForTimeout(900);
          await record(`${label}-tab-${name}`, path);
        }
      } catch (error) {
        report[`${label}-${width}${suffix}.png`] = {
          path,
          failed: error.message.split("\n")[0],
        };
      }
    }
    await close();
  }
}

writeFileSync(`${out}/report${suffix}.json`, JSON.stringify(report, null, 2));
for (const [file, r] of Object.entries(report)) {
  const leads = [
    r.failed && `FAILED ${r.failed}`,
    r.redirectedTo && `redirects to ${r.redirectedTo}`,
    r.pageScrollsSideways && "page scrolls sideways",
    ...["cut", "small", "unnamed", "errors"].map(kind => r[kind]?.length && `${kind} ${r[kind].length}`),
    r.lowContrast && Object.keys(r.lowContrast).length && `low contrast ${Object.keys(r.lowContrast).length}`,
    r.h1 && r.h1.length !== 1 && `${r.h1.length} h1`,
  ].filter(Boolean);
  console.log(file, leads.join(", "));
}
// The same lead on many pages is usually one shared component, so one finding.
const repeated = new Map();
for (const [file, r] of Object.entries(report)) {
  const texts = Object.entries(r.lowContrast ?? {}).map(([text, ratio]) => `low contrast ${ratio}: ${text}`);
  for (const kind of ["cut", "small", "unnamed", "errors"])
    texts.push(...(r[kind] ?? []).map(text => `${kind}: ${text}`));
  for (const text of texts) repeated.set(text, [...(repeated.get(text) ?? []), file]);
}
console.log("\nLeads by number of screenshots:");
for (const [text, files] of [...repeated].sort((a, b) => b[1].length - a[1].length).slice(0, 40)) {
  console.log(`${String(files.length).padStart(4)}  ${text.slice(0, 110)}  (${files[0]})`);
}
console.log(`\n${Object.keys(report).length} screenshots in ${out}. Details: report${suffix}.json`);
if (skipped.length) console.log("No seeded record for:", skipped.join(", "));
