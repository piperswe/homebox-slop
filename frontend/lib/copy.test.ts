import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { IntlMessageFormat } from "intl-messageformat";
import { describe, expect, it } from "vitest";

type Messages = { [key: string]: string | Messages };

const folder = fileURLToPath(new URL("../locales/", import.meta.url));
const read = (name: string) => flatten(JSON.parse(readFileSync(folder + name, "utf8")) as Messages);

function flatten(messages: Messages, prefix = "", out: Record<string, string> = {}) {
  for (const [key, value] of Object.entries(messages)) {
    if (typeof value === "string") out[prefix + key] = value;
    else flatten(value, prefix + key + ".", out);
  }
  return out;
}

/** The arguments of an ICU message, and its text without them. */
function parse(message: string) {
  const args = new Set<string>();
  // What an apostrophe quotes is text, such as the HTML in a hint.
  const source = message.replace(/'([{}<][^']*)'/g, (_, quoted: string) => quoted.replace(/[{}]/g, "\uFFFC"));
  let at = 0;
  function text(nested: boolean): string {
    let out = "";
    while (at < source.length) {
      const char = source[at++]!;
      if (char === "}" && nested) return out;
      out += char === "{" ? argument() : char;
    }
    return out;
  }
  function argument(): string {
    const end = source.slice(at).search(/[,}]/) + at;
    args.add(source.slice(at, end).trim());
    at = end + 1;
    if (source[end] === "}") return "\uFFFC";
    const branches: string[] = [];
    while (at < source.length) {
      const char = source[at++];
      if (char === "}") break;
      if (char === "{") branches.push(text(true));
    }
    return branches.join(". ") || "\uFFFC";
  }
  return { text: text(false), args: [...args].sort() };
}

const english = read("en.json");
const copy = Object.entries(english).map(([key, message]) => ({ key, text: parse(message).text }));
/** The keys whose text matches, apart from the ones that are allowed to. */
const using = (pattern: RegExp, allowed: string[] = []) => {
  const found = copy.filter(entry => pattern.test(entry.text)).map(entry => entry.key);
  // An exception that is not needed any more has to go.
  expect(allowed.filter(key => !found.includes(key))).toEqual([]);
  return found
    .filter(key => !allowed.includes(key))
    .map(key => key + ": " + english[key])
    .join("\n");
};

// Names keep their capitals. Do not add an ordinary word.
const names = [
  ..."HomeBox Garage CarData ConnectedDrive BMW Chrome Edge Brother Discord GitHub English Kubernetes MacBook".split(
    " "
  ),
  ..."Barcodespider Discogs DisplayPort Wi-Fi Cloudflare Anthropic OpenAI Google Gemini Voyage Ollama Type-C KiB MiB".split(
    " "
  ),
  ..."Home Assistant|GitHub Actions|Touch ID|Windows Hello|USB Power Delivery|DisplayPort Alt Mode".split("|"),
  ..."Browser Run|MusicBrainz|Open Library|Open Facts|Exa|Kagi|JavaScript|Open Icecat|Wayback Machine|Internet Archive".split(
    "|"
  ),
  // A page or a tab that a sentence points to.
  ..."Shift key|BMW Inspection|from Home|Former vehicles|in Ownership|in Usage|Value page|Open Maintenance".split("|"),
  ..."Search index tab|Model profiles tab|Connections tab|Assignments tab|Usage and costs tab|under Assignments|Review changes|Photo search".split(
    "|"
  ),
  // What providers call their interfaces, and a choice in the AI settings.
  ..."Chat completions|Responses interfaces|Any JSON|Workers AI".split("|"),
].sort((a, b) => b.length - a.length);

