/** The byte pipe to the printer, over the WebUSB API. */
export interface Link {
  write(data: Uint8Array): Promise<void>;
  /** Resolves to null if nothing arrives in time. Rejects if the device drops. */
  read(timeoutMs: number): Promise<Uint8Array | null>;
  close(): Promise<void>;
}

// The parts of WebUSB used here; TypeScript's DOM library does not declare it.
export interface UsbDeviceLike {
  vendorId: number;
  productId: number;
  configuration?: {
    interfaces: Array<{
      interfaceNumber: number;
      alternate: { endpoints: Array<{ endpointNumber: number; direction: string; type: string }> };
    }>;
  } | null;
  open(): Promise<void>;
  close(): Promise<void>;
  selectConfiguration(value: number): Promise<void>;
  claimInterface(interfaceNumber: number): Promise<void>;
  releaseInterface(interfaceNumber: number): Promise<void>;
  transferIn(endpoint: number, length: number): Promise<{ status?: string; data?: DataView }>;
  transferOut(endpoint: number, data: Uint8Array): Promise<{ status?: string; bytesWritten: number }>;
}

interface UsbLike {
  getDevices(): Promise<UsbDeviceLike[]>;
  requestDevice(options: { filters: Array<{ vendorId: number; productId: number }> }): Promise<UsbDeviceLike>;
}

const PT_D610BT = { vendorId: 0x04f9, productId: 0x20e1 };
const PACKET_SIZE = 64;
const EMPTY_READ_DELAY_MS = 10;
const WRITE_TIMEOUT_MS = 30_000;
const CLOSE_TIMEOUT_MS = 1000;

function usbApi(): UsbLike | undefined {
  return (globalThis.navigator as (Navigator & { usb?: UsbLike }) | undefined)?.usb;
}

export const usbSupported = () => !!usbApi();

/**
 * The printer to print to: one already permitted, else whichever the user
 * picks. Call from a click handler; the browser only shows its device chooser
 * in response to one.
 */
export async function chooseDevice(): Promise<UsbDeviceLike> {
  const usb = usbApi()!;
  const permitted = (await usb.getDevices()).find(
    d => d.vendorId === PT_D610BT.vendorId && d.productId === PT_D610BT.productId
  );
  return permitted ?? usb.requestDevice({ filters: [PT_D610BT] });
}

async function within<T>(promise: Promise<T>, ms: number): Promise<T | null> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<null>(resolve => {
    timer = setTimeout(() => resolve(null), ms);
  });
  try {
    return await Promise.race([promise, late]);
  } finally {
    clearTimeout(timer);
  }
}

async function claim(device: UsbDeviceLike) {
  if (!device.configuration) await device.selectConfiguration(1);
  for (const { interfaceNumber, alternate } of device.configuration?.interfaces ?? []) {
    const bulk = (direction: string) => alternate.endpoints.find(e => e.type === "bulk" && e.direction === direction);
    const input = bulk("in");
    const output = bulk("out");
    if (input && output) {
      await device.claimInterface(interfaceNumber);
      return { interfaceNumber, input: input.endpointNumber, output: output.endpointNumber };
    }
  }
  throw new Error("The device has no printer interface");
}

export async function openLink(device: UsbDeviceLike): Promise<Link> {
  await device.open();
  let claimed: Awaited<ReturnType<typeof claim>>;
  try {
    claimed = await claim(device);
  } catch (error) {
    await within(
      device.close().catch(() => {}),
      CLOSE_TIMEOUT_MS
    );
    throw error;
  }
  const { interfaceNumber, input, output } = claimed;
  // A transfer cannot be cancelled, so one that timed out is picked up by the
  // next read.
  let pending: ReturnType<UsbDeviceLike["transferIn"]> | undefined;

  return {
    async write(data) {
      const result = await within(device.transferOut(output, data), WRITE_TIMEOUT_MS);
      if (!result) throw new Error("Writing to the printer timed out");
      if (result.status !== "ok") throw new Error(`Writing to the printer failed: ${result.status}`);
      if (result.bytesWritten !== data.byteLength) throw new Error("Incomplete write to the printer");
    },
    async read(timeoutMs) {
      const deadline = Date.now() + timeoutMs;
      for (;;) {
        const remaining = deadline - Date.now();
        if (remaining <= 0) return null;
        const transfer = (pending ??= device.transferIn(input, PACKET_SIZE));
        let result: Awaited<typeof transfer> | null;
        try {
          result = await within(transfer, remaining);
        } catch (error) {
          if (pending === transfer) pending = undefined;
          throw error;
        }
        if (!result) {
          // A timed-out transfer cannot be cancelled. Reuse it on the next
          // read unless it rejects with nobody waiting for it.
          void transfer.catch(() => {
            if (pending === transfer) pending = undefined;
          });
          return null;
        }
        if (pending === transfer) pending = undefined;
        if (Date.now() >= deadline) return null;
        if (result.status !== "ok") throw new Error(`Reading from the printer failed: ${result.status}`);
        const { data } = result;
        if (data?.byteLength) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
        // The printer answers with nothing until it has something to say.
        const delay = Math.min(EMPTY_READ_DELAY_MS, deadline - Date.now());
        if (delay <= 0) return null;
        await new Promise(resolve => setTimeout(resolve, delay));
      }
    },
    async close() {
      // Release may fail on an unplugged printer; still close.
      await within(
        device.releaseInterface(interfaceNumber).catch(() => {}),
        CLOSE_TIMEOUT_MS
      );
      await within(
        device.close().catch(() => {}),
        CLOSE_TIMEOUT_MS
      );
    },
  };
}
