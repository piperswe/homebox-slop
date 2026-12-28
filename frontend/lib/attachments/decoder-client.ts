import type { EmbeddedMetadata } from "../../decoders/parsers/metadata";
import { isLinuxPackage } from "./package-preview";
import { detectAttachmentSignature } from "./preview-formats";
import type { DecodedPreview, PreviewLimits } from "../../decoders/parsers/types";
import { isOrdinaryTiff, type PreviewFormat } from "./preview-formats";

type Names = { worker: string; wasm?: string };
type Manifest = Record<string, Names>;

export function attachmentPreviewLimits(
  compact: boolean
): PreviewLimits & { input: number; memory: number; timeout: number } {
  const mib = 1024 * 1024;
  return compact
    ? {
        input: 48 * mib,
        expansion: 48 * mib,
        memory: 256,
        pixels: 10_000_000,
        triangles: 500_000,
        timeout: 10_000,
      }
    : {
        input: 128 * mib,
        expansion: 128 * mib,
        memory: 512,
        pixels: 24_000_000,
        triangles: 2_000_000,
        timeout: 15_000,
      };
}

type Limits = ReturnType<typeof attachmentPreviewLimits>;
type RasterResult = DecodedPreview & { pages?: number };
type RawResult = {
  width: number;
  height: number;
  sourceWidth: number;
  sourceHeight: number;
  rgb: Uint8Array;
  decoder: string;
  capabilities: number;
};

const assetPattern = /^[\w-]+\.[a-f0-9]{20}\.(?:js|wasm)$/;

export class PreviewDecoderUnavailable extends Error {}

async function assetFetch(url: URL, signal: AbortSignal, mime: string) {
  const response = await fetch(url, {
    redirect: "error",
    signal,
    credentials: "same-origin",
  });
  if (!response.ok || response.headers.get("Content-Type")?.split(";")[0] !== mime) {
    await response.body?.cancel();
    throw new PreviewDecoderUnavailable();
  }
  return response;
}