describe("English copy", () => {
  it("is in sentence case", () => {
    const skip = /^(languages|currencies|components\.label_template\.presets)\./;
    const capital = /(?<=[\p{L}\p{N},;)\uFFFC–—-] )(?:\p{Lu}\p{Ll}[\p{L}'’]*)/gu;
    const wrong = copy.flatMap(({ key, text }) => {
      if (skip.test(key)) return [];
      let rest = text.replace(/<[^>]*>|“[^”]*”|https?:\S+/g, "\uFFFC.");
      for (const name of names) rest = rest.replaceAll(name, name.toLowerCase());
      return [...rest.matchAll(capital)].map(match => `${key}: ${match[0]} in “${text}”`);
    });
    expect(wrong.join("\n")).toBe("");
  });

  it("calls a collection a collection", () => {
    expect(
      using(/\bgroups?\b/i, [
        // Membership of a group at the identity provider.
        "index.toast.oidc_access_denied",
        // Kinds of file, layers of a label, and services that belong together.
        "attachment_catalog.category_group",
        "components.label_template.editor.layers.group",
        "components.label_template.editor.element.type_group",
        "garage.catalog.partial_group",
        "service_log.add.plan_help",
      ])
    ).toBe("");
    expect(using(/collection options|manage collection/i)).toBe("");
  });

  it("calls an item an item", () => {
    expect(using(/\bentit(y|ies)\b|\bitem records?\b|\bcontainers?\b/i)).toBe("");
    // An asset ID is the number on a label. Digital assets are software and licences.
    expect(using(/\bassets?\b(?! IDs?\b)/i, ["attachment_catalog.groups.software"])).toBe("");
  });

  it("adds and saves", () => {
    // Somebody without an account cannot add one to anything yet.
    const signUp = "index.register";
    expect(using(/^(create|submit|update)\b/i, [signUp])).toBe("");
    expect(using(/\b(submit|save changes)\b/i)).toBe("");
    expect(
      using(/\bcreat(e|ed|es|ing)\b/i, [
        signUp,
        // The time stamp of a record or a file.
        "global.created",
        "items.created_at",
        "components.item.attachment_preview.embedded_metadata.fields.created",
        "profile.api_key_created",
        "profile.passkeys.created",
        "tools.backups_set.table.created",
        // What happens to a file, and what an account may do.
        "attachment_catalog.replace_info",
        "ai.local_help",
      ])
    ).toBe("");
  });

  it("has no developer wording", () => {
    expect(
      using(/\bHBOX_|\bIANA\b|\b[a-z]+_[a-z_]+\b/, [
        // The file, the template and the answer of the server have these names in them.
        "components.app.import_dialog.change_warning",
        "profile.workload_identity.usage_help",
        "reports.label_generator.template_hint",
        "tools.actions_set.ensure_import_refs_sub",
        "tools.import_export_set.import_sub",
      ])
    ).toBe("");
    expect(
      using(/provenance|\bembeddings?\b|\bartifacts?\b|dry run|deterministic|bill of materials/i, [
        // A kind of file.
        "attachment_catalog.labels.bill_of_materials",
        // The kinds of model, by the names that providers list them under.
        "ai.operations.embeddings",
        "ai.operations.image",
      ])
    ).toBe("");
    expect(using(/#\d{4,}/)).toBe("");
  });

  it("is written with care", () => {
    expect(using(/\bcan not\b|\boccured\b|\bHomebox\b/)).toBe("");
    expect(using(/\p{Extended_Pictographic}/u)).toBe("");
    expect(using(/\.\.\.| {2}/)).toBe("");
  });
});

it("has only messages that can be shown", () => {
  const broken: string[] = [];
  for (const name of readdirSync(folder).filter(name => name.endsWith(".json"))) {
    for (const [key, message] of Object.entries(read(name))) {
      try {
        new IntlMessageFormat(message, "en");
      } catch (error) {
        broken.push(`${name} ${key}: ${String(error)}`);
      }
    }
  }
  expect(broken.join("\n")).toBe("");
});

it("names every column of the item table", () => {
  // The column picker builds these keys from the columns' ids.
  const columns = readFileSync(
    fileURLToPath(new URL("../components/Item/View/table/columns.ts", import.meta.url)),
    "utf8"
  );
  const ids = [...columns.matchAll(/^\s+id: "(\w+)"/gm)].map(match => match[1]!);
  expect(ids).toContain("createdAt");
  const keys = ids
    .filter(id => id !== "select" && id !== "actions")
    .map(id => "items." + id.replace(/[A-Z]/g, letter => "_" + letter.toLowerCase()));
  expect(keys.filter(key => !english[key])).toEqual([]);
});

describe("the other languages", () => {
  for (const name of readdirSync(folder).filter(name => name.endsWith(".json") && name !== "en.json")) {
    it(name + " has no key or placeholder that English lacks", () => {
      const messages = read(name);
      expect(Object.keys(messages).filter(key => !(key in english))).toEqual([]);
      const wrong = Object.entries(messages).filter(
        ([key, message]) => !parse(message).args.every(name => parse(english[key]!).args.includes(name))
      );
      expect(wrong.map(([key, message]) => `${key}: ${message}`).join("\n")).toBe("");
      // The code gives text for a plain argument, and text formatted as a number is "NaN".
      const formats = (message: string) => message.match(/\{\s*\w+\s*,\s*(number|date|time)\b/g) ?? [];
      const squash = (text: string) => text.replace(/\s/g, "");
      const formatted = Object.entries(messages).filter(
        ([key, message]) =>
          !formats(message).every(format => formats(english[key]!).map(squash).includes(squash(format)))
      );
      expect(formatted.map(([key, message]) => `${key}: ${message}`).join("\n")).toBe("");
    });
  }
});
