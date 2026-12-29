import { expect, test } from "vitest";
import { manualRefreshActive, networkOnly } from "./use-connectivity";

test("only what a request starts with is kept from the copies, however long it takes", async () => {
  const answer = Promise.withResolvers<string>();
  let atStart = false;
  const running = networkOnly(() => {
    atStart = manualRefreshActive();
    return answer.promise;
  });
  expect(atStart).toBe(true);
  expect(manualRefreshActive()).toBe(false);
  answer.resolve("record");
  expect(await running).toBe("record");

  expect(() =>
    networkOnly(() => {
      throw new Error("not sent");
    })
  ).toThrow("not sent");
  expect(manualRefreshActive()).toBe(false);
});
