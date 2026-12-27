/* eslint-disable @typescript-eslint/no-explicit-any */
import type { Requests } from "../../requests";
import { route } from ".";
import { isDateOnlyString, parseDateOnly } from "../../datelib/dateOnly";

const ZERO_DATE = "0001-01-01T00:00:00Z";

type BaseApiType = {
  createdAt: string;
  updatedAt: string;

  [key: string]: any;
};

export function hasKey(obj: Record<string, any>, key: string): obj is Required<BaseApiType> {
  return key in obj ? typeof obj[key] === "string" : false;
}

export function parseDate<T>(obj: T, keys: Array<keyof T> = []): T {
  const result = { ...obj };
  [...keys, "createdAt", "updatedAt"].forEach(key => {
    // @ts-expect-error - TS doesn't know that we're checking for the key above
    if (hasKey(result, key)) {
      const value = result[key] as string;

      if (value === "" || value.startsWith(ZERO_DATE) || value === "0001-01-01") {
        result[key] = new Date(ZERO_DATE);
        return;
      }

      // Date-only fields carry local calendar components, while timestamps
      // retain their original instant. Never mutate today's date one field
      // at a time: a month-end clock date can roll into the wrong month.
      if (value.includes("T")) {
        result[key] = new Date(value);
        return;
      }

      if (!isDateOnlyString(value)) {
        result[key] = new Date(NaN);
        return;
      }

      result[key] = parseDateOnly(value) ?? new Date(NaN);
    }
  });

  return result;
}

export class BaseAPI {
  http: Requests;
  attachmentToken: string;

  constructor(requests: Requests, attachmentToken = "") {
    this.http = requests;
    this.attachmentToken = attachmentToken;
  }

  // if an attachmentToken is present, it will be added to URL as a query param
  // this is done with a simple appending of the query param to the URL. If your
  // URL already has a query param, this will not work.
  authURL(url: string): string {
    if (this.attachmentToken) {
      const params: Record<string, string> = { access_token: this.attachmentToken };

      const prefs = useViewPreferences();
      if (prefs.value.collectionId) {
        params.tenant = prefs.value.collectionId;
      }

      return route(url, params);
    }
    return route(url);
  }

  /**
   * dropFields will remove any fields that are specified in the fields array
   * additionally, it will remove the `createdAt` and `updatedAt` fields if they
   * are present. This is useful for when you want to send a subset of fields to
   * the server like when performing an update.
   */
  protected dropFields<T>(obj: T, keys: Array<keyof T> = []): T {
    const result = { ...obj };
    [...keys, "createdAt", "updatedAt"].forEach(key => {
      // @ts-expect-error - TS doesn't know that we're checking for the key above
      if (hasKey(result, key)) {
        // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
        delete result[key];
      }
    });
    return result;
  }
}
