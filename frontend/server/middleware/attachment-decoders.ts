import { createError, defineEventHandler, getRequestURL } from "h3";

// The dev server serves existing public assets before Nitro's middleware.
export default defineEventHandler(event => {
  if (import.meta.dev && /(?:^|\/)attachment-decoders(?:\/|$)/.test(getRequestURL(event).pathname)) {
    throw createError({ statusCode: 404 });
  }
});