export function attachmentDecoderClient(appBase: string, limits: Limits, signal: AbortSignal) {
  const root = new URL(`${appBase.replace(/\/?$/, "/")}attachment-decoders/`, window.location.origin);
  if (root.origin !== window.location.origin) throw new Error("Invalid preview decoder path");
  let manifest: Promise<Manifest> | undefined;
  const binaries = new Map<string, Promise<ArrayBuffer>>();

  async function invoke<Result>(key: string, format: PreviewFormat, input: Uint8Array, page?: number) {
    manifest ??= assetFetch(new URL("manifest.json", root), signal, "application/json").then(response =>
      response.json()
    );
    const { worker: script, wasm: module } = (await manifest)[key] ?? {};
    if (
      !script ||
      !assetPattern.test(script) ||
      !script.endsWith(".js") ||
      (module && (!assetPattern.test(module) || !module.endsWith(".wasm")))
    ) {
      throw new PreviewDecoderUnavailable();
    }
    let wasm: ArrayBuffer | undefined;
    if (module) {
      if (!binaries.has(module)) {
        binaries.set(
          module,
          assetFetch(new URL(module, root), signal, "application/wasm").then(response => response.arrayBuffer())
        );
      }
      wasm = (await binaries.get(module))?.slice(0);
    }
    const buffer = Uint8Array.from(input).buffer;
    const message = {
      input: buffer,
      wasm,
      format,
      limits,
      page,
      maxPixels: limits.pixels,
      memoryMiB: limits.memory,
    };
    const transfers = wasm ? [buffer, wasm] : [buffer];
    signal.throwIfAborted();
    const worker = new Worker(new URL(script, root), {
      name: "HomeBox attachment preview",
    });
    let cleanup = () => {};
    try {
      return await new Promise<Result>((resolve, reject) => {
        const abort = () => reject(signal.reason);
        const timer = setTimeout(() => reject(new Error("Attachment preview timed out")), limits.timeout);
        cleanup = () => {
          clearTimeout(timer);
          signal.removeEventListener("abort", abort);
        };
        signal.addEventListener("abort", abort, { once: true });
        worker.onmessage = ({ data }) => {
          if (typeof data?.error === "string") reject(new Error(data.error));
          else resolve(data);
        };
        worker.onerror = () => reject(new PreviewDecoderUnavailable());
        worker.onmessageerror = () => reject(new Error("Attachment preview result was invalid"));
        worker.postMessage(message, transfers);
      });
    } finally {
      cleanup();
      worker.terminate();
    }
  }

  async function parse(format: PreviewFormat, input: Uint8Array, depth = 0): Promise<RasterResult> {
    if (depth > 2) throw new Error("Inconsistent attachment format");
    const signature = detectAttachmentSignature(input.subarray(0, 65536), input.subarray(-512));
    let key: string = format;
    if (["doc", "ppt"].includes(format)) key = "office-legacy";
    else if (["docx", "odt", "pptx", "odp"].includes(format)) key = "office";
    else if (
      ![
        "obj",
        "stl",
        "glb",
        "3mf",
        "sheet",
        "zip",
        "epub",
        "eml",
        "msg",
        "markdown",
        "yaml",
        "toml",
        "ics",
        "dxf",
      ].includes(format)
    ) {
      key =
        signature === "cfb" && format !== "text"
          ? "compound"
          : signature === "zip-container" && format !== "text"
            ? "zip"
            : "core";
    }
    const result = await invoke<RasterResult | { redirect: PreviewFormat }>(key, format, input);
    return "redirect" in result ? parse(result.redirect, input, depth + 1) : result;
  }

  async function decode(format: PreviewFormat, input: Uint8Array, page?: number): Promise<RasterResult> {
    if (format === "raw" || format === "tiff" || format === "binary") {
      if (format !== "tiff" || ((page === 0 || page === undefined) && !isOrdinaryTiff(input))) {
        try {
          const result = await invoke<RawResult>(`raw-${limits.memory}`, "raw", input);
          const { width, height, rgb } = result;
          if (width * height > limits.pixels || rgb.length !== width * height * 3)
            throw new Error("Invalid RAW preview");
          const rgba = new Uint8ClampedArray(width * height * 4);
          for (let pixel = 0; pixel < rgba.length / 4; pixel++) {
            rgba[pixel * 4] = rgb[pixel * 3]!;
            rgba[pixel * 4 + 1] = rgb[pixel * 3 + 1]!;
            rgba[pixel * 4 + 2] = rgb[pixel * 3 + 2]!;
            rgba[pixel * 4 + 3] = 255;
          }
          return {
            format: "raw",
            image: { width, height, rgba },
            sections: [
              {
                title: "LibRaw",
                rows: [
                  ["Source dimensions", `${result.sourceWidth} × ${result.sourceHeight}`],
                  ["Decoder", result.decoder],
                ],
              },
            ],
          };
        } catch (error) {
          if (format !== "tiff" || signal.aborted) throw error;
        }
      }
    }
    if (format === "tiff" || format === "heif" || format === "avif" || format === "jxl")
      return await invoke(format, format, input, page);
    if (format === "dwg") return await invoke(`dwg-${limits.memory}`, format, input);
    if (format === "dxf") {
      try {
        if (input.subarray(0, 22).includes(0)) return await invoke(`dwg-${limits.memory}`, format, input);
        return await parse(format, input);
      } catch (error) {
        if (signal.aborted || input.subarray(0, 22).includes(0)) throw error;
        return await invoke(`dwg-${limits.memory}`, format, input);
      }
    }
    if (isLinuxPackage(format)) return await invoke(format, format, input);
    if (format === "step" || format === "iges") return await invoke(`occt-${limits.memory}`, format, input);
    return await parse(format, input);
  }

  function metadata(kind: "photo" | "audio", input: Uint8Array) {
    return invoke<EmbeddedMetadata | undefined>(`${kind}-metadata`, kind === "photo" ? "image" : "audio", input);
  }

  return { decode, metadata };
}
