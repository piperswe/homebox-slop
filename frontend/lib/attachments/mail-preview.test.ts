import { expect, it } from "vitest";
import { eml, previewEml, previewMsg } from "../../decoders/parsers/mail";
import { MAX_TEXT } from "../../decoders/parsers/types";
import { calendar } from "../../decoders/parsers/calendar";
import { structured } from "../../decoders/parsers/structured";

it.each(["body", "html", "recipients", "attachments", "combined"] as const)(
  "marks EML and MSG partial only when %s exceed the preview limits",
  field => {
    for (const over of [false, true]) {
      const oversized = (name: string) => Number(over && (field === name || field === "combined"));
      const body = "a".repeat(MAX_TEXT + oversized("body"));
      const html = "b".repeat(MAX_TEXT + oversized("html"));
      const recipientCount = 50 + oversized("recipients");
      const attachmentCount = 50 + oversized("attachments");
      const address = { name: "Reader", address: "reader@example.net" };
      const eml = previewEml({
        text: body,
        html,
        headers: [],
        headerLines: [],
        to: [{ name: "Readers", group: Array.from({ length: recipientCount - 1 }, () => address) }],
        cc: [address],
        attachments: Array.from({ length: attachmentCount }, () => ({
          filename: "fixture.txt",
          mimeType: "text/plain",
          disposition: "attachment" as const,
          content: new ArrayBuffer(0),
        })),
      });
      const msg = previewMsg({
        dataType: "msg",
        body,
        bodyHtml: html,
        recipients: Array.from({ length: recipientCount }, () => ({ dataType: "recipient", email: address.address })),
        attachments: Array.from({ length: attachmentCount }, () => ({
          dataType: "attachment",
          fileName: "fixture.txt",
        })),
      });
      for (const result of [eml, msg]) {
        const section = result.sections?.[0];
        expect(result.partial).toBe(over);
        expect(section?.text).toHaveLength(MAX_TEXT);
        expect(section?.html).toHaveLength(MAX_TEXT);
        expect(section?.rows?.filter(([label]) => label === "Attachment")).toHaveLength(50);
      }
      expect(msg.sections?.[0]?.rows?.filter(([label]) => label === "TO")).toHaveLength(50);
      expect(
        eml.sections?.[0]?.rows
          ?.filter(([label]) => label === "To" || label === "Cc")
          .flatMap(([, value]) => value?.split(", "))
      ).toHaveLength(50);
    }
  }
);

it.each([0, 1])("tracks raw MSG HTML bytes at the byte limit + %i", extra => {
  const html = new Uint8Array(MAX_TEXT + extra).fill(97);
  const preview = previewMsg({ dataType: "msg", html });
  expect(preview.sections?.[0]?.html).toHaveLength(MAX_TEXT);
  expect(preview.partial).toBe(Boolean(extra));
});

it("parses a truncated MIME body and preserves its preview limit", async () => {
  const bytes = new TextEncoder().encode(
    "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
      Buffer.from("a".repeat(MAX_TEXT + 1)).toString("base64")
  );
  const preview = await eml(bytes);
  expect(preview.partial).toBe(true);
  expect(preview.sections?.[0]?.text).toHaveLength(MAX_TEXT);
});

it.each([0, 1])("tracks calendar and vCard field limits at 4000 + %i", extra => {
  const value = "x".repeat(4000 + extra);
  expect(
    calendar(`BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nDESCRIPTION:${value}\r\nEND:VEVENT\r\nEND:VCALENDAR`)
      .partial
  ).toBe(Boolean(extra));
  expect(structured("vcf", new TextEncoder().encode(`BEGIN:VCARD\nNOTE:${value}\nEND:VCARD`)).partial).toBe(
    Boolean(extra)
  );
});

it.each([
  ["Jane Doe, bob@example.net", "Jane Doe, bob@example.net"],
  ["Jane Doe", "Jane Doe"],
  ["Team: Jane Doe, bob@example.net;", "Jane Doe, bob@example.net"],
])("preserves name-only recipients in a parsed To header: %s", async (header, expected) => {
  const bytes = new TextEncoder().encode(`To: ${header}\r\nSubject: Example\r\n\r\nBody`);
  const result = await eml(bytes);
  expect(result.sections?.[0]?.rows).toContainEqual(["To", expected]);
  expect(result.partial).toBe(false);
});

it("shows a name-only sender and omits empty recipients", async () => {
  const bytes = new TextEncoder().encode("From: Jane Doe\r\nTo: <>, Team: <>, bob@example.net;\r\nCc: <>\r\n\r\nBody");
  const result = await eml(bytes);
  expect(result.sections?.[0]?.rows).toContainEqual(["From", "Jane Doe"]);
  expect(result.sections?.[0]?.rows).toContainEqual(["To", "bob@example.net"]);
  expect(result.sections?.[0]?.rows?.some(([label]) => label === "Cc")).toBe(false);
  expect(result.partial).toBe(false);
});
