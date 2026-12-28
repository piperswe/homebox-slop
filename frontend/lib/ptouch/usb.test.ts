import { afterEach, describe, expect, it, vi } from "vitest";

import { chooseDevice, openLink, type UsbDeviceLike } from "./usb";

const data = (...b: number[]) => ({ status: "ok", data: new DataView(new Uint8Array(b).buffer) });
const never = () => new Promise<never>(() => {});

function fakeDevice(over: Partial<UsbDeviceLike> = {}) {
  const endpoint = (endpointNumber: number, direction: "in" | "out") => ({
    endpointNumber,
    direction,
    type: "bulk",
  });
  return {
    vendorId: 0x04f9,
    productId: 0x20e1,
    configuration: {
      interfaces: [{ interfaceNumber: 0, alternate: { endpoints: [endpoint(1, "in"), endpoint(2, "out")] } }],
    },
    open: vi.fn(async () => {}),
    close: vi.fn(async () => {}),
    selectConfiguration: vi.fn(async () => {}),
    claimInterface: vi.fn(async () => {}),
    releaseInterface: vi.fn(async () => {}),
    transferOut: vi.fn(async (_endpoint, data) => ({ status: "ok", bytesWritten: data.byteLength })),
    transferIn: vi.fn(async () => data(7)),
    ...over,
  } satisfies UsbDeviceLike;
}

function stubUsb(known: UsbDeviceLike[], picked: UsbDeviceLike) {
  const usb = { getDevices: vi.fn(async () => known), requestDevice: vi.fn(async () => picked) };
  vi.stubGlobal("navigator", { usb });
  return usb;
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("chooseDevice", () => {
  it("reuses the permitted printer without asking", async () => {
    const printer = fakeDevice();
    const usb = stubUsb([{ ...fakeDevice(), productId: 1 }, printer], fakeDevice());
    await expect(chooseDevice()).resolves.toBe(printer);
    expect(usb.requestDevice).not.toHaveBeenCalled();
  });

  it("asks for a PT-D610BT when none is permitted", async () => {
    const printer = fakeDevice();
    const usb = stubUsb([], printer);
    await expect(chooseDevice()).resolves.toBe(printer);
    expect(usb.requestDevice).toHaveBeenCalledWith({ filters: [{ vendorId: 0x04f9, productId: 0x20e1 }] });
  });
});

describe("openLink", () => {
  it("claims the printer interface and uses its bulk endpoints", async () => {
    const device = fakeDevice();
    const link = await openLink(device);
    await link.write(new Uint8Array([1, 2]));
    await expect(link.read(1000)).resolves.toEqual(new Uint8Array([7]));
    expect(device.claimInterface).toHaveBeenCalledWith(0);
    expect(device.transferOut).toHaveBeenCalledWith(2, new Uint8Array([1, 2]));
    expect(device.transferIn).toHaveBeenCalledWith(1, 64);
  });

  it("closes the device if the interface is taken", async () => {
    const device = fakeDevice({
      claimInterface: vi.fn(async () => {
        throw new Error("busy");
      }),
    });
    await expect(openLink(device)).rejects.toThrow("busy");
    expect(device.close).toHaveBeenCalled();
  });

  it("asks again after an empty transfer", async () => {
    const transferIn = vi.fn(async () => data(9));
    transferIn.mockResolvedValueOnce(data());
    const link = await openLink(fakeDevice({ transferIn }));
    await expect(link.read(1000)).resolves.toEqual(new Uint8Array([9]));
    expect(transferIn).toHaveBeenCalledTimes(2);
  });

  it("gives up on a silent printer and keeps the pending transfer", async () => {
    vi.useFakeTimers();
    const transferIn = vi.fn(never);
    const link = await openLink(fakeDevice({ transferIn }));
    for (let i = 0; i < 2; i++) {
      const read = link.read(500);
      await vi.advanceTimersByTimeAsync(500);
      await expect(read).resolves.toBeNull();
    }
    expect(transferIn).toHaveBeenCalledTimes(1);
  });

  it("times out when only empty transfers arrive", async () => {
    vi.useFakeTimers();
    const link = await openLink(fakeDevice({ transferIn: vi.fn(async () => data()) }));
    const read = link.read(500);
    await vi.advanceTimersByTimeAsync(600);
    await expect(read).resolves.toBeNull();
  });

  it("rejects a stalled write", async () => {
    const link = await openLink(fakeDevice({ transferOut: vi.fn(async () => ({ status: "stall", bytesWritten: 0 })) }));
    await expect(link.write(new Uint8Array([1]))).rejects.toThrow("stall");
  });
});

it("retries a new input transfer after a read failure", async () => {
  const transferIn = vi.fn().mockRejectedValueOnce(new Error("read failed")).mockResolvedValueOnce(data(9));
  const link = await openLink(fakeDevice({ transferIn }));
  await expect(link.read(100)).rejects.toThrow("read failed");
  await expect(link.read(100)).resolves.toEqual(Uint8Array.of(9));
  expect(transferIn).toHaveBeenCalledTimes(2);
});

it("does not start another input transfer beyond the deadline", async () => {
  vi.useFakeTimers();
  const transferIn = vi.fn().mockResolvedValueOnce(data()).mockResolvedValueOnce(data(9));
  const link = await openLink(fakeDevice({ transferIn }));
  const result = link.read(5);
  await vi.advanceTimersByTimeAsync(5);
  await expect(result).resolves.toBeNull();
  expect(transferIn).toHaveBeenCalledTimes(1);
});

it("keeps a reply that wins the race at the deadline", async () => {
  vi.useFakeTimers();
  const response = Promise.withResolvers<ReturnType<typeof data>>();
  const link = await openLink(
    fakeDevice({ transferIn: () => response.promise }),
  );
  const result = link.read(5);
  vi.setSystemTime(Date.now() + 5);
  response.resolve(data(9));
  await expect(result).resolves.toEqual(Uint8Array.of(9));
});

it("rejects a short USB write even with successful transfer status", async () => {
  const link = await openLink(fakeDevice({ transferOut: vi.fn(async () => ({ status: "ok", bytesWritten: 1 })) }));
  await expect(link.write(Uint8Array.of(1, 2))).rejects.toThrow("Incomplete write");
});

it("bounds shutdown when the device never closes", async () => {
  vi.useFakeTimers();
  const link = await openLink(fakeDevice({ close: never }));
  const closing = link.close();
  await vi.advanceTimersByTimeAsync(1000);
  await expect(closing).resolves.toBeUndefined();
});
