import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";

import { createSerialQueue } from "~~/lib/serial-queue";

export function useSerialEntitySave(queue = createSerialQueue()) {
  const { t } = useI18n();
  const { readOnly } = useConnectivity();
  // Saves replace the whole entry and are not transactional, so never two at once.
  function serially<T>(save: () => Promise<T>): Promise<T | undefined> {
    // Refused here, not when its turn comes: by then the server may be back, and
    // a change made offline must never be sent later.
    if (readOnly.value) {
      toast.error(t("offline.write_blocked"), { id: "offline-read-only" });
      return Promise.resolve(undefined);
    }
    return queue.run(save);
  }

  return serially;
}
