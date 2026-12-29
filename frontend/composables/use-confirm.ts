import type { UseConfirmDialogRevealResult } from "@vueuse/core";

export type ConfirmOptions = {
  /** Names the action, for example "Delete location". It is also the button label unless `confirmLabel` is set. */
  title: string;
  message: string;
  /**
   * Use "destructive" when confirming deletes or discards data, or removes access,
   * and the same control cannot undo it.
   */
  tone: "default" | "destructive";
  confirmLabel?: string;
  cancelLabel?: string;
  href?: string;
  linkLabel?: string;
};

type AlertOptions = { title: string; message: string };

type DialogOptions = ConfirmOptions & { alert?: boolean };

const options = shallowRef<DialogOptions>({ title: "", message: "", tone: "default" });
let dialog: ReturnType<typeof useConfirmDialog<unknown, boolean, boolean>> | undefined;
let pending: Promise<unknown> = Promise.resolve();

/**
 * Asks through ModalConfirm, a "singleton" component mounted once at the root of
 * the page. Requests that arrive while a dialog is open wait for their turn.
 */
export function useConfirm() {
  const { isRevealed, reveal, confirm, cancel } = (dialog ??= useConfirmDialog<unknown, boolean, boolean>());

  function show(next: DialogOptions): Promise<UseConfirmDialogRevealResult<boolean, boolean>> {
    const result = pending.then(() => {
      // A new object each time, so that ModalConfirm notices a repeated request.
      options.value = { ...next };
      return reveal();
    });
    pending = result.catch(() => undefined);
    return result;
  }

  return {
    options: readonly(options),
    isRevealed,
    confirm,
    cancel,
    open: (request: ConfirmOptions) => show(request),
    /** Tells the user something that needs no decision: one OK button. */
    alert: async ({ title, message }: AlertOptions) => {
      await show({ title, message, tone: "default", alert: true });
    },
  };
}
