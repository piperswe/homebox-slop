import { ref, type Ref } from "vue";

type TreeState = Record<string, boolean>;

const store = new Map<string, Ref<TreeState>>();

export function useTreeState(key: string): Ref<TreeState> {
  let state = store.get(key);
  if (!state) {
    state = ref({});
    store.set(key, state);
  }
  return state;
}
