import PostalMime from "postal-mime";
import MsgReader from "@kenjiuno/msgreader";
import { MAX_TEXT, type DecodedPreview } from "./types";

export async function eml(bytes: Uint8Array<ArrayBuffer>): Promise<DecodedPreview> {
  const format = "eml";
  const email = await new PostalMime({
    maxNestingDepth: 32,
    maxHeadersSize: 65536,
  }).parse(bytes);
  return {
    format,
    sections: [
      {
        title: email.subject ?? "EML",
        rows: [
          ["From", email.from?.address ?? ""],
          [
            "To",
            email.to
              ?.map(address => address.address)
              .filter(Boolean)
              .join(", ") ?? "",
          ],
          ["Date", email.date ?? ""],
          ...email.attachments.slice(0, 50).map(part => ["Attachment", part.filename ?? part.mimeType]),
        ],
        text: email.text?.slice(0, MAX_TEXT),
        html: email.html?.slice(0, MAX_TEXT),
      },
    ],
  };
}

export function msg(bytes: Uint8Array<ArrayBuffer>): DecodedPreview {
  const format = "msg";
  // The published CJS entry wraps the class in a default property. Bundlers
  // reading the same module as ESM may expose that wrapper as their default.
  const Reader = typeof MsgReader === "function" ? MsgReader : (Reflect.get(MsgReader, "default") as typeof MsgReader);
  const message = new Reader(bytes.buffer).getFileData();
  if (message.error) throw new Error(message.error);
  const date = message.clientSubmitTime ?? message.messageDeliveryTime;
  const recipients = (message.recipients ?? [])
    .slice(0, 50)
    .map(recipient => [
      (recipient.recipType ?? "to").toUpperCase(),
      recipient.smtpAddress ?? recipient.email ?? recipient.name ?? "",
    ]);
  let html = message.bodyHtml;
  if (!html && message.html) {
    const encodings: Record<number, string> = {
      932: "shift_jis",
      1250: "windows-1250",
      1251: "windows-1251",
      1252: "windows-1252",
    };
    html = new TextDecoder(encodings[message.internetCodepage ?? 65001] ?? "utf-8").decode(
      message.html.subarray(0, MAX_TEXT)
    );
  }
  return {
    format,
    sections: [
      {
        title: message.subject ?? "MSG",
        rows: [
          ["From", message.senderEmail ?? message.senderName ?? ""],
          ...recipients,
          ...(date ? [["Date", date]] : []),
          ...(message.attachments ?? [])
            .slice(0, 50)
            .map(part => ["Attachment", part.fileName ?? part.fileNameShort ?? ""]),
        ],
        text: message.body?.slice(0, MAX_TEXT),
        html: html?.slice(0, MAX_TEXT),
      },
    ],
  };
}
