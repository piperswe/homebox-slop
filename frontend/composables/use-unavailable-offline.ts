import { onScopeDispose } from "vue";
import { toast } from "@/components/ui/sonner";
import { onVerifiedReachability, useConnectivity, type Reachability } from "./use-connectivity";

/** How long a load that failed again right after a good probe is left alone. Doubles with each failure. */
export const RETRY_PAUSE_MS = 2_000;
export const MAX_RETRY_PAUSE_MS = 64_000;

/**
 * For pages whose load failed. When that was because the server is out of reach,
 * the visitor stays put and the data is fetched again once it is back.
 *
 * @param loading Whether a load is under way, perhaps by hand. Only the server or the network
 * coming back is a reason to replace that; it may have been sent into the void.
 * @returns a check to call with each load result, also a successful one, which ends
 * the wait for the server; true if it handled the failure.
 */
export function useUnavailableOffline(refetch: () => unknown, loading: () => boolean = () => false) {
  const { $i18nGlobal } = useNuxtApp();
  const { retry: probe } = useConnectivity();
  let stop: (() => void) | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let disposed = false;
  let fetching = false;
  let pause = 0;
  let notBefore = 0;

  function disarm() {
    clearTimeout(timer);
    timer = undefined;
  }
  function noPause() {
    pause = 0;
    notBefore = 0;
  }
  function end() {
    stop?.();
    stop = null;
    disarm();
    noPause();
    fetching = false;
  }
  onScopeDispose(() => {
    disposed = true;
    end();
  });

  /** The probe for a failure may come too soon, and the next routine one is a minute away. */
  function arm() {
    timer ??= setTimeout(
      () => {
        timer = undefined;
        notBefore = 0;
        if (document.visibilityState !== "hidden") void probe();
      },
      Math.max(notBefore - Date.now(), RETRY_PAUSE_MS)
    );
  }

  // A proxy can refuse this data while the server itself is well. Each failure
  // starts a probe, so without a pause the two would chase each other.
  function reachable(how: Reachability) {
    // Also while a load is under way: should that fail, the next need not wait.
    if (how !== "checked") noPause();
    if (fetching || Date.now() < notBefore) return;
    if (how !== "back" && loading()) {
      // It may fail without a word to this function, so look again.
      arm();
      return;
    }
    // In the background nothing is fetched; the monitor looks again when the page is shown.
    if (document.visibilityState === "hidden") return;
    disarm();
    fetching = true;
    pause = Math.min(pause ? pause * 2 : RETRY_PAUSE_MS, MAX_RETRY_PAUSE_MS);
    notBefore = Date.now() + pause;
    void refetch();
  }

  return (result: { networkError?: boolean }) => {
    if (disposed) return false;
    if (!result.networkError) {
      // The server has answered, perhaps after a manual retry. Fetching once more when
      // a probe confirms that would replace what the visitor may be editing by now.
      end();
      return false;
    }
    // Said once, not with every attempt the page makes by itself.
    if (!fetching) toast.error($i18nGlobal.t("offline.not_cached"), { id: "offline-not-cached" });
    fetching = false;
    stop ??= onVerifiedReachability(reachable);
    arm();
    return true;
  };
}
