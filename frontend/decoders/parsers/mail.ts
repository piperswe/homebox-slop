import PostalMime from "postal-mime";
import MsgReader from "@kenjiuno/msgreader";
import { MAX_TEXT, type DecodedPreview } from "./types";

export async function eml(bytes: Uint8Array<ArrayBuffer>): Promise<DecodedPreview> {
  const email = await new PostalMime({
    maxNestingDepth: 32,
    maxHeadersSize: 65536,
  }).parse(bytes);
  return previewEml(email);
}

const MAX_MAIL_ENTRIES = 50;

export function previewEml(email: Awaited<ReturnType<PostalMime["parse"]>>): DecodedPreview {
  const recipients = [email.to, email.cc, email.bcc].map(addresses =>
    addresses
      ?.flatMap(address => address.group ?? [address])
      .map(address => address.address || address.name)
      .filter(Boolean)
  );
  let remaining = MAX_MAIL_ENTRIES;
  const recipientRows = recipients.flatMap((addresses, index) => {
    if (!addresses?.length) return [];
    const selected = addresses.slice(0, remaining);
    remaining -= selected.length;
    return selected.length ? [[["To", "Cc", "Bcc"][index]!, selected.join(", ")]] : [];
  });
  return {
    format: "eml",
    partial:
      (email.text?.length ?? 0) > MAX_TEXT ||
      (email.html?.length ?? 0) > MAX_TEXT ||
      email.attachments.length > MAX_MAIL_ENTRIES ||
      recipients.reduce((sum, addresses) => sum + (addresses?.length ?? 0), 0) > MAX_MAIL_ENTRIES,
    sections: [
      {
        title: email.subject ?? "EML",
        rows: [
          ["From", email.from?.address || email.from?.name || ""],
          ...recipientRows,
          ["Date", email.date ?? ""],
          ...email.attachments.slice(0, MAX_MAIL_ENTRIES).map(part => ["Attachment", part.filename ?? part.mimeType]),
        ],
        text: email.text?.slice(0, MAX_TEXT),
        html: email.html?.slice(0, MAX_TEXT),
      },
    ],
  };
}

export function msg(bytes: Uint8Array<ArrayBuffer>): DecodedPreview {
  // The published CJS entry wraps the class in a default property. Bundlers
  // reading the same module as ESM may expose that wrapper as their default.
  const Reader = typeof MsgReader === "function" ? MsgReader : (Reflect.get(MsgReader, "default") as typeof MsgReader);
  return previewMsg(new Reader(bytes.buffer).getFileData());
}

export function previewMsg(message: ReturnType<MsgReader["getFileData"]>): DecodedPreview {
  if (message.error) throw new Error(message.error);
  const date = message.clientSubmitTime ?? message.messageDeliveryTime;
  const recipients = (message.recipients ?? [])
    .slice(0, MAX_MAIL_ENTRIES)
    .map(recipient => [
      (recipient.recipType ?? "to").toUpperCase(),
      recipient.smtpAddress ?? recipient.email ?? recipient.name ?? "",
    ]);
  let html = message.bodyHtml;
  const rawHtmlTruncated = !html && (message.html?.length ?? 0) > MAX_TEXT;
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
    format: "msg",
    partial:
      rawHtmlTruncated ||
      (message.body?.length ?? 0) > MAX_TEXT ||
      (html?.length ?? 0) > MAX_TEXT ||
      (message.attachments?.length ?? 0) > MAX_MAIL_ENTRIES ||
      (message.recipients?.length ?? 0) > MAX_MAIL_ENTRIES,
    sections: [
      {
        title: message.subject ?? "MSG",
        rows: [
          ["From", message.senderEmail ?? message.senderName ?? ""],
          ...recipients,
          ...(date ? [["Date", date]] : []),
          ...(message.attachments ?? [])
            .slice(0, MAX_MAIL_ENTRIES)
            .map(part => ["Attachment", part.fileName ?? part.fileNameShort ?? ""]),
        ],
        text: message.body?.slice(0, MAX_TEXT),
        html: html?.slice(0, MAX_TEXT),
      },
    ],
  };
}
