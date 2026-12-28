export interface EmbeddedMetadata {
  title?: string;
  description?: string;
  product?: string;
  author?: string;
  publisher?: string;
  company?: string;
  version?: string;
  fileVersion?: string;
  originalFilename?: string;
  identifier?: string;
  language?: string;
  subject?: string;
  keywords?: string;
  created?: string;
  modified?: string;
  revision?: string;
  architecture?: string;
  license?: string;
  homepage?: string;
  operatingSystem?: string;
  camera?: string;
  lens?: string;
  captured?: string;
  exposure?: string;
  aperture?: string;
  iso?: string;
  artist?: string;
  album?: string;
  track?: string;
  year?: string;
  genre?: string;
}

export function embeddedMetadata(
  values: Partial<Record<keyof EmbeddedMetadata, unknown>>
): EmbeddedMetadata | undefined {
  const entries = Object.entries(values).flatMap(([key, value]) => {
    const raw = typeof value === "number" && Number.isFinite(value) ? String(value) : value;
    if (typeof raw !== "string") return [];
    // Strip control characters and explicit bidi overrides in untrusted labels.
    const text = raw
      .slice(0, 4096)
      // eslint-disable-next-line no-control-regex -- filter untrusted display values
      .replace(/[\u0000-\u0008\u000B-\u001F\u007F\u202A-\u202E\u2066-\u2069]/g, " ")
      .trim();
    return text ? [[key, text]] : [];
  });
  return entries.length ? Object.fromEntries(entries) : undefined;
}

export function optionalMetadata(read: () => EmbeddedMetadata | undefined) {
  try {
    return read();
  } catch {
    return undefined;
  }
}
