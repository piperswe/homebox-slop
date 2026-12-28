import { customRef } from "vue";
import { useLocalStorage } from "@vueuse/core";
import {
  defaultLookupSettings,
  sanitizeLookupSettings,
  type ProductLookupSettings,
} from "~/lib/product-lookup-settings";

const stored = useLocalStorage<Record<string, unknown>>("homebox/product-lookup", {});

/**
 * The signed-in user's lookup choices on this device. Kept out of the synced view
 * preferences on purpose: opting in on one device must not opt in the others.
 */
export function useProductLookupSettings() {
  const auth = useAuthContext();

  const storedSettings = () =>
    stored.value && typeof stored.value === "object" && !Array.isArray(stored.value) ? stored.value : {};

  return customRef<ProductLookupSettings>((track, trigger) => ({
    get() {
      track();
      const id = auth.user?.id;
      return id ? sanitizeLookupSettings(storedSettings()[id]) : defaultLookupSettings();
    },
    set(value) {
      const id = auth.user?.id;
      if (!id) return;
      stored.value = { ...storedSettings(), [id]: value };
      trigger();
    },
  }));
}
