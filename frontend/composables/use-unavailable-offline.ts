import { onScopeDispose } from "vue";
import { toast } from "@/components/ui/sonner";
import { onVerifiedReachability } from "./use-connectivity";

/**
 * For pages whose load failed. When that was because the server is out of reach,
 * the visitor stays put and the data is fetched again once it is back.
 *
 * @returns a check to call with each load result, also a successful one, which ends
 * the wait for the server; true if it handled the failure.
 */
export function useUnavailableOffline(refetch: () => unknown) {
  const { $i18nGlobal } = useNuxtApp();
  let stop: (() => void) | null = null;
  let disposed = false;
  onScopeDispose(() => {
    disposed = true;
    stop?.();
  });

  return (result: { networkError?: boolean }) => {
    if (disposed) return false;
    if (!result.networkError) {
      // The server has answered, perhaps after a manual retry. Fetching once more when
      // a probe confirms that would replace what the visitor may be editing by now.
      stop?.();
      stop = null;
      return false;
    }
    toast.error($i18nGlobal.t("offline.not_cached"), { id: "offline-not-cached" });
    stop ??= onVerifiedReachability(() => {
      stop?.();
      stop = null;
      void refetch();
    });
    return true;
  };
}
