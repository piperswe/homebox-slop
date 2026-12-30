import { ref } from "vue";
import { readAutoLength } from "../components/LabelTemplate/auto-length";
import type { LabelTemplateOut, LabelTemplateSummary } from "./api/types/data-contracts";
import type { PresetInfo } from "../composables/use-label-templates";

/** The server prefers a template's custom layout over the preset. */
export function labelSheetInfo(
  template: Pick<LabelTemplateSummary, "sheetLayout"> | null,
  preset: Pick<PresetInfo, "kind" | "perSheet"> | null
) {
  const custom = template?.sheetLayout;
  if (custom) {
    return { isSheet: true, perSheet: custom.columns * custom.rows };
  }
  return { isSheet: preset?.kind === "sheet", perSheet: preset?.kind === "sheet" ? (preset.perSheet ?? 0) : 0 };
}

/**
 * How many labels the server packs on a page when the template has no sheet, neither its own nor that of a preset.
 * The same sum as RenderToPDF in pdf_renderer.go, with the options of pdfOptionsFor.
 */
export function packedPageCapacity(
  template: { width: number; height: number; offsetX: number; offsetY: number },
  page: "Letter" | "A4"
): number {
  const [pageWidth, pageHeight] = page === "A4" ? [210, 297] : [215.9, 279.4];
  const MARGIN = 10;
  const GAP = 5;
  const fit = (space: number, offset: number, label: number) =>
    Math.max(1, Math.trunc((space - (MARGIN + offset) - MARGIN + GAP) / (label + GAP)));
  return fit(pageWidth, template.offsetX, template.width) * fit(pageHeight, template.offsetY, template.height);
}

/** What decides where a label lands on the page. */
export function labelLayout(
  template: (Partial<LabelTemplateOut> & Pick<LabelTemplateSummary, "width" | "height" | "preset">) | null | undefined
): string {
  if (!template) return "";
  const { width, height, preset, sheetLayout, offsetX, offsetY, canvasData } = template;
  const layout = sheetLayout ? Object.entries(sheetLayout).sort(([a], [b]) => a.localeCompare(b)) : null;
  return JSON.stringify([width, height, preset, layout, offsetX, offsetY, readAutoLength(canvasData)]);
}

export function labelCopyCount(quantity: number): number {
  return Math.max(1, Math.min(100, Number.isFinite(quantity) ? Math.trunc(quantity) : 1));
}

export function labelSkipCount(quantity: number, capacity: number): number {
  return Math.max(0, Math.min(Math.max(capacity - 1, 0), Number.isFinite(quantity) ? Math.trunc(quantity) : 0));
}

/**
 * Writes the number that counts into the field where another one was typed. A number that is limited to what is
 * stored already changes nothing, so the field does not hear of it by itself.
 */
export function showCount(event: Event, count: number) {
  const input = event.target as HTMLInputElement;
  if (input.value === String(count)) return;
  input.value = String(count);
  input.dispatchEvent(new Event("input"));
}

/** A generation is invalidated as soon as input changes, not only after a debounce. */
export function latestLabelRequest() {
  let sequence = 0;
  return {
    start: () => ++sequence,
    invalidate: () => ++sequence,
    isCurrent: (token: number) => token === sequence,
  };
}

/** Only the latest request may replace the preview or its loading/error status. */
export function createLabelPreview() {
  const latest = latestLabelRequest();
  const url = ref<string | null>(null);
  const loading = ref(false);
  const error = ref(false);
  let ownedUrl: string | null = null;

  function clear() {
    latest.invalidate();
    if (ownedUrl) URL.revokeObjectURL(ownedUrl);
    ownedUrl = null;
    url.value = null;
    loading.value = false;
    error.value = false;
  }

  async function update(load: () => Promise<Blob>, fallback?: () => string) {
    clear();
    const token = latest.start();
    loading.value = true;
    try {
      const blob = await load();
      if (!latest.isCurrent(token)) return;
      ownedUrl = URL.createObjectURL(blob);
      url.value = ownedUrl;
    } catch {
      if (!latest.isCurrent(token)) return;
      if (fallback) url.value = fallback();
      else error.value = true;
    } finally {
      if (latest.isCurrent(token)) loading.value = false;
    }
  }

  return { url, loading, error, clear, update };
}

/**
 * Open a blank window in the initiating click before rendering asynchronously.
 * Blocked or user-closed windows are not successful print attempts.
 *
 * An aborted signal closes a window that does not show its labels yet, and nothing is printed.
 */
export async function printLabelInBrowser(load: () => Promise<Blob>, signal?: AbortSignal): Promise<boolean> {
  const popup = window.open("", "_blank");
  if (!popup) return false;
  let cleanup: (() => void) | undefined;
  const abandon = () => {
    cleanup?.();
    if (!popup.closed) popup.close();
  };
  const keep = () => signal?.removeEventListener("abort", abandon);
  signal?.addEventListener("abort", abandon);
  try {
    const blob = await load();
    signal?.throwIfAborted();
    if (popup.closed) return false;
    const url = URL.createObjectURL(blob);
    let cleaned = false;
    cleanup = () => {
      if (cleaned) return;
      cleaned = true;
      clearInterval(closePoll);
      clearTimeout(expiry);
      clearTimeout(shown);
      keep();
      URL.revokeObjectURL(url);
    };
    const closePoll = setInterval(() => {
      if (popup.closed) cleanup?.();
    }, 500);
    // A loaded print view no longer needs our transient blob URL. Bound its
    // lifetime even if the browser's PDF viewer doesn't emit afterprint.
    const expiry = setTimeout(cleanup, 10 * 60 * 1000);
    // Some viewers never say that they have loaded. What is on screen by then stays there.
    const shown = setTimeout(keep, 10 * 1000);
    popup.onload = () => {
      if (signal?.aborted) return;
      // Ignore a late load event for the initial blank page.
      try {
        if (popup.location.href === "about:blank") return;
      } catch {
        // PDF viewers can use an internal origin.
      }
      keep();
      try {
        popup.addEventListener("afterprint", () => cleanup?.(), { once: true });
        popup.print();
      } catch {
        // The open document still has the browser's manual print controls.
      }
    };
    popup.location.replace(url);
    return true;
  } catch (error) {
    keep();
    abandon();
    throw error;
  }
}
