import { ref } from "vue";
import type { LabelTemplateSummary } from "./api/types/data-contracts";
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

export function labelCopyCount(quantity: number): number {
  return Math.max(1, Math.min(100, Number.isFinite(quantity) ? Math.trunc(quantity) : 1));
}

export function labelSkipCount(quantity: number, capacity: number): number {
  return Math.max(0, Math.min(Math.max(capacity - 1, 0), Number.isFinite(quantity) ? Math.trunc(quantity) : 0));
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
 */
export async function printLabelInBrowser(load: () => Promise<Blob>): Promise<boolean> {
  const popup = window.open("", "_blank");
  if (!popup) return false;
  let cleanup: (() => void) | undefined;
  try {
    const blob = await load();
    if (popup.closed) return false;
    const url = URL.createObjectURL(blob);
    let cleaned = false;
    cleanup = () => {
      if (cleaned) return;
      cleaned = true;
      clearInterval(closePoll);
      clearTimeout(expiry);
      URL.revokeObjectURL(url);
    };
    const closePoll = setInterval(() => {
      if (popup.closed) cleanup?.();
    }, 500);
    // A loaded print view no longer needs our transient blob URL. Bound its
    // lifetime even if the browser's PDF viewer doesn't emit afterprint.
    const expiry = setTimeout(cleanup, 10 * 60 * 1000);
    popup.onload = () => {
      // Ignore a late load event for the initial blank page.
      try {
        if (popup.location.href === "about:blank") return;
      } catch {
        // PDF viewers can use an internal origin.
      }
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
    cleanup?.();
    if (!popup.closed) popup.close();
    throw error;
  }
}
