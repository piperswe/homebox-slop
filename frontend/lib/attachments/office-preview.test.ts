import { expect, it } from "vitest";
import type { PreviewArchive } from "../../decoders/parsers/archive";
import { officeArchive } from "../../decoders/parsers/office";
import { MAX_PAGES, MAX_TEXT } from "../../decoders/parsers/types";

function archive(files: Record<string, string>): PreviewArchive {
  return {
    text: async name => {
      if (!(name in files)) throw new Error(`Missing fixture: ${name}`);
      return files[name]!;
    },
  } as PreviewArchive;
}

function presentation(format: "odp" | "pptx", slides: string[][]) {
  if (format === "odp") {
    return archive({
      "content.xml": `<office>${slides.map(paragraphs => `<page>${paragraphs.map(text => `<p>${text}</p>`).join("")}</page>`).join("")}</office>`,
    });
  }
  const files: Record<string, string> = {
    "ppt/presentation.xml": `<presentation>${slides.map((_, i) => `<sldId r:id="r${i}"/>`).join("")}</presentation>`,
    "ppt/_rels/presentation.xml.rels": `<Relationships>${slides.map((_, i) => `<Relationship Id="r${i}" Target="slides/s${i}.xml" Type="test/slide"/>`).join("")}</Relationships>`,
  };
  slides.forEach((paragraphs, i) => {
    files[`ppt/slides/s${i}.xml`] = `<slide>${paragraphs.map(text => `<p><t>${text}</t></p>`).join("")}</slide>`;
  });
  return archive(files);
}

it.each(["odp", "pptx"] as const)(
  "tracks %s slide text including separators and keeps the warning on later slides",
  async format => {
    for (const extra of [0, 1]) {
      const result = await officeArchive(
        presentation(format, [["x".repeat(MAX_TEXT - 2 + extra), "y"], ["next"]]),
        format
      );
      expect(result.partial).toBe(Boolean(extra));
      expect(result.sections?.[0]?.text).toHaveLength(MAX_TEXT - extra);
      expect(result.sections?.[1]?.text).toBe("next");
    }
  }
);

it.each(["odp", "pptx"] as const)("marks %s incomplete only above the slide-count limit", async format => {
  for (const extra of [0, 1]) {
    const slides = Array.from({ length: MAX_PAGES + extra }, () => ["content"]);
    const result = await officeArchive(presentation(format, slides), format);
    expect(result.sections).toHaveLength(MAX_PAGES);
    expect(result.partial).toBe(Boolean(extra));
  }
});

it.each(["odt", "docx"] as const)("combines %s text and markup truncation", async format => {
  const filename = format === "docx" ? "word/document.xml" : "content.xml";
  const content = "x".repeat(MAX_TEXT - 1);
  const paragraph = (text: string) => (format === "docx" ? `<p><t>${text}</t></p>` : `<p>${text}</p>`);
  const exact = await officeArchive(
    archive({ [filename]: `<document>${paragraph(content + "y")}</document>` }),
    format
  );
  expect(exact.partial).toBe(false);
  const over = await officeArchive(
    archive({ [filename]: `<document>${paragraph(content)}${paragraph("y")}</document>` }),
    format
  );
  expect(over.partial).toBe(true);
  expect(over.sections?.[0]?.html).toContain("<p>y</p>");
});
