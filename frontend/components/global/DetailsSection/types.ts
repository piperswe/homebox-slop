import { validDate } from "../../../composables/utils";

export type StringLike = string | number | boolean;

type BaseDetail = {
  id?: string;
  name: string;
  literalName?: boolean;
  slot?: string;
  /** The item field the edit form opens for this row. */
  field?: string;
  /** Zero is a value here, not a missing one. */
  always?: boolean;
};

type DateDetail = BaseDetail & {
  type: "date";
  text: Date | string;
  date: boolean;
};

type CurrencyDetail = BaseDetail & {
  type: "currency";
  /** null when it is not known. Zero is an amount. */
  text: number | null;
};

type LinkDetail = BaseDetail & {
  type: "link";
  text: string;
  href: string;
};

type MarkdownDetail = BaseDetail & {
  type: "markdown";
  text: string;
};

export type Detail = BaseDetail & {
  text: StringLike;
  type?: "text";
  copyable?: boolean;
};

export type AnyDetail = DateDetail | CurrencyDetail | LinkDetail | MarkdownDetail | Detail;

export type Details = Array<Detail | AnyDetail>;

export function filterZeroValues(details: Details): Details {
  return details.filter(detail => {
    if (detail.always) return true;
    switch (detail.type) {
      case "date":
        return validDate(detail.text);
      case "currency":
        return Number.isFinite(detail.text);
      case "link":
        return !!detail.text && !!detail.href;
      case undefined:
      case "text":
      case "markdown":
        if (typeof detail.text === "number") return Number.isFinite(detail.text) && detail.text !== 0;
        return Boolean(detail.text);
      default:
        console.warn("Unknown detail type (this should never happen)", detail);
        return false;
    }
  });
}
