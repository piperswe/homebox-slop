/* eslint-disable @typescript-eslint/no-explicit-any */
import type { UseConfirmDialogReturn, UseConfirmDialogRevealResult } from "@vueuse/core";
import type { Ref } from "vue";

type ConfirmationMessage =
  string | { message: string; href?: string; confirmLabel?: string; cancelLabel?: string; linkLabel?: string };

type Store = UseConfirmDialogReturn<any, boolean, boolean> & {
  text: Ref<string>;
  href: Ref<string>;
  confirmLabel: Ref<string>;
  cancelLabel: Ref<string>;
  linkLabel: Ref<string>;
  setup: boolean;
  open: (text: ConfirmationMessage) => Promise<UseConfirmDialogRevealResult<boolean, boolean>>;
};

let pending: Promise<unknown> = Promise.resolve();

const store: Partial<Store> = {
  text: ref("Are you sure you want to delete this item? "),
  href: ref(""),
  confirmLabel: ref(""),
  cancelLabel: ref(""),
  linkLabel: ref(""),
  setup: false,
};

/**
 * This function is used to wrap the ModalConfirmation which is a "Singleton" component
 * that is used to confirm actions. It's mounded once on the root of the page and reused
 * for every confirmation action that is required.
 *
 * This is in an experimental phase of development and may have unknown or unexpected side effects.
 */
export function useConfirm(): Store {
  if (!store.setup) {
    store.setup = true;

    const { isRevealed, reveal, confirm, cancel, onReveal, onConfirm, onCancel } = useConfirmDialog<
      any,
      boolean,
      boolean
    >();
    store.isRevealed = isRevealed;
    store.reveal = reveal;
    store.confirm = confirm;
    store.cancel = cancel;
    store.onReveal = onReveal;
    store.onConfirm = onConfirm;
    store.onCancel = onCancel;
  }

  async function openDialog(msg: ConfirmationMessage): Promise<UseConfirmDialogRevealResult<boolean, boolean>> {
    if (!store.reveal) {
      throw new Error("reveal is not defined");
    }
    if (!store.text) {
      throw new Error("text is not defined");
    }
    if (store.href === undefined) {
      throw new Error("href is not defined");
    }

    store.href.value = "";
    if (store.confirmLabel) store.confirmLabel.value = typeof msg === "string" ? "" : (msg.confirmLabel ?? "");
    if (store.cancelLabel) store.cancelLabel.value = typeof msg === "string" ? "" : (msg.cancelLabel ?? "");
    if (store.linkLabel) store.linkLabel.value = typeof msg === "string" ? "" : (msg.linkLabel ?? "");
    if (typeof msg === "string") {
      store.text.value = msg;
    } else {
      store.text.value = msg.message;
      store.href.value = msg.href ?? "";
    }
    return await store.reveal();
  }

  return {
    ...(store as Store),
    open(message) {
      const result = pending.then(() => openDialog(message));
      pending = result.catch(() => undefined);
      return result;
    },
  };
}
