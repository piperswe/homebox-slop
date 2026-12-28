import { defineAsyncComponent, type Component } from "vue";
import PreviewLoadError from "~/components/Item/PreviewLoadError.vue";

export function definePreviewViewer<T extends Component>(load: () => Promise<{ default: T }>) {
  return defineAsyncComponent<T>(() =>
    load()
      .then(module => module.default)
      .catch(() => PreviewLoadError as T)
  );
}
