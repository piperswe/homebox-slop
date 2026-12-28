function isPromiseLike(value: unknown): value is PromiseLike<unknown> {
  return (
    ((typeof value === "object" && value !== null) || typeof value === "function") &&
    "then" in value &&
    typeof value.then === "function"
  );
}

/** Runs the completion callback after the wrapped operation succeeds. */
export function useDefer<TArgs extends unknown[], TResult>(
  onComplete: (...args: TArgs) => void | PromiseLike<void>,
  func: (...args: TArgs) => TResult
): (...args: TArgs) => TResult {
  return (...args: TArgs) => {
    const result = func(...args);
    const complete = () => {
      try {
        void Promise.resolve(onComplete(...args)).catch(error => console.error(error));
      } catch (error) {
        console.error(error);
      }
    };
    if (isPromiseLike(result)) {
      void Promise.resolve(result).then(complete, () => {});
    } else {
      complete();
    }
    return result;
  };
}
