// Screenshots every page and lists what can be measured. Pages come from
// frontend/pages, so a new page cannot be forgotten.
//   node capture.mjs <run-dir> [options]
// Images and report*.json go to <run-dir>/shots. A later run with other options
// adds to them. Exits 1 if any page or tab failed.
// --only <regex>   pages whose path matches, for auditing one section
// --widths <list>  default 1440,820,390
// --tabs           also open each tab of a page
// --theme <name>   a theme from Profile, such as night
// --empty          use a new account with only the default tags and locations
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { parseArgs } from "node:util";
import { frontend, login, openPage, openRun, visit } from "./app.mjs";
import { measure } from "./measure.mjs";

const { values: options, positionals } = parseArgs({
  allowPositionals: true,
  options: {
    only: { type: "string", default: "" },
    widths: { type: "string", default: "1440,820,390" },
    tabs: { type: "boolean" },
    theme: { type: "string" },
    empty: { type: "boolean" },
  },
});
const [dir] = positionals;
const run = await openRun(dir);
const base = run.url;
const out = `${dir}/shots`;
const ids = JSON.parse(readFileSync(`${dir}/ids.json`, "utf8"));
const only = new RegExp(options.only);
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
    else if (options.empty) {
      // A new account has no records of its own, and may not see the others.
      if (only.test(path)) skipped.push(path);
    } else {
      const records = ids[path.split("/")[1]];
      if (!records && only.test(path)) skipped.push(path);
      for (const [kind, id] of Object.entries(records ?? {})) {
        found.set(path.replace("[id]", id), path.slice(1).replace("[id]", kind).replaceAll("/", "-"));
      }
    }
  }
  return {
    pages: [...found].filter(([path]) => only.test(path)),
    skipped,
  };
}

const { pages, skipped } = listPages();
if (!pages.length) throw new Error(`no page to open matches ${options.only}`);

let account = run.session;
if (options.empty) {
  const email = `empty-${Date.now()}@example.com`;
  const password = "Empty fixture 1";
  const send = async (method, path, body, token) => {
    const response = await fetch(`${base}/api/v1${path}`, {
      method,
      headers: { "content-type": "application/json", ...(token && { Authorization: token }) },
      body: JSON.stringify(body),
    });
    if (!response.ok) throw new Error(`${path}: ${response.status}`);
  };
  await send("POST", "/users/register", { name: "Alexandria Montgomery-Fitzgerald", email, password });
  account = await login(base, email, password);
  // Optional features on, so that their pages show an empty state and not "turned off".
  const features = { name: "Home", currency: "USD", cablesEnabled: true };
  await send("PUT", "/groups", { ...features, garage: { enabled: true, timeZone: "America/Chicago" } }, account.token);
}

mkdirSync(out, { recursive: true });
const suffix = (options.theme ? `-${options.theme}` : "") + (options.empty ? "-empty" : "");
const reportFile = `${out}/report${suffix}.json`;
const readReport = () => (existsSync(reportFile) ? JSON.parse(readFileSync(reportFile, "utf8")) : {});
const opened = new Set();
const report = {};
for (const width of options.widths.split(",").map(Number)) {
  for (const signedOut of [false, true]) {
    const group = pages.filter(([path]) => signedOutPages.has(path) === signedOut);
    if (!group.length) continue;
    const { page, errors, close } = await openPage(base, {
      session: signedOut ? undefined : account,
      width,
      theme: options.theme,
    });
    /** Does `open`, then photographs and measures. A failure leaves the other images alone. */
    const record = async (label, path, open) => {
      const file = `${label}-${width}${suffix}.png`;
      errors.length = 0;
      try {
        await open();
        const at = new URL(page.url()).pathname;
        const measured = await measure(page);
        if (options.theme && measured.theme !== options.theme) throw new Error(`theme is ${measured.theme}`);
        await page.screenshot({ path: `${out}/${file}`, fullPage: true, animations: "disabled" });
        report[file] = { path, width, ...(at !== path && { redirectedTo: at }), ...measured, errors: [...errors] };
      } catch (error) {
        report[file] = { path, width, failed: error.message.split("\n")[0] };
      }
      return report[file];
    };
    for (const [path, label] of group) {
      // Replace what an earlier run has of this page, its tabs included.
      opened.add(`${width} ${path}`);
      for (const [file, old] of Object.entries(readReport())) {
        if (old.path === path && old.width === width) rmSync(`${out}/${file}`, { force: true });
      }
      const first = await record(label, path, () => visit(page, base + path));
      // A redirect leads to a page that has a path of its own here.
      if (!options.tabs || first.failed || first.redirectedTo) continue;
      const tabs = page.locator("main").getByRole("tab");
      const closed = await tabs.evaluateAll(all =>
        all.map((tab, i) => [i, tab.textContent, tab.ariaSelected]).filter(([, , selected]) => selected !== "true"),
      );
      for (const [i, text] of closed) {
        const name = text.trim().toLowerCase().replace(/\W+/g, "-") || i;
        await record(`${label}-tab-${name}`, path, async () => {
          await tabs.nth(i).click({ timeout: 5000 });
          await page.waitForTimeout(900);
        });
      }
    }
    await close();
  }
}

// Read again now: another capture may have added its pages in the meantime.
const others = Object.entries(readReport()).filter(([, old]) => !opened.has(`${old.width} ${old.path}`));
writeFileSync(reportFile, JSON.stringify({ ...Object.fromEntries(others), ...report }, null, 2));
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
const failed = Object.values(report).filter(r => r.failed).length;
console.log(`\n${Object.keys(report).length - failed} screenshots in ${out}. Details: ${reportFile}`);
if (skipped.length) console.log("Not opened, no record for:", skipped.join(", "));
if (failed) console.log(`${failed} FAILED`);
process.exitCode = failed ? 1 : 0;
