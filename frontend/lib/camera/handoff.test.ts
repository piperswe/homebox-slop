import { expect, it, vi } from "vitest";
import { createCameraHandoff } from "./handoff";

it("waits for both acquisitions and navigation before resuming Quick Add", async () => {
  const handoff = createCameraHandoff();
  const photography = Promise.withResolvers<void>();
  const scanner = Promise.withResolvers<void>();
  const route = Promise.withResolvers<void>();
  const resume = vi.fn();
  const pause = vi.fn(() => photography.promise);
  const unregister = handoff.register({ pause, resume });
  expect(resume).toHaveBeenCalledOnce();
  const grant = vi.fn();
  const entering = handoff.enter().then(grant);
  await Promise.resolve();
  expect(pause).toHaveBeenCalledOnce();
  expect(grant).not.toHaveBeenCalled();
  photography.resolve();
  await entering;
  expect(grant).toHaveBeenCalledOnce();

  const cleanup = handoff.leave(scanner.promise, route.promise);
  const nextCapture = vi.fn();
  void unregister();
  handoff.register({ pause: () => {}, resume: nextCapture });
  expect(nextCapture).not.toHaveBeenCalled();
  scanner.resolve();
  await cleanup;
  expect(nextCapture).not.toHaveBeenCalled();
  route.resolve();
  await vi.waitFor(() => expect(nextCapture).toHaveBeenCalledOnce());
});

it("ignores a previous close when Scanner reopens before the release completes", async () => {
  const handoff = createCameraHandoff();
  const acquire = Promise.withResolvers<void>();
  const resume = vi.fn();
  handoff.register({ pause: () => {}, resume });
  await handoff.enter();
  void handoff.leave(acquire.promise);
  const openedAgain = handoff.enter();
  acquire.resolve();
  await openedAgain;
  expect(handoff.scanning.value).toBe(true);
  expect(resume).toHaveBeenCalledOnce();
  await handoff.leave(undefined);
  await vi.waitFor(() => expect(resume).toHaveBeenCalledTimes(2));
});

it("waits for the camera of the page before, whichever page changes hands first", async () => {
  for (const order of ["unregister first", "register first"]) {
    const handoff = createCameraHandoff();
    const acquisition = Promise.withResolvers<void>();
    const unregister = handoff.register({ pause: () => acquisition.promise, resume: () => {} });
    const resume = vi.fn();
    const next = { pause: () => {}, resume };
    if (order === "unregister first") void unregister();
    handoff.register(next);
    if (order === "register first") void unregister();
    await new Promise(resolve => setTimeout(resolve));
    expect(resume, order).not.toHaveBeenCalled();
    acquisition.resolve();
    await vi.waitFor(() => expect(resume, order).toHaveBeenCalledOnce());
  }
});

it("gives a waiting page nothing once it has left or Scanner has opened", async () => {
  const handoff = createCameraHandoff();
  const acquisition = Promise.withResolvers<void>();
  void handoff.register({ pause: () => acquisition.promise, resume: () => {} })();
  const left = vi.fn();
  void handoff.register({ pause: () => {}, resume: left })();
  const resume = vi.fn();
  handoff.register({ pause: () => {}, resume });
  const entered = handoff.enter();
  acquisition.resolve();
  await entered;
  await new Promise(resolve => setTimeout(resolve));
  expect(left).not.toHaveBeenCalled();
  expect(resume).not.toHaveBeenCalled();
  await handoff.leave(undefined);
  await vi.waitFor(() => expect(resume).toHaveBeenCalledOnce());
});
