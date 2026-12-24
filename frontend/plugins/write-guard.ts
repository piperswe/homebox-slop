import { watch } from "vue";
import { toast } from "@/components/ui/sonner";
import { useConnectivity } from "~~/composables/use-connectivity";

const cleanups = new WeakMap<HTMLElement, () => void>();
const BLOCKED_EVENTS = ["pointerdown", "mousedown", "click", "keydown"] as const;

/**
 * `v-write-guard` marks a control that changes data. While HomeBox is read-only it
 * is announced as disabled and does nothing but say why. It stays focusable, so
 * the reason can be reached, which a natively disabled control would not allow.
 */
export default defineNuxtPlugin(nuxtApp => {
  const t = (key: string) => (nuxtApp.$i18nGlobal as { t: (k: string) => string }).t(key);

  nuxtApp.vueApp.directive<HTMLElement>("write-guard", {
    mounted(el) {
      const { readOnly } = useConnectivity();

      const block = (event: Event) => {
        if (!readOnly.value) return;
        if (event instanceof KeyboardEvent && !["Enter", " "].includes(event.key)) return;
        event.preventDefault();
        // Capture listeners run first, so this also keeps the component's own from running.
        event.stopImmediatePropagation();
        if (event.type === "click") {
          toast.error(t("offline.write_blocked"), { id: "offline-read-only" });
        }
      };
      BLOCKED_EVENTS.forEach(type => el.addEventListener(type, block, true));

      let marked = false;
      const stop = watch(
        readOnly,
        value => {
          if (value) {
            marked = true;
            el.setAttribute("aria-disabled", "true");
            el.setAttribute("aria-describedby", "offline-banner-text");
            el.setAttribute("data-read-only", "");
            el.setAttribute("title", t("offline.control_hint"));
          } else if (marked) {
            marked = false;
            ["aria-disabled", "aria-describedby", "data-read-only", "title"].forEach(a => el.removeAttribute(a));
          }
        },
        { immediate: true }
      );

      cleanups.set(el, () => {
        stop();
        BLOCKED_EVENTS.forEach(type => el.removeEventListener(type, block, true));
      });
    },
    unmounted(el) {
      cleanups.get(el)?.();
    },
  });
});
