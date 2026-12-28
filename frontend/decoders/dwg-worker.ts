import { dxf } from "./parsers/drawing";

declare function HomeBoxLibreDWG(options: { wasmBinary: ArrayBuffer }): Promise<{
  FS: {
    writeFile(path: string, bytes: Uint8Array): void;
    readFile(path: string): Uint8Array;
  };
  dwg_write_dxf(input: string, output: string): number;
}>;

self.onmessage = async ({
  data,
}: MessageEvent<{ input: ArrayBuffer; wasm: ArrayBuffer; format: "dwg" | "dxf"; limits: { expansion: number } }>) => {
  try {
    const module = await HomeBoxLibreDWG({ wasmBinary: data.wasm });
    const original = `/input.${data.format}`;
    module.FS.writeFile(original, new Uint8Array(data.input));
    const error = module.dwg_write_dxf(original, "/output.dxf");
    if (error >= 128) throw new Error("DWG could not be decoded");
    const output = module.FS.readFile("/output.dxf");
    if (output.length > data.limits.expansion) throw new Error("Drawing exceeds the preview limits");
    const result = dxf(new TextDecoder().decode(output));
    self.postMessage({ ...result, format: data.format, partial: result.partial || Boolean(error) });
  } catch (error) {
    self.postMessage({ error: String(error) });
  } finally {
    self.close();
  }
};
